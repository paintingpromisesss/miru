package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"

	"time"

	"miru/internal/catalog"
	"miru/web"

	"miru/internal/server"
)

var (
	mode               = flag.String("mode", "standalone", "standalone or nikki")
	noAuth             = flag.Bool("no-auth", false, "Explicitly disable authentication, including on a LAN listener")
	version            = flag.Bool("version", false, "Print version and exit")
	check              = flag.Bool("check-config", false, "Validate startup configuration and exit")
	bind               = flag.String("bind", "127.0.0.1", "HTTP listen address")
	configPath         = flag.String("config", "/etc/mihomo/config.yaml", "Path to mihomo config.yaml")
	port               = flag.String("port", "8787", "HTTP server listen port")
	rulesDir           = flag.String("rules-dir", "/etc/mihomo/rules", "Directory for downloaded .mrs files")
	mihomoAPI          = flag.String("mihomo-api", "auto", "Mihomo API origin (auto: Nikki run profile; standalone: loopback port 9090)")
	mihomoSecret       = flag.String("mihomo-secret", "", "Mihomo API secret (optional, auto-read from config if empty)")
	githubToken        = flag.String("github-token", "", "GitHub personal access token (avoids API rate limits)")
	catalogRepo        = flag.String("catalog-repo", "MetaCubeX/meta-rules-dat", "GitHub repo with .mrs files (owner/name)")
	catalogRef         = flag.String("catalog-ref", "meta", "Git ref/branch for catalog")
	previewConcurrency = flag.Int("preview-concurrency", server.DefaultPreviewConcurrency, "Maximum concurrent previews (1–32)")
	refreshTTL         = flag.Duration("catalog-ttl", 12*time.Hour, "Catalog cache TTL in memory (default 12h)")
	githubProxy        = flag.String("github-proxy", "auto", "Proxy URL for GitHub requests ('auto' to read mixed-port/port from config, 'none' to disable)")

	AppVersion = "v1.0.0"
)

func main() {
	flag.Parse()
	if *version {
		fmt.Println(AppVersion)
		return
	}
	set := map[string]bool{}
	flag.Visit(func(f *flag.Flag) { set[f.Name] = true })
	for key, env := range map[string]string{"mode": "MIRU_MODE", "bind": "MIRU_BIND", "config": "MIRU_CONFIG", "port": "MIRU_PORT", "rules-dir": "MIRU_RULES_DIR", "mihomo-api": "MIRU_MIHOMO_API", "mihomo-secret": "MIRU_MIHOMO_SECRET", "github-token": "MIRU_GITHUB_TOKEN", "github-proxy": "MIRU_GITHUB_PROXY", "no-auth": "MIRU_NO_AUTH", "preview-concurrency": "MIRU_PREVIEW_CONCURRENCY"} {
		if !set[key] {
			if value := os.Getenv(env); value != "" {
				if err := flag.Set(key, value); err != nil {
					log.Fatal(err)
				}
				set[key] = true
			}
		}
	}
	if *previewConcurrency < 1 || *previewConcurrency > server.MaxPreviewConcurrency {
		log.Fatal("preview-concurrency must be between 1 and 32")
	}
	effectivePath := ""
	if *mode == "nikki" {
		if !set["config"] {
			*configPath = "/etc/nikki/mixin.yaml"
		}
		if !set["rules-dir"] {
			*rulesDir = "/etc/nikki/run/ruleset"
		}
		if !set["catalog-repo"] {
			*catalogRepo = "paintingpromisesss/tachyon-mihomo"
		}
		if !set["catalog-ref"] && *catalogRepo == "paintingpromisesss/tachyon-mihomo" {
			*catalogRef = "generated"
		}
		if !set["github-proxy"] {
			*githubProxy = "none"
		}
		effectivePath = "/etc/nikki/run/config.yaml"
	} else if *mode != "standalone" {
		log.Fatal("mode must be standalone or nikki")
	}
	access, err := loadAdminAccess(*bind, *port, *noAuth)
	if err != nil {
		log.Fatal(err)
	}

	if *mihomoAPI == "auto" {
		if *mode == "nikki" {
			*mihomoAPI = ""
		} else {
			*mihomoAPI = "http://127.0.0.1:9090"
		}
	} else if !server.ValidControllerOrigin(*mihomoAPI) {
		log.Fatal("Invalid Mihomo API origin (use auto or http(s)://host[:port])")
	}
	editor, resolvedProxy, err := loadStartupConfig(*mode, *configPath, effectivePath, *githubProxy)
	if err != nil {
		log.Fatal(err)
	}

	if *check {
		fmt.Println("Configuration OK")
		return
	}
	if err := os.MkdirAll(*rulesDir, 0755); err != nil {
		log.Fatalf("Could not ensure rules directory %s: %v", *rulesDir, err)
	}
	if access.insecureLAN {
		log.Print("WARNING: LAN admin HTTP is enabled; credentials and admin traffic are not encrypted")
	}
	if *noAuth {
		log.Print("WARNING: admin authentication is disabled; anyone who can reach the listener can change settings")
	}

	if resolvedProxy != "" {
		log.Print("[Catalog] Routing GitHub requests through the configured proxy")
	}

	cat, catalogs := catalog.NewSources(*catalogRepo, *catalogRef, *githubToken, *refreshTTL, resolvedProxy)

	srv := server.New(server.Config{
		Editor:             editor,
		PreviewConcurrency: *previewConcurrency,
		Catalog:            cat,
		RulesDir:           *rulesDir,
		MihomoAPI:          *mihomoAPI,
		MihomoSecret:       *mihomoSecret,
		ConfigPath:         *configPath,
		Mode:               *mode, EffectivePath: effectivePath, Catalogs: catalogs,
	})

	mux := http.NewServeMux()
	srv.RegisterRoutes(mux)
	web.RegisterMRSAssets(mux)

	addr := access.listenAddr
	fmt.Printf("Miru %s listening on http://%s (config: %s)\n", AppVersion, addr, *configPath)

	httpServer := &http.Server{
		Addr:              addr,
		Handler:           access.wrap(mux, AppVersion),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      150 * time.Second, // enough for a bounded apply and a separate recovery

		IdleTimeout: 60 * time.Second,
	}

	if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("HTTP server failed: %v", err)
	}
}
