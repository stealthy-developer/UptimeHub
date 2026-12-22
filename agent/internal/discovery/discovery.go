package discovery

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

const (
	// LabelMonitoringEnabled is the label to enable monitoring for a service
	LabelMonitoringEnabled = "monitoring.enabled"
	// AnnotationMonitoringPath is the annotation for the health check path
	AnnotationMonitoringPath = "monitoring.path"
	// AnnotationMonitoringPort is the annotation for the health check port
	AnnotationMonitoringPort = "monitoring.port"
	// AnnotationMonitoringType is the annotation for the check type of a
	// Service: "http" or "tcp"
	AnnotationMonitoringType = "monitoring.type"
)

// Check types
const (
	TypeHTTP = "http"
	TypeTCP  = "tcp"
)

// tcpPorts are the default ports of common databases, caches and queues.
// They don't speak HTTP, so Services on these ports get a TCP check unless
// an annotation says otherwise.
var tcpPorts = map[string]bool{
	"1433":  true, // SQL Server
	"1521":  true, // Oracle
	"3306":  true, // MySQL, MariaDB
	"4222":  true, // NATS
	"5432":  true, // PostgreSQL
	"5672":  true, // RabbitMQ (AMQP)
	"6379":  true, // Redis, Valkey
	"9042":  true, // Cassandra
	"9092":  true, // Kafka
	"11211": true, // Memcached
	"27017": true, // MongoDB
}

// DiscoveredService represents a K8s service discovered for monitoring
type DiscoveredService struct {
	Key       string // stable identity across syncs, e.g. "svc/default/my-api"
	Name      string
	Namespace string
	Type      string // TypeHTTP or TypeTCP
	URL       string // host:port for TCP checks
	Path      string
	Port      string
	Release   *Release // what runs behind it; nil when unknown
}

// Discovery handles Kubernetes service discovery
type Discovery struct {
	client    kubernetes.Interface
	namespace string
	// watchChanges looks up what runs behind the services
	watchChanges bool
	mu           sync.RWMutex
	services     []DiscoveredService
}

// NewDiscovery creates a new Discovery instance
func NewDiscovery(inCluster bool, namespace string, watchChanges bool) (*Discovery, error) {
	var cfg *rest.Config
	var err error

	if inCluster {
		cfg, err = rest.InClusterConfig()
		if err != nil {
			return nil, fmt.Errorf("failed to get in-cluster config: %w", err)
		}
	} else {
		// Use kubeconfig from default location (~/.kube/config)
		loadingRules := clientcmd.NewDefaultClientConfigLoadingRules()
		configOverrides := &clientcmd.ConfigOverrides{}
		kubeConfig := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loadingRules, configOverrides)

		cfg, err = kubeConfig.ClientConfig()
		if err != nil {
			return nil, fmt.Errorf("failed to get kubeconfig: %w", err)
		}
	}

	clientset, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create kubernetes client: %w", err)
	}

	return &Discovery{
		client:       clientset,
		namespace:    namespace,
		watchChanges: watchChanges,
	}, nil
}

