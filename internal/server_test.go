package internal

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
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

	body := get(t, s, "/", map[string]string{"Tailscale-User-Login": "alice@example.com"})
	assertOrder(t, body,
		"<title>My Cluster</title>",
		"Apps\n", "http://rss.example.com",
		"Projects\n", "https://rush.ts.net", "project-card--tailscale",
		"Services\n", "http://grafana.example.com",
		"Bookmarks\n", "https://news.example.com",
		"cluster online: alice@example.com", "</html>",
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

func TestDemoMode(t *testing.T) {
	s := newTestServer(t, nil, NewBookmarkManager(nil, "default", "gohome-config"))

	assertOrder(t, get(t, s, "/", nil), "Apps\n", "Projects\n", "Services\n", "showing demo data")
	if got := get(t, s, "/health", nil); got != "OK" {
		t.Errorf("/health = %q", got)
	}
	if got := get(t, s, "/version", nil); got != "2026.1" {
		t.Errorf("/version = %q", got)
	}
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestResolveViewer(t *testing.T) {
	// A tailscaled that knows one peer.
	tailscaled := &local.Client{OmitAuth: true, Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		if r.URL.Path == "/localapi/v0/whois" && r.URL.Query().Get("addr") == "100.64.0.1:1234" {
			_, _ = w.WriteString(`{"UserProfile":{"LoginName":"bob@example.com"}}`)
		} else {
			w.WriteHeader(http.StatusNotFound)
		}
		return w.Result(), nil
	})}

	tests := []struct {
		name, header, addr string
		client             *local.Client
		want               string
	}{
		{"header from Tailscale Serve", "alice@example.com", "100.64.0.1:1234", tailscaled, "alice@example.com"},
		{"known peer over tsnet", "", "100.64.0.1:1234", tailscaled, "bob@example.com"},
		{"unknown peer", "", "192.0.2.1:1234", tailscaled, ""},
		{"no tailscale", "", "192.0.2.1:1234", nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
			r.RemoteAddr = tt.addr
			if tt.header != "" {
				r.Header.Set("Tailscale-User-Login", tt.header)
			}
			s := &Server{}
			s.SetTailscaleClient(tt.client)
			if got := s.resolveViewer(t.Context(), r); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
