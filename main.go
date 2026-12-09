package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"ai-web/auth"
	"ai-web/config"
	"ai-web/db"
	"ai-web/server"
)

//go:embed all:static
var staticFS embed.FS

func main() {
	cfg := config.Load()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	fmt.Println("[db] Connecting to PostgreSQL...")
	database, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("[fatal] Database connection failed: %v", err)
	}
	defer database.Close()

	if err := auth.EnsureOwner(context.Background(), database, cfg.AuthUsername, cfg.AuthPassword); err != nil {
		log.Fatalf("[fatal] Owner authentication error: %v", err)
	}

	if err := database.MigrateToAccounts(context.Background(), cfg.AuthUsername); err != nil {
		log.Fatalf("[fatal] Moving existing data to the owner account failed: %v", err)
	}
	if err := database.CreateIndexes(context.Background()); err != nil {
		log.Fatalf("[fatal] Creating indexes failed: %v", err)
	}

	if cfg.AuthEmail != "" {
		if !auth.ValidEmail(cfg.AuthEmail) {
			log.Printf("[auth] AUTH_EMAIL %q is not a valid email address; ignored", cfg.AuthEmail)
		} else if err := database.SetUserEmail(context.Background(), cfg.AuthUsername, cfg.AuthEmail); err != nil {
			log.Printf("[auth] Could not set the owner's email (is another account using it?): %v", err)
		}
	}

	_ = database.PruneSessions(context.Background())
	fmt.Printf("[auth] Owner user '%s' ready (sign-up %s)\n", cfg.AuthUsername, map[bool]string{true: "open", false: "closed"}[cfg.AllowRegistration])

	srv := server.New(cfg, database, staticFS)

	httpServer := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      srv.Routes(),
		ReadTimeout:  60 * time.Second,
		WriteTimeout: 0, // Unset for SSE streaming!
		IdleTimeout:  120 * time.Second,
	}

	go func() {
		fmt.Printf("[server] ai-web running at http://localhost:%s\n", cfg.Port)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("[fatal] Server error: %v", err)
		}
	}()

	// Graceful shutdown
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	fmt.Println("\n[server] Shutting down gracefully...")
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()

	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Printf("[server] Error during shutdown: %v", err)
	}
	fmt.Println("[server] ai-web stopped.")
}
