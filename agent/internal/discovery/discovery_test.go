package discovery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

// fakeCluster answers the Kubernetes API calls discovery makes
func fakeCluster(t *testing.T) *Discovery {
	t.Helper()
	answers := map[string]string{
		"/api/v1/namespaces/default/services/kubernetes": `{"kind":"Service","apiVersion":"v1","metadata":{"name":"kubernetes","namespace":"default","uid":"cluster-uid"}}`,
		"/api/v1/services": `{"kind":"ServiceList","apiVersion":"v1","metadata":{},"items":[
			{"metadata":{"name":"web","namespace":"shop"},"spec":{"ports":[{"port":8080}]}},
			{"metadata":{"name":"db","namespace":"data"},"spec":{"ports":[{"port":5432}]}},
			{"metadata":{"name":"queue","namespace":"data","annotations":{"monitoring.type":"tcp","monitoring.port":"7000"}},"spec":{"ports":[{"port":80}]}}]}`,
		"/apis/networking.k8s.io/v1/ingresses": `{"kind":"IngressList","apiVersion":"networking.k8s.io/v1","metadata":{},"items":[
			{"metadata":{"name":"site","namespace":"shop"},"spec":{"tls":[{"hosts":["shop.example.com"]}],"rules":[{"host":"shop.example.com"}]}}]}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := answers[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	client, err := kubernetes.NewForConfig(&rest.Config{Host: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	return &Discovery{client: client}
}

func TestDiscoverPicksCheckType(t *testing.T) {
	found, complete, err := fakeCluster(t).Discover(context.Background())
	if err != nil || !complete {
		t.Fatalf("discover: complete=%v err=%v", complete, err)
	}
	want := map[string][2]string{
		"svc/shop/web":                   {TypeHTTP, "http://web.shop.svc.cluster.local:8080/health"},
		"svc/data/db":                    {TypeTCP, "db.data.svc.cluster.local:5432"},
		"svc/data/queue":                 {TypeTCP, "queue.data.svc.cluster.local:7000"},
		"ing/shop/site/shop.example.com": {TypeHTTP, "https://shop.example.com/health"},
	}
	if len(found) != len(want) {
		t.Fatalf("found %d services, want %d: %+v", len(found), len(want), found)
	}
	for _, s := range found {
		if got := [2]string{s.Type, s.URL}; got != want[s.Key] {
			t.Errorf("%s = %v, want %v", s.Key, got, want[s.Key])
		}
	}
}

func TestClusterID(t *testing.T) {
	id, err := fakeCluster(t).ClusterID(context.Background())
	if err != nil || id != "cluster-uid" {
		t.Fatalf("ClusterID = %q, %v", id, err)
	}
}

func TestServiceCheckType(t *testing.T) {
	for _, tc := range []struct {
		name        string
		annotations map[string]string
		port        string
		want        string
	}{
		{"plain service", nil, "80", TypeHTTP},
		{"postgres", nil, "5432", TypeTCP},
		{"http on a database port", map[string]string{AnnotationMonitoringType: "http"}, "9092", TypeHTTP},
		{"a path means http", map[string]string{AnnotationMonitoringPath: "/healthz"}, "5432", TypeHTTP},
		{"tcp by annotation", map[string]string{AnnotationMonitoringType: "TCP"}, "8080", TypeTCP},
		{"unknown type is ignored", map[string]string{AnnotationMonitoringType: "udp"}, "8080", TypeHTTP},
	} {
		if got := serviceCheckType(tc.annotations, tc.port); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
}
