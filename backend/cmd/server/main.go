package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/signal"
	"syscall"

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
)

func main() {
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

	deployer := deploy.NewService(rt, px, tokens, deploy.NewStore(database), cfg.Domain.Base)

	router := api.InitRouter(api.NewHandlers(githubClient, rt, px, deployer))
	srv := server.New(&cfg, router)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Re-point routes at containers that kept running while Viman was down.
	go deployer.Reconcile(ctx)

	if err := srv.Run(ctx); err != nil {
		log.Fatalf("server: %v", err)
	}
	log.Println("bye")
}
