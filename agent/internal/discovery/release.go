package discovery

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"
	"strings"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/kubernetes"
)

// annotationRestartedAt is what "kubectl rollout restart" changes
const annotationRestartedAt = "kubectl.kubernetes.io/restartedAt"

// Release is what runs behind a service. A new version, other settings or a
// restart change it.
type Release struct {
	Version string // the images
	// Setup is a hash of the rest of the pod template. Settings can hold
	// passwords, so they don't leave the cluster in any other form.
	Setup   string
	Started string
}

// releases finds what runs behind Services during one discovery. It only
// reads the namespaces that have monitored services, each once.
type releases struct {
	client     kubernetes.Interface // nil when it shouldn't look
	namespaces map[string][]corev1.PodTemplateSpec
}

func newReleases(client kubernetes.Interface, enabled bool) *releases {
	if !enabled {
		client = nil
	}
	return &releases{client: client, namespaces: map[string][]corev1.PodTemplateSpec{}}
}

// behind returns the release of the workload that a Service's selector picks
func (r *releases) behind(ctx context.Context, namespace string, selector map[string]string) *Release {
	if r.client == nil || len(selector) == 0 {
		return nil
	}
	templates, ok := r.namespaces[namespace]
	if !ok {
		var err error
		if templates, err = r.templates(ctx, namespace); err != nil {
			log.Printf("⚠️  Reading what runs in namespace %s failed (may need RBAC, see watchChanges in the Helm chart): %v", namespace, err)
		}
		r.namespaces[namespace] = templates
	}
	picks := labels.SelectorFromSet(selector)
	for _, t := range templates {
		if picks.Matches(labels.Set(t.Labels)) {
			return releaseOf(t)
		}
	}
	return nil
}

// behindRule returns the release behind the first path of an Ingress rule
func (r *releases) behindRule(ctx context.Context, namespace string, rule networkingv1.IngressRule) *Release {
	if rule.HTTP == nil || len(rule.HTTP.Paths) == 0 || rule.HTTP.Paths[0].Backend.Service == nil {
		return nil
	}
	return r.behindService(ctx, namespace, rule.HTTP.Paths[0].Backend.Service.Name)
}

// behindService returns the release behind the Service called name
func (r *releases) behindService(ctx context.Context, namespace, name string) *Release {
	if r.client == nil {
		return nil
	}
	svc, err := r.client.CoreV1().Services(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil // such as an Ingress to a Service that doesn't exist
	}
	return r.behind(ctx, namespace, svc.Spec.Selector)
}

func (r *releases) templates(ctx context.Context, namespace string) ([]corev1.PodTemplateSpec, error) {
	var out []corev1.PodTemplateSpec
	apps := r.client.AppsV1()
	deployments, err := apps.Deployments(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	for _, d := range deployments.Items {
		out = append(out, d.Spec.Template)
	}
	statefulSets, err := apps.StatefulSets(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	for _, s := range statefulSets.Items {
		out = append(out, s.Spec.Template)
	}
	daemonSets, err := apps.DaemonSets(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	for _, d := range daemonSets.Items {
		out = append(out, d.Spec.Template)
	}
	return out, nil
}

func releaseOf(t corev1.PodTemplateSpec) *Release {
	var images []string
	for _, c := range t.Spec.Containers {
		images = append(images, c.Image)
	}
	started := t.Annotations[annotationRestartedAt]

	rest := t.DeepCopy()
	delete(rest.Annotations, annotationRestartedAt)
	if len(rest.Annotations) == 0 {
		rest.Annotations = nil
	}
	data, err := json.Marshal(rest)
	if err != nil {
		return nil
	}
	sum := sha256.Sum256(data)
	return &Release{Version: strings.Join(images, ", "), Setup: hex.EncodeToString(sum[:8]), Started: started}
}
