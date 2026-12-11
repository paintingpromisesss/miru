package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"miru/internal/catalog"
	"miru/internal/config"
	"miru/web"
)

type Server struct {
	traces operationStore

	restartService func(context.Context) error // test seam for native Nikki restart only

	manual         manualUpdates
	editor         *config.YAMLEditor
	catalog        *catalog.Catalog
	rulesDir       string
	mihomoAPI      string
	mihomoSecret   string
	configPath     string
	httpClient     *http.Client
	mode           string
	effectivePath  string
	apply          func() error
	txMu           sync.Mutex
	published      atomic.Pointer[configSnapshot]
	snapshotMu     sync.Mutex
	editing        bool // protected by snapshotMu; while true, serve last complete publication
	previewSlots   chan struct{}
	pendingDeletes []string
	catalogs       map[string]*catalog.Catalog
	previewClient  *http.Client
}

type Config struct {
	Editor             *config.YAMLEditor
	Catalog            *catalog.Catalog
	RulesDir           string
	MihomoAPI          string
	MihomoSecret       string
	ConfigPath         string
	Mode               string
	EffectivePath      string
	PreviewConcurrency int
	Apply              func() error // optional injection for tests
	Catalogs           map[string]*catalog.Catalog
}

func New(cfg Config) *Server {
	if cfg.Mode == "" {
		cfg.Mode = "standalone"
	}
	limit := cfg.PreviewConcurrency
	if limit <= 0 || limit > MaxPreviewConcurrency {
		limit = DefaultPreviewConcurrency
	}
	srv := &Server{
		previewSlots: make(chan struct{}, limit),
		editor:       cfg.Editor,
		catalog:      cfg.Catalog,
		rulesDir:     cfg.RulesDir,
		mihomoAPI:    strings.TrimRight(cfg.MihomoAPI, "/"),
		mihomoSecret: cfg.MihomoSecret,
		configPath:   cfg.ConfigPath,
		httpClient:   &http.Client{Timeout: 10 * time.Second},
		mode:         cfg.Mode, effectivePath: cfg.EffectivePath, apply: cfg.Apply, catalogs: cfg.Catalogs,
	}
	_, _ = srv.refreshSnapshotLocked() // invalid inputs fail closed on the first config read
	return srv
}

func (s *Server) RegisterRoutes(mux *http.ServeMux) {
	api := http.NewServeMux()
	mux.Handle("/api/", boundedAPI(api))
	api.HandleFunc("/api/local", s.handleLocal)
	api.HandleFunc("/api/catalog", s.handleCatalog)
	api.HandleFunc("/api/catalog/refresh", s.handleCatalog)
	api.HandleFunc("/api/providers/refresh", s.traceProviderRefresh(s.handleProviderRefresh))
	api.HandleFunc("/api/rules", s.guardMutation(s.handleRules))
	api.HandleFunc("/api/rules/preview", s.handleRulePreview)
	api.HandleFunc("/api/rules/preview/mrs", s.handleMRSTransport)
	api.HandleFunc("/api/rules/preview/export", s.handleRulePreview)
	api.HandleFunc("/api/inline-rulesets", s.guardMutation(s.handleInlineRulesets))
	api.HandleFunc("/api/proxy-groups", s.guardMutation(s.handleProxyGroups))
	api.HandleFunc("/api/proxy-providers", s.guardMutation(s.handleProxyProviders))
	api.HandleFunc("/api/raw-rules", s.guardMutation(s.handleRawRules))
	api.HandleFunc("/api/domains", s.guardMutation(s.handleDomains))
	api.HandleFunc("/api/raw-rules/move", s.guardMutation(s.handleMoveRawRule))
	api.HandleFunc("/api/quic/global", s.guardMutation(s.handleGlobalQuic))
	api.HandleFunc("/api/reload", s.guard(s.handleReload))
	api.HandleFunc("/api/mihomo/status", s.handleMihomoStatus)
	api.HandleFunc("/api/operations/", s.handleOperation)

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && r.URL.Path != "/index.html" {
			http.NotFound(w, r)
			return
		}
		data, err := web.Files.ReadFile("index.html")
		if err != nil {
			http.Error(w, "Index file not found", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		w.Write(data)
	})
}

type ErrorResponse struct {
	Error string `json:"error"`
}

type SuccessResponse struct {
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, ErrorResponse{Error: msg})
}
