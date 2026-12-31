package internal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"html/template"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"sync"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"tailscale.com/client/local"
)

// Server represents the HTTP server
type Server struct {
	k8sClient            *K8sClient
	bookmarkManager      *BookmarkManager
	templates            *template.Template
	port                 string
	metricsPort          string // empty serves /metrics alongside the page
	stylesheetVersion    string // content hash, so browsers never pair a new page with old styles
	mux                  *http.ServeMux
	handler              http.Handler // instrumented handler, built once, shared by all listeners
	tsLocalClient        *local.Client
	appsDisplayed        prometheus.Gauge
	projectsDisplayed    prometheus.Gauge
	servicesDisplayed    prometheus.Gauge
	uniqueVisitors       *prometheus.GaugeVec
	seenVisitors         map[string]struct{}
	seenVisitorsMu       sync.Mutex
	httpRequestsInFlight prometheus.Gauge
	httpRequestsTotal    *prometheus.CounterVec
	httpRequestDuration  *prometheus.HistogramVec
}

// PageData represents the data passed to templates
type PageData struct {
	Config   *Config
	Apps     []IngressInfo
	Projects []IngressInfo
	Services []IngressInfo
	Error    string
	Status   Status
	Viewer   Viewer

	StylesheetVersion string
}

// Status is the cluster state shown by the indicator next to the title
type Status struct {
	Level string // "online", "demo" or "error"; selects the colour
	Text  string
}

// NewServer creates a new HTTP server
func NewServer(k8sClient *K8sClient, bookmarkManager *BookmarkManager, Version string) (*Server, error) {
	// Parse templates
	templates, err := template.ParseGlob("templates/*.html")
	if err != nil {
		return nil, err
	}

	stylesheet, err := os.ReadFile("static/style.css")
	if err != nil {
		return nil, err
	}
	stylesheetHash := sha256.Sum256(stylesheet)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	metricsPort := os.Getenv("METRICS_PORT")

	httpRequestsInFlight := prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "gohome_http_requests_in_flight",
		Help: "Current number of HTTP requests being served.",
	})
	prometheus.MustRegister(httpRequestsInFlight)

	httpRequestsTotal := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "gohome_http_requests_total",
		Help: "Total number of HTTP requests by status code and method.",
	}, []string{"code", "method"})
	prometheus.MustRegister(httpRequestsTotal)

	httpRequestDuration := prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "gohome_http_request_duration_seconds",
		Help:    "HTTP request duration in seconds by status code and method.",
		Buckets: prometheus.DefBuckets,
	}, []string{"code", "method"})
	prometheus.MustRegister(httpRequestDuration)

	appsDisplayed := prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "gohome_apps_displayed",
		Help: "Number of apps currently displayed on the homepage.",
	})
	prometheus.MustRegister(appsDisplayed)

	projectsDisplayed := prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "gohome_projects_displayed",
		Help: "Number of projects currently displayed on the homepage.",
	})
	prometheus.MustRegister(projectsDisplayed)

	servicesDisplayed := prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "gohome_services_displayed",
		Help: "Number of services currently displayed on the homepage.",
	})
	prometheus.MustRegister(servicesDisplayed)

	uniqueVisitors := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "gohome_unique_visitors",
		Help: "Unique visitors that have loaded the homepage, labelled by their Tailscale email.",
	}, []string{"email"})
	prometheus.MustRegister(uniqueVisitors)

	mux := http.NewServeMux()

	s := &Server{
		k8sClient:            k8sClient,
		bookmarkManager:      bookmarkManager,
		templates:            templates,
		port:                 port,
		metricsPort:          metricsPort,
		stylesheetVersion:    hex.EncodeToString(stylesheetHash[:6]),
		mux:                  mux,
		appsDisplayed:        appsDisplayed,
		projectsDisplayed:    projectsDisplayed,
		servicesDisplayed:    servicesDisplayed,
		uniqueVisitors:       uniqueVisitors,
		seenVisitors:         make(map[string]struct{}),
		httpRequestsInFlight: httpRequestsInFlight,
		httpRequestsTotal:    httpRequestsTotal,
		httpRequestDuration:  httpRequestDuration,
	}

	s.mux.HandleFunc("/", s.handleHome)
	s.mux.HandleFunc("/health", s.handleHealth)
	if s.metricsPort == "" {
		s.mux.Handle("/metrics", promhttp.Handler())
	}
	s.mux.HandleFunc("/version", func(w http.ResponseWriter, r *http.Request) {
		s.handleVersion(w, r, Version)
	})
	s.mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir("static/"))))

	// Build the instrumented handler once so that both the local TCP listener
	// and the tsnet listener share a single middleware chain and a single
	// in-flight gauge. Constructing it twice would still point at the same
	// metric objects, but would create two independent chain instances and
	// make the sharing implicit rather than guaranteed.
	s.handler = promhttp.InstrumentHandlerInFlight(s.httpRequestsInFlight,
		promhttp.InstrumentHandlerCounter(s.httpRequestsTotal,
			promhttp.InstrumentHandlerDuration(s.httpRequestDuration,
				s.mux,
			),
		),
	)

	return s, nil
}

