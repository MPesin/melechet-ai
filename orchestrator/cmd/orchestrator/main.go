// Command orchestrator is the platform backend: the public API and web app on
// one port, the worker-facing API on another, and the scheduler.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
	_ "time/tzdata" // the runtime image has no timezone database

	"melechetai/internal/engine"
	"melechetai/internal/hub"
	"melechetai/internal/llm"
	"melechetai/internal/mail"
	"melechetai/internal/notify"
	"melechetai/internal/secure"
	"melechetai/internal/server"
	"melechetai/internal/store"
)

// hostname is this container's id as Docker sets it, which is how the
// orchestrator names itself to the Docker API.
func hostname() string {
	h, _ := os.Hostname()
	return h
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func must(key string) string {
	v := os.Getenv(key)
	if v == "" {
		slog.Error("missing required setting", "env", key)
		os.Exit(1)
	}
	return v
}

// publicAddress is where a browser reaches this app: Caddy's host name and
// HTTPS port, the port left out when it is 443.
func publicAddress(domain, port string) string {
	if port == "443" {
		return "https://" + domain
	}
	return "https://" + net.JoinHostPort(domain, port)
}

func envNum(key string, fallback float64) float64 {
	if v, err := strconv.ParseFloat(os.Getenv(key), 64); err == nil {
		return v
	}
	return fallback
}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if len(os.Args) > 1 && os.Args[1] == "account" {
		if err := account(ctx, os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err := run(ctx); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	keys, err := secure.LoadKeys(must("MASTER_KEY_FILE"))
	if err != nil {
		return err
	}
	st, err := store.Open(ctx, must("DATABASE_URL"), keys)
	if err != nil {
		return err
	}
	defer st.Close()
	pii, err := store.OpenPII(ctx, must("PII_DATABASE_URL"), keys)
	if err != nil {
		return err
	}
	defer pii.Close()
	// A live event reaches only the members of its project.
	member := func(ctx context.Context, userID, projectID string) bool {
		_, err := st.Q().ProjectRole(ctx, userID, projectID)
		return err == nil
	}
	h, err := hub.New(ctx, must("REDIS_URL"), member)
	if err != nil {
		return err
	}
	publicURL := publicAddress(must("APP_DOMAIN"), env("HTTPS_PORT", "443"))
	push, err := notify.NewWebPush(ctx, st, publicURL)
	if err != nil {
		return err
	}
	notifier := notify.New(st, h, push)

	eng := engine.New(engine.Config{
		Instance:       os.Getenv("INSTANCE"),
		DataDir:        must("DATA_DIR"),
		DockerSocket:   env("DOCKER_SOCKET", "/var/run/docker.sock"),
		WorkerImage:    env("WORKER_IMAGE", "agent-worker:latest"),
		WorkerNetwork:  must("WORKER_NETWORK"),
		RunNetworks:    env("WORKER_NETWORK_PER_RUN", "1") == "1",
		WorkerSubnets:  env("WORKER_SUBNETS", "10.213.0.0/16"),
		SelfContainer:  env("ORCHESTRATOR_CONTAINER", hostname()),
		WorkerRuntime:  os.Getenv("WORKER_RUNTIME"),
		EgressMaxBytes: int64(envNum("EGRESS_MAX_MB_PER_RUN", 2000)) << 20,
		MaxRepoBytes:   int64(envNum("MAX_REPO_MB", 500)) << 20,
		InternalURL:    must("INTERNAL_URL"),
		EgressURL:      must("EGRESS_URL"),
		Providers: []llm.Provider{
			llm.NewAnthropic(os.Getenv("ANTHROPIC_BASE_URL")),
			llm.NewOpenAI(os.Getenv("OPENAI_BASE_URL")),
		},
		MaxRuns:              int(envNum("MAX_CONCURRENT_RUNS", 4)),
		MaxRunsPerPerson:     int(envNum("MAX_RUNS_PER_PERSON", 3)),
		MaxProjectsPerPerson: int(envNum("MAX_PROJECTS_PER_PERSON", 20)),
		RunBudgetUSD:         envNum("RUN_BUDGET_USD", 3),
		RunMaxTurns:          int(envNum("RUN_MAX_TURNS", 80)),
		AllowFake:            os.Getenv("ALLOW_FAKE_PROVIDER") == "1",
	}, st, pii, h, notifier)
	if err := eng.Seed(ctx); err != nil {
		return err
	}
	sender, err := mail.New(mail.Config{Host: os.Getenv("SMTP_HOST"), Port: os.Getenv("SMTP_PORT"), Username: os.Getenv("SMTP_USERNAME"),
		Password: os.Getenv("SMTP_PASSWORD"), From: os.Getenv("SMTP_FROM"), TLS: os.Getenv("SMTP_TLS")})
	if err != nil {
		return err
	}
	if sender == nil {
		slog.Info("no mail server set (SMTP_HOST): creating an account with an email address and password reset are off")
	}
	auth, err := server.NewAuth(server.AuthConfig{PublicURL: publicURL, GoogleClientID: os.Getenv("GOOGLE_CLIENT_ID"),
		GoogleClientSecret: os.Getenv("GOOGLE_CLIENT_SECRET"), OpenSignup: os.Getenv("SIGNUP") == "open", Mail: sender}, st, pii)
	if err != nil {
		return err
	}
	if any, err := pii.AnyLogin(ctx); err == nil && !any {
		if n, _ := st.Q().UserCount(ctx); n > 0 { // accounts from before the platform kept its own
			slog.Warn("no account can sign in yet; give the admin's an address and password with: docker compose exec orchestrator orchestrator account admin EMAIL")
		} else {
			slog.Warn("no account can sign in yet; make the admin's with: docker compose exec orchestrator orchestrator account add EMAIL \"NAME\"")
		}
	}
	srv, err := server.New(st, pii, eng, h, push, auth, publicURL)
	if err != nil {
		return err
	}

	public := &http.Server{Addr: env("LISTEN_ADDR", ":8080"), Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	internal := &http.Server{Addr: env("INTERNAL_LISTEN_ADDR", ":8081"), Handler: eng.InternalHandler(), ReadHeaderTimeout: 10 * time.Second}
	egress := &http.Server{Addr: env("EGRESS_LISTEN_ADDR", ":3128"), Handler: eng.EgressHandler(), ReadHeaderTimeout: 10 * time.Second}
	errs := make(chan error, 3)
	for _, s := range []*http.Server{public, internal, egress} {
		go func() {
			if err := s.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
				errs <- err
			}
		}()
	}
	go eng.Run(ctx)
	slog.Info("orchestrator started", "public", public.Addr, "internal", internal.Addr, "egress", egress.Addr)

	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = public.Shutdown(shutdown)
	_ = internal.Shutdown(shutdown)
	return nil
}
