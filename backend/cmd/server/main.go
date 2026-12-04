package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/ARZU-V/viman/internal/assistant"
	"github.com/ARZU-V/viman/internal/auth"
	"github.com/ARZU-V/viman/internal/mcp"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/ARZU-V/viman/internal/api"
	"github.com/ARZU-V/viman/internal/config"
	"github.com/ARZU-V/viman/internal/db"
	"github.com/ARZU-V/viman/internal/deploy"
	"github.com/ARZU-V/viman/internal/github"
	"github.com/ARZU-V/viman/internal/proxy"
	"github.com/ARZU-V/viman/internal/proxy/caddy"
	runtimert "github.com/ARZU-V/viman/internal/runtime"
	dockerrt "github.com/ARZU-V/viman/internal/runtime/docker"
	"github.com/ARZU-V/viman/internal/server"
	"github.com/ARZU-V/viman/internal/webhook"
)

func main() {
	resetLogin := flag.Bool("reset-login", false, "delete the dashboard account, sessions and API tokens, then exit")
	flag.Parse()
	cfg, err := config.ConfigRead()
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	// GitHub is optional: without it the repo list is unavailable but other
	// routes still work.
	githubConfig, err := github.LoadConfig()
	var githubClient *github.Client
	var tokens deploy.TokenSource
	if err == nil {
		githubClient = github.NewClient(githubConfig)
		tokens = githubClient
	} else if !errors.Is(err, github.ErrNotConfigured) {
		log.Printf("GitHub integration disabled: %v", err)
	}

	// Assign to the interface only on success. Putting a nil *Engine into a
	// runtime.Runtime would make the interface non-nil, and the "runtime is
	// nil" checks would let a nil pointer through.
	var rt runtimert.Runtime
	if engine, err := dockerrt.New("./data/repos"); err != nil {
		log.Printf("Docker runtime disabled: %v", err)
	} else {
		rt = engine
		defer engine.Close()
	}

	var px proxy.Proxy
	if cfg.Proxy.Enabled {
		px = caddy.New(cfg.Proxy.CaddyAdmin, cfg.Proxy.Listen)
	}

	// SQLite database (database.path in configs/config.yaml); migrations run
	// automatically on start.
	database, err := db.Open(cfg.Database.Path)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer database.Close()
	log.Printf("Database: %s", cfg.Database.Path)

	// "-reset-login": forgot the password. Deletes the owner account,
	// sessions and API tokens; the dashboard then asks to create one again.
	if *resetLogin {
		if err := auth.New(database).Reset(context.Background()); err != nil {
			log.Fatalf("reset login: %v", err)
		}
		log.Printf("Login reset. Start the server and open the dashboard on this machine to create a new account.")
		return
	}

	deployer := deploy.NewService(rt, px, tokens, deploy.NewStore(database), cfg.Domain.Base)

	handlers := api.NewHandlers(githubClient, rt, px, deployer)
	// Dashboard chat: users bring their own Anthropic key; the tools call this API.
	// Dashboard login. The chat's tools call this API with an in-memory token.
	authSvc := auth.New(database)
	handlers.SetAuth(authSvc)
	chatTools := mcp.NewTools(fmt.Sprintf("http://127.0.0.1:%d", cfg.Server.Port))
	chatTools.Token = authSvc.InternalToken()
	handlers.SetAssistant(&assistant.Runner{Tools: chatTools})
	if setup, err := authSvc.SetupNeeded(context.Background()); err == nil && setup {
		log.Printf("No owner account yet: open the dashboard on this machine to create one")
	}

	router := api.InitRouter(handlers)
	srv := server.New(&cfg, router)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// GitHub webhooks (auto-deploy on push, PR previews) on their own
	// listener, so only POST /github is ever published to the internet.
	if githubClient != nil && githubConfig.WebhookSecret != "" {
		host := cfg.Webhooks.Subdomain + "." + cfg.Domain.Base
		deployer.Reserve(cfg.Webhooks.Subdomain)
		handlers.SetWebhookInfo(api.WebhookInfo{Enabled: true, URL: "https://" + host + "/github"})
		go runWebhooks(ctx, cfg.Webhooks.Listen, webhook.New(githubConfig.WebhookSecret, deployer, githubClient))
		if px != nil {
			go func() {
				if err := px.AddRoute(ctx, host, upstreamAddr(cfg.Webhooks.Listen)); err != nil {
					log.Printf("webhooks: route %s: %v", host, err)
				}
			}()
		}
	} else {
		log.Printf("Webhooks disabled: set GITHUB_WEBHOOK_SECRET in .env to auto-deploy on push")
	}

	// Re-point routes at containers that kept running while Viman was down.
	go deployer.Reconcile(ctx)

	if err := srv.Run(ctx); err != nil {
		log.Fatalf("server: %v", err)
	}
	log.Println("bye")
}

func runWebhooks(ctx context.Context, addr string, h http.Handler) {
	s := &http.Server{Addr: addr, Handler: h, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.Shutdown(shutdown)
	}()
	log.Printf("Webhooks listening on %s (POST /github)", addr)
	if err := s.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Printf("webhooks: %v", err)
	}
}

// upstreamAddr turns a listen address into one Caddy can dial.
func upstreamAddr(listen string) string {
	if strings.HasPrefix(listen, ":") || strings.HasPrefix(listen, "0.0.0.0:") {
		return "127.0.0.1:" + listen[strings.LastIndex(listen, ":")+1:]
	}
	return listen
}
