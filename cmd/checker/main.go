package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Abdullah527382/BizSiteAgent/internal/checker"
	"github.com/Abdullah527382/BizSiteAgent/internal/fingerprint"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "bizdeploy-checker:", err)
		os.Exit(1)
	}
}

func run() error {
	token := strings.TrimSpace(os.Getenv("BIZDEPLOY_CHECKER_TOKEN"))
	if token == "" {
		return errors.New("BIZDEPLOY_CHECKER_TOKEN is required")
	}
	address := strings.TrimSpace(os.Getenv("BIZDEPLOY_CHECKER_ADDR"))
	if address == "" {
		address = "127.0.0.1:8081"
	}
	concurrency, err := envInt("BIZDEPLOY_MAX_CONCURRENT_REQUESTS", 5, 1, 20)
	if err != nil {
		return err
	}
	quota, err := envInt("BIZDEPLOY_CHECKER_MAX_REQUESTS_PER_MINUTE", 60, 1, 10000)
	if err != nil {
		return err
	}
	handler, err := checker.NewHandler(checker.Config{
		Token: token, Inspector: fingerprint.NewLiveInspector(concurrency),
		MaxConcurrent: concurrency, MaxRequestsPerMinute: quota,
	})
	if err != nil {
		return err
	}
	server := &http.Server{
		Addr: address, Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second,
		MaxHeaderBytes: 1 << 20,
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", address, err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	serveErr := make(chan error, 1)
	go func() {
		serveErr <- server.Serve(listener)
	}()
	select {
	case err := <-serveErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(shutdownCtx)
	}
}

func envInt(key string, fallback, minimum, maximum int) (int, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < minimum || parsed > maximum {
		return 0, fmt.Errorf("%s must be an integer from %d to %d", key, minimum, maximum)
	}
	return parsed, nil
}
