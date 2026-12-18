package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/ivan/rmm/internal/server/api"
	"github.com/ivan/rmm/internal/server/auth"
	"github.com/ivan/rmm/internal/server/db"
	"github.com/ivan/rmm/internal/server/hub"
	"github.com/ivan/rmm/internal/server/rustdesk"
	"github.com/ivan/rmm/internal/server/storage"
	"github.com/ivan/rmm/internal/server/valkey"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	pgDSN := envOr("RMM_PG_DSN", "postgres://rmm:rmm_dev_password@127.0.0.1:15432/rmm?sslmode=disable")
	valkeyAddr := envOr("RMM_VALKEY_ADDR", "127.0.0.1:16379")
	publicHost := envOr("RMM_PUBLIC_HOST", detectPrimaryLANIP())
	s3Endpoint := envOr("RMM_S3_ENDPOINT", "http://"+publicHost+":18333")
	s3AccessKey := envOr("RMM_S3_ACCESS_KEY", "rmm-access-key")
	s3SecretKey := envOr("RMM_S3_SECRET_KEY", "rmm-secret-key-change-in-prod")
	s3Bucket := envOr("RMM_S3_BUCKET", "rmm-artifacts")
	agentAddr := envOr("RMM_AGENT_LISTEN", "0.0.0.0:8443")
	adminAddr := envOr("RMM_ADMIN_LISTEN", "0.0.0.0:8090")

	_, agentPort, err := net.SplitHostPort(agentAddr)
	if err != nil {
		agentPort = "8443"
	}
	agentWSURL := envOr("RMM_AGENT_WS_URL", "wss://"+publicHost+":"+agentPort+"/agent/ws")

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// 1. Connect PostgreSQL & run schema migrations
	store, err := db.New(ctx, pgDSN)
	if err != nil {
		logger.Error("failed to initialize PostgreSQL", "err", err)
		os.Exit(1)
	}
	defer store.Close()

	// 2. Connect Valkey
	vk, err := valkey.New(ctx, valkeyAddr)
	if err != nil {
		logger.Error("failed to initialize Valkey", "err", err)
		os.Exit(1)
	}
	defer func() { _ = vk.Close() }()

	// 3. Connect SeaweedFS S3 (retrying briefly if SeaweedFS S3 gateway is still warming up)
	var s3Store *storage.Store
	for attempt := 1; attempt <= 15; attempt++ {
		s3Store, err = storage.NewS3(ctx, s3Endpoint, s3AccessKey, s3SecretKey, s3Bucket)
		if err == nil {
			break
		}
		logger.Warn("waiting for SeaweedFS S3 gateway...", "attempt", attempt, "endpoint", s3Endpoint, "err", err)
		time.Sleep(2 * time.Second)
	}
	if err != nil {
		logger.Error("failed to initialize SeaweedFS S3", "err", err)
		os.Exit(1)
	}

	// 4. Load/Create persistent Root CA + Server TLS + Ed25519 Script Signing keys
	sanHosts := collectSANHosts(publicHost, os.Getenv("RMM_EXTRA_SANS"))
	pkiBundle, err := store.LoadOrCreatePKI(ctx, sanHosts)
	if err != nil {
		logger.Error("failed to initialize PKI", "err", err)
		os.Exit(1)
	}
	tlsCfg, err := pkiBundle.ServerTLSConfig()
	if err != nil {
		logger.Error("failed to build TLS config", "err", err)
		os.Exit(1)
	}

	// 5. Seed default organization, bootstrap enrollment token, global computer types, and baseline monitor rules
	org, tok, err := store.EnsureDefaultOrgAndToken(ctx)
	if err != nil {
		logger.Error("failed to ensure default org/token", "err", err)
		os.Exit(1)
	}
	if err := store.EnsureDefaultComputerGroups(ctx); err != nil {
		logger.Error("failed to seed default computer groups", "err", err)
		os.Exit(1)
	}
	if err := store.EnsureDefaultMonitorRules(ctx); err != nil {
		logger.Error("failed to seed default monitor rules", "err", err)
		os.Exit(1)
	}

	// 6. Phase 5: Bootstrap break-glass local admin & optional env-var OIDC provider
	bootstrapAuthAndOIDC(ctx, store, logger)

	agentHub := hub.New(store, vk, s3Store, pkiBundle, logger)
	agentHub.StartReconciler(ctx)
	apiSrv := api.New(store, vk, s3Store, agentHub, pkiBundle, org.ID, agentWSURL, logger)
	_, adminPort, err := net.SplitHostPort(adminAddr)
	if err != nil {
		adminPort = "8090"
	}
	rdHost := envOr("RMM_RUSTDESK_HOST", publicHost)
	rdRelay := envOr("RMM_RUSTDESK_RELAY", rdHost)
	rdKey := strings.TrimSpace(os.Getenv("RMM_RUSTDESK_KEY"))
	rdKeyFile := envOr("RMM_RUSTDESK_KEY_FILE", "/etc/rustdesk-server/id_ed25519.pub")
	rdAPIURL := envOr("RMM_RUSTDESK_API_URL", "http://"+publicHost+":"+adminPort)
	rdMgr := rustdesk.NewManager(rdHost, rdRelay, rdKey, rdKeyFile)
	rdMgr.SetAPIURL(rdAPIURL)
	apiSrv.SetRustDesk(rdMgr)
	if rdCfg := rdMgr.Config(); rdCfg.Enabled {
		logger.Info("self-hosted RustDesk relay configured",
			"host", rdCfg.Host,
			"relay", rdCfg.Relay,
			"api", rdCfg.API,
			"installer_available", rdCfg.InstallerAvailable,
			"installer_sidecar", rdCfg.InstallerSidecar,
		)
	}
	if err := apiSrv.SyncBuiltinAgentReleases(ctx); err != nil {
		logger.Warn("failed to sync one or more built-in agent releases", "err", err)
	}

	agentHTTPSrv := &http.Server{
		Addr:      agentAddr,
		Handler:   apiSrv.AgentMux(),
		TLSConfig: tlsCfg,
	}
	adminHTTPSrv := &http.Server{
		Addr:    adminAddr,
		Handler: apiSrv.AdminMux(),
	}

	go func() {
		logger.Info("starting Agent mTLS & Enrollment Gateway", "listen", agentAddr, "ws_url", agentWSURL)
		if err := agentHTTPSrv.ListenAndServeTLS("", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("agent mTLS server error", "err", err)
			os.Exit(1)
		}
	}()

	go func() {
		logger.Info("starting Technician API & Web Console",
			"url", "http://localhost"+":"+strings.Split(adminAddr, ":")[1],
			"s3_endpoint", s3Endpoint,
			"bootstrap_token", tok.Token,
		)
		if err := adminHTTPSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("admin server error", "err", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	logger.Info("shutting down RMM Control Plane...")
	apiSrv.StopBackgroundTimers()
	shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = agentHTTPSrv.Shutdown(shutCtx)
	_ = adminHTTPSrv.Shutdown(shutCtx)
}

func bootstrapAuthAndOIDC(ctx context.Context, store *db.Store, logger *slog.Logger) {
	if count, err := store.CountUsers(ctx); err == nil && count == 0 {
		email := envOr("RMM_ADMIN_EMAIL", "admin@rmm.local")
		pass := strings.TrimSpace(os.Getenv("RMM_ADMIN_PASSWORD"))
		generated := false
		if pass == "" {
			if tok, err := auth.RandomToken(12); err == nil {
				pass = tok
				generated = true
			}
		}
		if pass != "" {
			if hash, err := auth.HashPassword(pass); err == nil {
				if u, err := store.CreateLocalUser(ctx, email, "Break-Glass Administrator", "admin", hash, nil); err == nil {
					if generated {
						logger.Info("created initial break-glass local admin account",
							"email", u.Email,
							"password", pass,
							"hint", "set RMM_ADMIN_PASSWORD or change in Auth, OIDC & Governance console",
						)
					} else {
						logger.Info("created initial break-glass local admin account from RMM_ADMIN_PASSWORD", "email", u.Email)
					}
				}
			}
		}
	}

	if issuer := strings.TrimSpace(os.Getenv("RMM_OIDC_ISSUER")); issuer != "" {
		clientID := strings.TrimSpace(os.Getenv("RMM_OIDC_CLIENT_ID"))
		if clientID != "" {
			prov, err := store.UpsertOIDCProviderBySlug(ctx, &db.OIDCProvider{
				Name:           envOr("RMM_OIDC_NAME", "Corporate SSO (OIDC)"),
				Slug:           envOr("RMM_OIDC_SLUG", "env-oidc"),
				IssuerURL:      issuer,
				ClientID:       clientID,
				ClientSecret:   strings.TrimSpace(os.Getenv("RMM_OIDC_CLIENT_SECRET")),
				RedirectURL:    strings.TrimSpace(os.Getenv("RMM_OIDC_REDIRECT_URL")),
				Scopes:         envOr("RMM_OIDC_SCOPES", "openid profile email groups"),
				GroupClaim:     envOr("RMM_OIDC_GROUP_CLAIM", "groups"),
				AdminGroups:    splitCSV(os.Getenv("RMM_OIDC_ADMIN_GROUPS")),
				OperatorGroups: splitCSV(os.Getenv("RMM_OIDC_OPERATOR_GROUPS")),
				ViewerGroups:   splitCSV(os.Getenv("RMM_OIDC_VIEWER_GROUPS")),
				DefaultRole:    envOr("RMM_OIDC_DEFAULT_ROLE", "viewer"),
				AutoProvision:  true,
				Enabled:        true,
			})
			if err != nil {
				logger.Warn("failed to bootstrap OIDC provider from env vars", "err", err)
			} else {
				logger.Info("bootstrapped OIDC SSO provider from environment", "name", prov.Name, "slug", prov.Slug, "issuer", prov.IssuerURL)
			}
		}
	}

	if strings.EqualFold(strings.TrimSpace(os.Getenv("RMM_AUTH_ENFORCE")), "true") {
		if cfg, err := store.GetAuthSettings(ctx); err == nil && !cfg.EnforceAuth {
			cfg.EnforceAuth = true
			if _, err := store.UpdateAuthSettings(ctx, *cfg); err == nil {
				logger.Info("enabled strict authentication enforcement via RMM_AUTH_ENFORCE=true")
			}
		}
	}
}

func splitCSV(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func envOr(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func detectPrimaryLANIP() string {
	conn, err := net.Dial("udp", "192.168.100.177:80")
	if err == nil {
		defer func() { _ = conn.Close() }()
		if ua, ok := conn.LocalAddr().(*net.UDPAddr); ok && !ua.IP.IsLoopback() {
			return ua.IP.String()
		}
	}
	return "127.0.0.1"
}

func collectSANHosts(primary, extraCSV string) []string {
	hosts := []string{"localhost", "127.0.0.1", primary}
	ifaces, _ := net.Interfaces()
	for _, iface := range ifaces {
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok && ipnet.IP.To4() != nil {
				hosts = append(hosts, ipnet.IP.String())
			}
		}
	}
	for _, p := range strings.Split(extraCSV, ",") {
		if p = strings.TrimSpace(p); p != "" {
			hosts = append(hosts, p)
		}
	}
	return hosts
}
