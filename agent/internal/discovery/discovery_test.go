package discovery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

// fakeCluster answers the Kubernetes API calls discovery makes
func fakeCluster(t *testing.T) *Discovery { return fakeClusterWith(t, "live") }

// fakeClusterWith is a fakeCluster whose web pods run with this MODE
func fakeClusterWith(t *testing.T, mode string) *Discovery {
	t.Helper()
	answers := map[string]string{
		"/api/v1/namespaces/default/services/kubernetes": `{"kind":"Service","apiVersion":"v1","metadata":{"name":"kubernetes","namespace":"default","uid":"cluster-uid"}}`,
		"/api/v1/services": `{"kind":"ServiceList","apiVersion":"v1","metadata":{},"items":[
			{"metadata":{"name":"web","namespace":"shop"},"spec":{"selector":{"app":"web"},"ports":[{"port":8080}]}},
			{"metadata":{"name":"db","namespace":"data"},"spec":{"ports":[{"port":5432}]}},
			{"metadata":{"name":"queue","namespace":"data","annotations":{"monitoring.type":"tcp","monitoring.port":"7000"}},"spec":{"ports":[{"port":80}]}}]}`,
		"/apis/networking.k8s.io/v1/ingresses": `{"kind":"IngressList","apiVersion":"networking.k8s.io/v1","metadata":{},"items":[
			{"metadata":{"name":"site","namespace":"shop"},"spec":{"tls":[{"hosts":["shop.example.com"]}],"rules":[{"host":"shop.example.com","http":{"paths":[{"backend":{"service":{"name":"web"}}}]}}]}}]}`,
		"/api/v1/namespaces/shop/services/web": `{"kind":"Service","apiVersion":"v1","metadata":{"name":"web","namespace":"shop"},"spec":{"selector":{"app":"web"}}}`,
		"/apis/apps/v1/namespaces/shop/deployments": `{"kind":"DeploymentList","apiVersion":"apps/v1","metadata":{},"items":[
			{"metadata":{"name":"worker"},"spec":{"template":{"metadata":{"labels":{"app":"worker"}},"spec":{"containers":[{"name":"w","image":"shop/worker:9"}]}}}},
			{"metadata":{"name":"web"},"spec":{"template":{"metadata":{"labels":{"app":"web","tier":"front"},"annotations":{"kubectl.kubernetes.io/restartedAt":"2026-12-22T10:00:00Z"}},"spec":{"containers":[{"name":"web","image":"shop/web:1.4","env":[{"name":"MODE","value":"` + mode + `"}]},{"name":"proxy","image":"envoy:1.36"}]}}}}]}`,
		"/apis/apps/v1/namespaces/shop/statefulsets": `{"kind":"StatefulSetList","apiVersion":"apps/v1","metadata":{},"items":[]}`,
		"/apis/apps/v1/namespaces/shop/daemonsets":   `{"kind":"DaemonSetList","apiVersion":"apps/v1","metadata":{},"items":[]}`,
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

func TestDiscoverReadsReleases(t *testing.T) {
	releases := func(d *Discovery) map[string]*Release {
		found, _, err := d.Discover(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]*Release{}
		for _, s := range found {
			out[s.Key] = s.Release
		}
		return out
	}

	d := fakeCluster(t)
	if got := releases(d); got["svc/shop/web"] != nil {
		t.Fatalf("workloads were read without WATCH_CHANGES: %+v", got["svc/shop/web"])
	}

	d.watchChanges = true
	before := releases(d)
	web := before["svc/shop/web"]
	if web == nil || web.Version != "shop/web:1.4, envoy:1.36" || web.Setup == "" || web.Started != "2026-12-22T10:00:00Z" {
		t.Fatalf("release behind web = %+v", web)
	}
	if site := before["ing/shop/site/shop.example.com"]; site == nil || *site != *web {
		t.Errorf("release behind the ingress = %+v, want the same as its service", site)
	}
	// The data namespace answers 404: its services are still found
	if db, ok := before["svc/data/db"]; !ok || db != nil {
		t.Errorf("release behind db = %+v (found: %v), want none", db, ok)
	}

	changed := fakeClusterWith(t, "test")
	changed.watchChanges = true
	after := releases(changed)["svc/shop/web"]
	if after.Setup == web.Setup || after.Version != web.Version || strings.Contains(after.Setup, "test") {
		t.Errorf("other settings gave %+v after %+v", after, web)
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
