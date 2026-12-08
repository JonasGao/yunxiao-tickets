package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	password := os.Getenv("APP_PASSWORD")
	if password == "" {
		return fmt.Errorf("APP_PASSWORD is required")
	}
	secureCookies, err := strconv.ParseBool(envOr("APP_SECURE_COOKIES", "false"))
	if err != nil {
		return fmt.Errorf("APP_SECURE_COOKIES must be true or false")
	}
	store, err := openSettings(envOr("APP_DATA_DIR", "./data"))
	if err != nil {
		return fmt.Errorf("open settings: %w", err)
	}
	app := newApplication(password, secureCookies, store, newYunxiaoClient(yunxiaoEndpoint))
	server := &http.Server{
		Addr:              envOr("APP_ADDR", "127.0.0.1:8080"),
		Handler:           app.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      35 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    32 << 10,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	result := make(chan error, 1)
	go func() {
		log.Printf("listening on %s", server.Addr)
		result <- server.ListenAndServe()
	}()
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}

func envOr(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
