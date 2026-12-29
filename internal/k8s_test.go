package internal

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

// newTestClientset returns a real clientset that talks to a fake Kubernetes API.
func newTestClientset(t *testing.T, config map[string]string, ingresses ...networkingv1.Ingress) *kubernetes.Clientset {
	t.Helper()
	reply := func(body any) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(body); err != nil {
				t.Error(err)
			}
		}
	}
	mux := http.NewServeMux()
	mux.Handle("GET /apis/networking.k8s.io/v1/ingresses", reply(networkingv1.IngressList{
		TypeMeta: metav1.TypeMeta{APIVersion: "networking.k8s.io/v1", Kind: "IngressList"},
		Items:    ingresses,
	}))
	if config != nil {
		mux.Handle("GET /api/v1/namespaces/default/configmaps/gohome-config", reply(corev1.ConfigMap{
			TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "ConfigMap"},
			Data:     config,
		}))
	}
	api := httptest.NewServer(mux)
	t.Cleanup(api.Close)

	clientset, err := kubernetes.NewForConfig(&rest.Config{Host: api.URL})
	if err != nil {
		t.Fatal(err)
	}
	return clientset
}

func testIngress(name string, annotations map[string]string) networkingv1.Ingress {
	return networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{Name: name, Annotations: annotations},
		Spec:       networkingv1.IngressSpec{Rules: []networkingv1.IngressRule{{Host: name + ".example.com"}}},
	}
}

func testTailscaleIngress(name, hostname string, annotations map[string]string) networkingv1.Ingress {
	class := "tailscale"
	ingress := networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{Name: name, Annotations: annotations},
		Spec:       networkingv1.IngressSpec{IngressClassName: &class},
	}
	if hostname != "" {
		ingress.Status.LoadBalancer.Ingress = []networkingv1.IngressLoadBalancerIngress{{Hostname: hostname}}
	}
	return ingress
}

func names(ingresses []IngressInfo) []string {
	var out []string
	for _, i := range ingresses {
		out = append(out, i.Name)
	}
	return out
}

func assertNames(t *testing.T, section string, got []IngressInfo, want ...string) {
	t.Helper()
	gotNames := names(got)
	if len(gotNames) != len(want) {
		t.Fatalf("%s = %v, want %v", section, gotNames, want)
	}
	for i := range want {
		if gotNames[i] != want[i] {
			t.Fatalf("%s = %v, want %v", section, gotNames, want)
		}
	}
}

func TestGetVisibleIngresses(t *testing.T) {
	client := &K8sClient{clientset: newTestClientset(t, nil,
		testIngress("zebra", nil),
		testIngress("apple", nil),
		testIngress("rss", map[string]string{AppAnnotation: "true"}),
		testIngress("rush", map[string]string{ProjectAnnotation: "true"}),
		testIngress("both", map[string]string{AppAnnotation: "true", ProjectAnnotation: "true"}),
		testIngress("not-an-app", map[string]string{AppAnnotation: "false"}),
		testIngress("secret", map[string]string{HideAnnotation: "true", AppAnnotation: "true"}),
		testTailscaleIngress("pending", "", nil), // no hostname assigned yet
	)}

	apps, projects, services, err := client.GetVisibleIngresses(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	assertNames(t, "apps", apps, "rss")
	assertNames(t, "projects", projects, "both", "rush")
	assertNames(t, "services", services, "apple", "not an app", "zebra")
}

func TestGetVisibleIngressesReportsAPIErrors(t *testing.T) {
	api := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(api.Close)
	clientset, err := kubernetes.NewForConfig(&rest.Config{Host: api.URL})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := (&K8sClient{clientset: clientset}).GetVisibleIngresses(t.Context()); err == nil {
		t.Fatal("expected an error")
	}
}

func TestExtractIngressInfo(t *testing.T) {
	withTLS := testIngress("shop-ingress", nil)
	withTLS.Spec.TLS = []networkingv1.IngressTLS{{Hosts: []string{"shop-ingress.example.com"}}}
	withTLS.Spec.Rules[0].HTTP = &networkingv1.HTTPIngressRuleValue{Paths: []networkingv1.HTTPIngressPath{{Path: "/ui"}}}

	otherTLS := testIngress("plain", nil)
	otherTLS.Spec.TLS = []networkingv1.IngressTLS{{Hosts: []string{"other.example.com"}}}

	legacy := testTailscaleIngress("legacy", "legacy.ts.net", map[string]string{"kubernetes.io/ingress.class": "tailscale"})
	legacy.Spec.IngressClassName = nil

	tests := []struct {
		name    string
		ingress networkingv1.Ingress
		want    IngressInfo
	}{
		{"TLS, path and trimmed suffix", withTLS,
			IngressInfo{Name: "shop", Host: "shop-ingress.example.com", Path: "/ui", URL: "https://shop-ingress.example.com/ui"}},
		{"TLS for another host", otherTLS,
			IngressInfo{Name: "plain", Host: "plain.example.com", URL: "http://plain.example.com"}},
		{"name override", testIngress("rtct", map[string]string{NameAnnotation: "trains"}),
			IngressInfo{Name: "trains", Host: "rtct.example.com", URL: "http://rtct.example.com"}},
		{"hyphens become spaces", testIngress("open-webui-ingress", nil),
			IngressInfo{Name: "open webui", Host: "open-webui-ingress.example.com", URL: "http://open-webui-ingress.example.com"}},
		{"name override keeps hyphens", testIngress("web", map[string]string{NameAnnotation: "my-app"}),
			IngressInfo{Name: "my-app", Host: "web.example.com", URL: "http://web.example.com"}},
		{"tailscale", testTailscaleIngress("rush", "rush.ts.net", nil),
			IngressInfo{Name: "rush", Host: "rush.ts.net", URL: "https://rush.ts.net", Tailscale: true}},
		{"tailscale funnel", testTailscaleIngress("blitz", "blitz.ts.net", map[string]string{"tailscale.com/funnel": "true"}),
			IngressInfo{Name: "blitz", Host: "blitz.ts.net", URL: "https://blitz.ts.net", Tailscale: true, TailscaleFunnel: true}},
		{"tailscale legacy class annotation", legacy,
			IngressInfo{Name: "legacy", Host: "legacy.ts.net", URL: "https://legacy.ts.net", Tailscale: true}},
		{"funnel annotation without tailscale", testIngress("web", map[string]string{"tailscale.com/funnel": "true"}),
			IngressInfo{Name: "web", Host: "web.example.com", URL: "http://web.example.com"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := (&K8sClient{}).extractIngressInfo(&tt.ingress); got != tt.want {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}
