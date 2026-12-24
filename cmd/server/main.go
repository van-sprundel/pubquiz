package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"pubquiz/internal/auth"
	"pubquiz/internal/config"
	"pubquiz/internal/db"
	"pubquiz/internal/handler"
	"pubquiz/internal/hub"
)

func main() {
	cfg := config.Load()

	store, err := db.Open(cfg.DBPath)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer store.Close()

	authMgr := auth.New(cfg.SessionSecret, cfg.AdminPassword, store)
	sseHub := hub.New()
	h := handler.NewWithOptions(store, authMgr, sseHub, cfg.UploadDir, handler.Options{
		APIToken:       cfg.APIToken,
		TypeSafeAPIKey: cfg.TypeSafeAPIKey,
		TypeSafeModel:  cfg.TypeSafeModel,
		TypeSafeURL:    cfg.TypeSafeURL,
	})

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           h.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
		// WriteTimeout is intentionally 0 so long-lived SSE streams stay open.
	}

	go func() {
		log.Printf("Pubquiz server listening on http://localhost:%s (db: %s)", cfg.Port, cfg.DBPath)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("listen: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	log.Println("Shutting down...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}
