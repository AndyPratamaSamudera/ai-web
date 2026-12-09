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

	if err := database.MigrateToAccounts(context.Background()); err != nil {
		log.Fatalf("[fatal] Moving existing data to the owner account failed: %v", err)
	}
	if err := database.CreateIndexes(context.Background()); err != nil {
		log.Fatalf("[fatal] Creating indexes failed: %v", err)
	}

	_ = database.PruneSessions(context.Background())
	signup := "closed"
	switch {
	case cfg.AllowRegistration && srvEmailReady(cfg):
		signup = "open"
	case cfg.AllowRegistration:
		signup = "closed until EMAIL_* is set in .env"
	}
	fmt.Printf("[auth] Sign-up %s\n", signup)

	srv := server.New(cfg, database, staticFS)
	switch ok, err := srv.ClaimOwner(context.Background()); {
	case cfg.AuthEmail == "":
		fmt.Println("[auth] No owner: set AUTH_EMAIL in .env to the email of your account")
	case err != nil:
		log.Printf("[auth] Owner %s: %v", cfg.AuthEmail, err)
	case ok:
		fmt.Printf("[auth] Owner %s ready\n", cfg.AuthEmail)
	default:
		fmt.Printf("[auth] Owner %s has not signed up yet: create the account on the sign-in page\n", cfg.AuthEmail)
	}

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

func srvEmailReady(cfg *config.Config) bool {
	return cfg.EmailAPIURL != "" && cfg.EmailSender != "" && cfg.EmailSenderPassword != ""
}
