package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// httpRoute is the part of a Gateway API HTTPRoute that discovery needs. The
// project's own Go module would add a lot to the agent for these few fields.
type httpRoute struct {
	Metadata metav1.ObjectMeta `json:"metadata"`
	Spec     struct {
		Hostnames []string `json:"hostnames"`
		Rules     []struct {
			BackendRefs []struct {
				Kind      *string `json:"kind"`
				Name      string  `json:"name"`
				Namespace *string `json:"namespace"`
			} `json:"backendRefs"`
		} `json:"rules"`
	} `json:"spec"`
}

// routes finds the hostnames of the labelled HTTPRoutes. A cluster without
// the Gateway API, or an agent that may not read it, has none.
func (d *Discovery) routes(ctx context.Context, namespace, labelSelector string, releases *releases) ([]DiscoveredService, error) {
	path := "/apis/gateway.networking.k8s.io/v1/httproutes"
	if namespace != metav1.NamespaceAll {
		path = "/apis/gateway.networking.k8s.io/v1/namespaces/" + namespace + "/httproutes"
	}
	raw, err := d.client.Discovery().RESTClient().Get().AbsPath(path).Param("labelSelector", labelSelector).DoRaw(ctx)
	if apierrors.IsNotFound(err) || apierrors.IsForbidden(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list struct {
		Items []httpRoute `json:"items"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("read the list: %w", err)
	}

	var out []DiscoveredService
	for _, route := range list.Items {
		meta := route.Metadata
		path := "/health"
		if p, ok := meta.Annotations[AnnotationMonitoringPath]; ok {
			path = p
		}
		// Whether a hostname has TLS is up to the Gateway, which can belong
		// to somebody else. Almost all have, and the annotation says if not.
		scheme := "https"
		if strings.EqualFold(meta.Annotations[AnnotationMonitoringScheme], "http") {
			scheme = "http"
		}
		for _, host := range route.Spec.Hostnames {
			if strings.HasPrefix(host, "*") {
				continue // no address to check
			}
			out = append(out, DiscoveredService{
				Key:       fmt.Sprintf("route/%s/%s/%s", meta.Namespace, meta.Name, host),
				Name:      meta.Name,
				Namespace: meta.Namespace,
				Type:      TypeHTTP,
				URL:       fmt.Sprintf("%s://%s%s", scheme, host, path),
				Path:      path,
				Release:   releases.behindRoute(ctx, route),
				Settings:  d.settings(meta.Annotations),
			})
		}
	}
	return out, nil
}

// behindRoute returns the release behind the first Service of an HTTPRoute
func (r *releases) behindRoute(ctx context.Context, route httpRoute) *Release {
	for _, rule := range route.Spec.Rules {
		for _, ref := range rule.BackendRefs {
			if ref.Kind != nil && *ref.Kind != "Service" {
				continue
			}
			namespace := route.Metadata.Namespace
			if ref.Namespace != nil {
				namespace = *ref.Namespace
			}
			return r.behindService(ctx, namespace, ref.Name)
		}
	}
	return nil
}
