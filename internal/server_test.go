package internal

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"tailscale.com/client/local"
)

func newTestServer(t *testing.T, k8s *K8sClient, bookmarks *BookmarkManager) *Server {
	t.Helper()
	t.Chdir("..") // templates/ is loaded relative to the working directory
	t.Setenv("PAGE_TITLE", "")

	// NewServer registers its metrics globally, so give each test its own registry.
	registerer, gatherer := prometheus.DefaultRegisterer, prometheus.DefaultGatherer
	registry := prometheus.NewRegistry()
	prometheus.DefaultRegisterer, prometheus.DefaultGatherer = registry, registry
	t.Cleanup(func() { prometheus.DefaultRegisterer, prometheus.DefaultGatherer = registerer, gatherer })

	server, err := NewServer(k8s, bookmarks, "2026.1")
	if err != nil {
		t.Fatal(err)
	}
	return server
}

func get(t *testing.T, s *Server, path string, headers map[string]string) string {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	for name, value := range headers {
		r.Header.Set(name, value)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("GET %s = %d", path, w.Code)
	}
	return w.Body.String()
}

// assertOrder checks that every string is in the body, in the given order.
func assertOrder(t *testing.T, body string, want ...string) {
	t.Helper()
	for _, s := range want {
		_, rest, found := strings.Cut(body, s)
		if !found {
			t.Fatalf("%q is missing or out of order", s)
		}
		body = rest
	}
}

func TestHomePage(t *testing.T) {
	clientset := newTestClientset(t,
		map[string]string{"title": "My Cluster", "bookmark-news": "https://news.example.com|Reading"},
		testIngress("grafana", nil),
		testIngress("rss", map[string]string{AppAnnotation: "true"}),
		testTailscaleIngress("rush", "rush.ts.net", map[string]string{ProjectAnnotation: "true"}),
		testIngress("secret", map[string]string{HideAnnotation: "true"}),
	)
	s := newTestServer(t, &K8sClient{clientset: clientset}, NewBookmarkManager(clientset, "default", "gohome-config"))

	body := get(t, s, "/", map[string]string{
		"Tailscale-User-Login": "alice@example.com",
		"Tailscale-User-Name":  "Alice Example",
		"X-Forwarded-For":      "100.64.0.9",
	})
	assertOrder(t, body,
		`data-view="condensed"`,
		"<title>My Cluster</title>",
		"status--online", "cluster online",
		`data-set-view="condensed"`, `data-set-view="normal"`,
		"Apps\n", "http://rss.example.com",
		"Projects\n", "https://rush.ts.net", "project-card--tailscale",
		"Services\n", "http://grafana.example.com",
		"Bookmarks\n", "https://news.example.com",
		"Alice Example", "alice@example.com", "100.64.0.9", "</html>",
	)
	if strings.Contains(body, "secret.example.com") {
		t.Error("hidden ingress is on the page")
	}

	metrics := get(t, s, "/metrics", nil)
	for _, want := range []string{
		"gohome_apps_displayed 1",
		"gohome_projects_displayed 1",
		"gohome_services_displayed 1",
		`gohome_unique_visitors{email="alice@example.com"} 1`,
	} {
		if !strings.Contains(metrics, want) {
			t.Errorf("metrics are missing %s", want)
		}
	}
}

func TestMetricsPort(t *testing.T) {
	const metric = "gohome_http_requests_in_flight"
	for port, onPage := range map[string]bool{"": true, "9000": false} {
		t.Run("METRICS_PORT="+port, func(t *testing.T) {
			t.Setenv("METRICS_PORT", port)
			server := newTestServer(t, nil, NewBookmarkManager(nil, "default", "gohome-config"))
			if got := strings.Contains(get(t, server, "/metrics", nil), metric); got != onPage {
				t.Errorf("metrics served with the page = %t, want %t", got, onPage)
			}
		})
	}
}

func TestDemoMode(t *testing.T) {
	s := newTestServer(t, nil, NewBookmarkManager(nil, "default", "gohome-config"))

	assertOrder(t, get(t, s, "/", nil), "status--demo", "showing demo data", "Apps\n", "Projects\n", "Services\n")
	if got := get(t, s, "/health", nil); got != "OK" {
		t.Errorf("/health = %q", got)
	}
	if got := get(t, s, "/version", nil); got != "2026.1" {
		t.Errorf("/version = %q", got)
	}
}

func TestClusterErrorStatus(t *testing.T) {
	api := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(api.Close)
	clientset, err := kubernetes.NewForConfig(&rest.Config{Host: api.URL})
	if err != nil {
		t.Fatal(err)
	}
	s := newTestServer(t, &K8sClient{clientset: clientset}, NewBookmarkManager(clientset, "default", "gohome-config"))

	body := get(t, s, "/", nil)
	assertOrder(t, body, "status--error", "load ingresses from the cluster")
	if strings.Contains(body, "cluster online") || strings.Contains(body, `class="footer-content viewer"`) {
		t.Error("page claims the cluster is online or shows a viewer")
	}
}

func TestStylesheetLinkFollowsItsContent(t *testing.T) {
	s := newTestServer(t, nil, NewBookmarkManager(nil, "default", "gohome-config"))
	css, err := os.ReadFile("static/style.css")
	if err != nil {
		t.Fatal(err)
	}

	link := fmt.Sprintf("/static/style.css?v=%.6x", sha256.Sum256(css))
	assertOrder(t, get(t, s, "/", nil), `href="`+link+`"`)
	if got := get(t, s, link, nil); got != string(css) {
		t.Error("the linked stylesheet is not style.css")
	}
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestResolveViewer(t *testing.T) {
	// A tailscaled that knows one peer.
	tailscaled := &local.Client{OmitAuth: true, Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		if r.URL.Path == "/localapi/v0/whois" && r.URL.Query().Get("addr") == "100.64.0.1:1234" {
			_, _ = w.WriteString(`{"Node":{"ComputedName":"bobs-mac","Hostinfo":{"OS":"macOS"}},"UserProfile":{"LoginName":"bob@example.com","DisplayName":"Bob","ProfilePicURL":"https://example.com/bob.png"}}`)
		} else {
			w.WriteHeader(http.StatusNotFound)
		}
		return w.Result(), nil
	})}

	headers := map[string]string{
		"Tailscale-User-Login":       "alice@example.com",
		"Tailscale-User-Name":        "=?utf-8?q?Al=C3=ADce?=",
		"Tailscale-User-Profile-Pic": "https://example.com/alice.png",
		"X-Forwarded-For":            "100.64.0.9",
	}
	alice := Viewer{Login: "alice@example.com", Name: "Alíce", PictureURL: "https://example.com/alice.png", Address: "100.64.0.9"}
	bob := Viewer{Login: "bob@example.com", Name: "Bob", PictureURL: "https://example.com/bob.png", Device: "bobs-mac", OS: "macOS", Address: "100.64.0.1"}

	tests := []struct {
		name    string
		headers map[string]string
		addr    string
		client  *local.Client
		want    Viewer
	}{
		{"headers from Tailscale Serve", headers, "100.64.0.1:1234", tailscaled, alice},
		{"known peer over tsnet", nil, "100.64.0.1:1234", tailscaled, bob},
		{"unknown peer", nil, "192.0.2.1:1234", tailscaled, Viewer{}},
		{"no tailscale", nil, "192.0.2.1:1234", nil, Viewer{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
			r.RemoteAddr = tt.addr
			for name, value := range tt.headers {
				r.Header.Set(name, value)
			}
			s := &Server{}
			s.SetTailscaleClient(tt.client)
			if got := s.resolveViewer(t.Context(), r); got != tt.want {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}