// Handler returns the shared instrumented handler for the server, so it can
// be served over any listener (local TCP, tsnet, etc.) with all listeners
// contributing to the same set of metrics.
func (s *Server) Handler() http.Handler {
	return s.handler
}

// SetTailscaleClient wires up the tsnet LocalClient so that per-request
// WhoIs lookups can resolve the viewing user's identity.
func (s *Server) SetTailscaleClient(lc *local.Client) {
	s.tsLocalClient = lc
}

// Start starts the HTTP server on the configured local port.
func (s *Server) Start() error {
	log.Printf("Server starting on port %s", s.port)
	return http.ListenAndServe(":"+s.port, s.handler)
}

// MetricsPort returns the port that StartMetrics serves on, or "" if /metrics is
// served alongside the page instead.
func (s *Server) MetricsPort() string {
	return s.metricsPort
}

// StartMetrics serves only /metrics, on its own port. The metrics name the people
// who visit, so this keeps them away from anyone who can only reach the page.
func (s *Server) StartMetrics() error {
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.Handler())
	log.Printf("Serving metrics on port %s", s.metricsPort)
	return http.ListenAndServe(":"+s.metricsPort, mux)
}

// ServeListener serves the HTTP handler over an already-established net.Listener.
// This is used to serve over a tsnet listener.
func (s *Server) ServeListener(l net.Listener) error {
	srv := &http.Server{Handler: s.handler}
	log.Printf("Serving over listener: %s", l.Addr())
	return srv.Serve(l)
}

// handleHome handles the main homepage
func (s *Server) handleHome(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	// Load configuration and bookmarks
	config, err := s.bookmarkManager.GetConfig(ctx)
	if err != nil {
		log.Printf("Warning: Error loading config: %v", err)
		// Use default config if ConfigMap is not available
		config = &Config{
			Title:     "Go Home",
			Bookmarks: []Bookmark{},
		}
	}

	// Resolve the Tailscale identity of the requesting peer, if available.
	viewer := s.resolveViewer(ctx, r)

	// Record unique visitors by email. Only set the gauge label the first time
	// we see each address so the series persists across scrapes rather than
	// fluctuating on every request.
	if viewer.Login != "" {
		s.seenVisitorsMu.Lock()
		if _, seen := s.seenVisitors[viewer.Login]; !seen {
			s.seenVisitors[viewer.Login] = struct{}{}
			s.uniqueVisitors.With(prometheus.Labels{"email": viewer.Login}).Set(1)
		}
		s.seenVisitorsMu.Unlock()
	}

	status := Status{Level: "online", Text: "cluster online"}
	if s.k8sClient == nil {
		status = Status{Level: "demo", Text: "kubernetes not connected - showing demo data"}
	}

	// Load ingresses
	apps, projects, services, err := s.k8sClient.GetVisibleIngresses(ctx)
	if err != nil {
		log.Printf("Warning: Error loading ingresses: %v", err)
		// Continue with empty slices instead of failing
		apps = []IngressInfo{}
		projects = []IngressInfo{}
		services = []IngressInfo{}
		status = Status{Level: "error", Text: "couldn't load ingresses from the cluster"}
	}

	// Update the displayed gauges.
	s.appsDisplayed.Set(float64(len(apps)))
	s.projectsDisplayed.Set(float64(len(projects)))
	s.servicesDisplayed.Set(float64(len(services)))

	// Prepare page data
	data := PageData{
		Config:   config,
		Apps:     apps,
		Projects: projects,
		Services: services,
		Status:   status,
		Viewer:   viewer,

		StylesheetVersion: s.stylesheetVersion,
	}

	// Render template
	err = s.templates.ExecuteTemplate(w, "index.html", data)
	if err != nil {
		log.Printf("Error rendering template: %v", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
}

// handleHealth handles health checks
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("OK"))
}

// handleVersion handles returning version
func (s *Server) handleVersion(w http.ResponseWriter, _ *http.Request, Version string) {
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(Version))
}
