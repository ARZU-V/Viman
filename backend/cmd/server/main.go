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
	"github.com/ARZU-V/viman/internal/github"
	dockerrt "github.com/ARZU-V/viman/internal/runtime/docker"
	"github.com/ARZU-V/viman/internal/server"
	"github.com/ARZU-V/viman/internal/sysinfo"
)

func main() {
	githubConfig, err := github.LoadConfig()
	var githubClient *github.Client
	if err == nil {
		githubClient = github.NewClient(githubConfig)
	} else if !errors.Is(err, github.ErrNotConfigured) {
		// GitHub is an optional integration. Keep unrelated API routes available
		// when its credentials are absent or misconfigured.
		log.Printf("GitHub integration disabled: %v", err)
	}

	dockerRuntime, err := dockerrt.New("./data/repos")
	if err != nil {
		log.Printf("Docker runtime disabled: %v", err)
	} else {
		defer dockerRuntime.Close()
	}

	apiHandler := api.NewHandlers(githubClient, dockerRuntime)

	cfg, err := config.ConfigRead()
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	router := api.InitRouter(apiHandler)

	srv := server.New(&cfg, router)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := srv.Run(ctx); err != nil {
		log.Fatalf("server: %v", err)
	}
	log.Println("bye")
	sysinfo.NewCollector().Collect()
}