// Discover finds all services with the monitoring label. The returned bool
// reports whether the discovery covered all sources (Services and Ingresses);
// callers should only treat the list as authoritative when it is true.
func (d *Discovery) Discover(ctx context.Context) ([]DiscoveredService, bool, error) {
	labelSelector := LabelMonitoringEnabled + "=true"

	namespace := d.namespace
	if namespace == "" {
		namespace = metav1.NamespaceAll
	}

	// Discover from Services
	svcList, err := d.client.CoreV1().Services(namespace).List(ctx, metav1.ListOptions{
		LabelSelector: labelSelector,
	})
	if err != nil {
		return nil, false, fmt.Errorf("failed to list services: %w", err)
	}

	complete := true

	var discovered []DiscoveredService
	releases := newReleases(d.client, d.watchChanges)

	for _, svc := range svcList.Items {
		path := "/health"
		if p, ok := svc.Annotations[AnnotationMonitoringPath]; ok {
			path = p
		}

		port := "80"
		if p, ok := svc.Annotations[AnnotationMonitoringPort]; ok {
			port = p
		} else if len(svc.Spec.Ports) > 0 {
			port = fmt.Sprintf("%d", svc.Spec.Ports[0].Port)
		}

		checkType := serviceCheckType(svc.Annotations, port)

		// Construct the internal cluster address
		url := fmt.Sprintf("%s.%s.svc.cluster.local:%s", svc.Name, svc.Namespace, port)
		if checkType == TypeHTTP {
			url = "http://" + url + path
		} else {
			path = ""
		}

		discovered = append(discovered, DiscoveredService{
			Key:       fmt.Sprintf("svc/%s/%s", svc.Namespace, svc.Name),
			Name:      svc.Name,
			Namespace: svc.Namespace,
			Type:      checkType,
			URL:       url,
			Path:      path,
			Port:      port,
			Release:   releases.behind(ctx, svc.Namespace, svc.Spec.Selector),
		})
	}

	// Discover from Ingresses
	ingList, err := d.client.NetworkingV1().Ingresses(namespace).List(ctx, metav1.ListOptions{
		LabelSelector: labelSelector,
	})
	if err != nil {
		log.Printf("Warning: failed to list ingresses (may need RBAC): %v", err)
		complete = false
	} else {
		for _, ing := range ingList.Items {
			path := "/health"
			if p, ok := ing.Annotations[AnnotationMonitoringPath]; ok {
				path = p
			}

			for _, rule := range ing.Spec.Rules {
				if rule.Host != "" {
					scheme := "https"
					if len(ing.Spec.TLS) == 0 {
						scheme = "http"
					}

					url := fmt.Sprintf("%s://%s%s", scheme, rule.Host, path)
					discovered = append(discovered, DiscoveredService{
						Key:       fmt.Sprintf("ing/%s/%s/%s", ing.Namespace, ing.Name, rule.Host),
						Name:      ing.Name,
						Namespace: ing.Namespace,
						Type:      TypeHTTP,
						URL:       url,
						Path:      path,
						Release:   releases.behindRule(ctx, ing.Namespace, rule),
					})
				}
			}
		}
	}

	d.mu.Lock()
	d.services = discovered
	d.mu.Unlock()

	log.Printf("🔍 Discovered %d services (%d from K8s Services, %d from Ingresses)",
		len(discovered), len(svcList.Items), len(discovered)-len(svcList.Items))

	return discovered, complete, nil
}

// serviceCheckType decides how to check a Service: as its annotations say, or
// by TCP on the well-known ports of software that doesn't speak HTTP
func serviceCheckType(annotations map[string]string, port string) string {
	switch t := strings.ToLower(annotations[AnnotationMonitoringType]); t {
	case TypeHTTP, TypeTCP:
		return t
	}
	// A health path only makes sense over HTTP
	if _, ok := annotations[AnnotationMonitoringPath]; !ok && tcpPorts[port] {
		return TypeTCP
	}
	return TypeHTTP
}

// ClusterID returns an ID that stays the same for the life of the cluster and
// differs between clusters: the UID of the built-in "kubernetes" Service in
// the default namespace. Reading it needs no permission beyond the one to
// read Services that discovery already has.
func (d *Discovery) ClusterID(ctx context.Context) (string, error) {
	svc, err := d.client.CoreV1().Services(metav1.NamespaceDefault).Get(ctx, "kubernetes", metav1.GetOptions{})
	if err != nil {
		return "", fmt.Errorf("failed to read the cluster's ID: %w", err)
	}
	return string(svc.UID), nil
}

// GetServices returns the last discovered services
func (d *Discovery) GetServices() []DiscoveredService {
	d.mu.RLock()
	defer d.mu.RUnlock()
	result := make([]DiscoveredService, len(d.services))
	copy(result, d.services)
	return result
}
