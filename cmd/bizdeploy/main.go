package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/Abdullah527382/BizSiteAgent/internal/agent"
	"github.com/Abdullah527382/BizSiteAgent/internal/config"
	"github.com/Abdullah527382/BizSiteAgent/internal/discovery"
	"github.com/Abdullah527382/BizSiteAgent/internal/fingerprint"
	"github.com/Abdullah527382/BizSiteAgent/internal/notification"
	"github.com/Abdullah527382/BizSiteAgent/internal/storage"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "bizdeploy:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	databasePath := flag.String("db", cfg.DatabasePath, "SQLite database path")
	csvPath := flag.String("csv", cfg.CSVPath, "CSV report path")
	limit := flag.Int("limit", cfg.Limit, "maximum number of leads to report")
	flag.Parse()
	if *limit < 1 || *limit > 100 {
		return fmt.Errorf("limit must be from 1 to 100")
	}
	provider, err := discovery.NewFixtureProviderFor(cfg.Locations, cfg.Queries)
	if err != nil {
		return err
	}
	store, err := storage.Open(*databasePath)
	if err != nil {
		return err
	}
	defer store.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	runner := agent.Runner{
		Discovery: provider, Fingerprint: fingerprint.HTMLDetector{}, Store: store,
		Reporters: []notification.Reporter{notification.Console{}, notification.CSV{Path: *csvPath}},
		Limit:     *limit,
	}
	return runner.Run(ctx)
}
