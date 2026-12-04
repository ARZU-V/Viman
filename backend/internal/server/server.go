package server

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/ARZU-V/viman/internal/config"
)

type Server struct {
	http *http.Server
}

func New(cfg *config.AppConfig, handler http.Handler) *Server {
	addr := fmt.Sprintf("%s:%d", cfg.Server.Host, cfg.Server.Port)
	return &Server{
		http: &http.Server{
			Addr:        addr,
			Handler:     handler,
			ReadTimeout: 10 * time.Second,
			// Deploys run in the background, but the legacy POST /runtime
			// endpoint still builds inside the request, so allow it 5 minutes.
			WriteTimeout: 6 * time.Minute,
			IdleTimeout:  60 * time.Second,
		},
	}
}

func (s *Server) Run(ctx context.Context) error {
	errCh := make(chan error, 1)
	go func() {
		log.Printf("Listening on %s", s.http.Addr)
		if err := s.http.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()
	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		log.Println("shutting down...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return s.http.Shutdown(shutdownCtx)
	}

}
