package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/Abdullah527382/BizSiteAgent/internal/agent"
	"github.com/Abdullah527382/BizSiteAgent/internal/config"
	"github.com/Abdullah527382/BizSiteAgent/internal/discovery"
	"github.com/Abdullah527382/BizSiteAgent/internal/fingerprint"
	"github.com/Abdullah527382/BizSiteAgent/internal/llm"
	"github.com/Abdullah527382/BizSiteAgent/internal/mcpserver"
	"github.com/Abdullah527382/BizSiteAgent/internal/notification"
	"github.com/Abdullah527382/BizSiteAgent/internal/storage"
	"github.com/Abdullah527382/BizSiteAgent/internal/tools"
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
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "agent":
			if len(os.Args) < 3 {
				return fmt.Errorf(`usage: bizdeploy agent "your request"`)
			}
			return runAgent(cfg, strings.Join(os.Args[2:], " "))
		case "chat":
			if len(os.Args) != 2 {
				return fmt.Errorf("usage: bizdeploy chat")
			}
			return runChat(cfg)
		case "mcp":
			if len(os.Args) != 2 {
				return fmt.Errorf("usage: bizdeploy mcp")
			}
			return runMCP(cfg)
		}
	}
	databasePath := flag.String("db", cfg.DatabasePath, "SQLite database path")
	csvPath := flag.String("csv", cfg.CSVPath, "CSV report path")
	limit := flag.Int("limit", cfg.Limit, "maximum number of leads to report")
	flag.Parse()
	if *limit < 1 || *limit > 100 {
		return fmt.Errorf("limit must be from 1 to 100")
	}
	store, err := storage.Open(*databasePath)
	if err != nil {
		return err
	}
	defer store.Close()
	provider, inspector, err := discoveryComponents(cfg, store)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	reporters := []notification.Reporter{notification.Console{}}
	if inspector == nil {
		reporters = append(reporters, notification.CSV{Path: *csvPath})
	}
	runner := agent.Runner{
		Discovery: provider, Fingerprint: fingerprint.HTMLDetector{}, Store: store,
		Reporters: reporters, Inspector: inspector, Limit: *limit,
	}
	return runner.Run(ctx)
}

func runAgent(cfg config.Config, prompt string) error {
	store, executor, err := newExecutor(cfg)
	if err != nil {
		return err
	}
	defer store.Close()
	ctx, stop := commandContext()
	defer stop()
	sessionID, err := sessionID()
	if err != nil {
		return err
	}
	answer, err := executor.Run(ctx, sessionID, prompt)
	if err != nil {
		return err
	}
	fmt.Println(answer)
	return nil
}

func runChat(cfg config.Config) error {
	store, executor, err := newExecutor(cfg)
	if err != nil {
		return err
	}
	defer store.Close()
	ctx, stop := commandContext()
	defer stop()
	id := strings.TrimSpace(os.Getenv("BIZDEPLOY_SESSION_ID"))
	if id == "" {
		id, err = sessionID()
		if err != nil {
			return err
		}
	}
	fmt.Println("BizDeploy chat (type exit to finish).")
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 4096), 4096)
	for {
		fmt.Print("> ")
		if !scanner.Scan() {
			break
		}
		prompt := strings.TrimSpace(scanner.Text())
		if prompt == "" {
			continue
		}
		if prompt == "exit" || prompt == "quit" {
			break
		}
		answer, err := executor.Run(ctx, id, prompt)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			continue
		}
		fmt.Println(answer)
	}
	return scanner.Err()
}

func runMCP(cfg config.Config) error {
	store, err := storage.Open(cfg.DatabasePath)
	if err != nil {
		return err
	}
	defer store.Close()
	provider, inspector, err := discoveryComponents(cfg, store)
	if err != nil {
		return err
	}
	registry := tools.NewRegistry(provider, fingerprint.HTMLDetector{}, store)
	if inspector != nil {
		if !cfg.BraveAllowDownstream {
			return fmt.Errorf("live MCP requires BIZDEPLOY_BRAVE_ALLOW_DOWNSTREAM=true after reviewing your Brave licence and client usage")
		}
		registry = registry.WithLiveInspector(inspector)
	}
	ctx, stop := commandContext()
	defer stop()
	return mcpserver.Serve(ctx, registry)
}

func newExecutor(cfg config.Config) (*storage.Store, agent.Executor, error) {
	store, err := storage.Open(cfg.DatabasePath)
	if err != nil {
		return nil, agent.Executor{}, err
	}
	provider, inspector, err := discoveryComponents(cfg, store)
	if err != nil {
		store.Close()
		return nil, agent.Executor{}, err
	}
	var modelProvider llm.ChatProvider = llm.DemoProvider{}
	if cfg.OpenAIKey != "" {
		if inspector != nil && !cfg.BraveAllowDownstream {
			store.Close()
			return nil, agent.Executor{}, fmt.Errorf("live OpenAI use requires BIZDEPLOY_BRAVE_ALLOW_DOWNSTREAM=true after reviewing your Brave licence and OpenAI usage")
		}
		modelProvider, err = llm.NewOpenAIProvider(cfg.OpenAIKey, cfg.OpenAIModel)
		if err != nil {
			store.Close()
			return nil, agent.Executor{}, err
		}
	}
	registry := tools.NewRegistry(provider, fingerprint.HTMLDetector{}, store)
	if inspector != nil {
		registry = registry.WithLiveInspector(inspector)
	}
	executor := agent.Executor{
		Provider: modelProvider, Tools: registry, Store: store,
		MaxToolCalls: cfg.MaxToolCalls, MaxRequests: cfg.MaxRequests,
		MaxTokens: cfg.MaxTokens, Timeout: time.Duration(cfg.TimeoutSec) * time.Second,
	}
	return store, executor, nil
}

func discoveryComponents(cfg config.Config, store *storage.Store) (discovery.Provider, tools.LiveInspector, error) {
	if cfg.DiscoveryProvider == "" || cfg.DiscoveryProvider == "fixture" {
		provider, err := discovery.NewFixtureProviderFor(cfg.Locations, cfg.Queries)
		return provider, nil, err
	}
	if cfg.DiscoveryProvider != "brave" {
		return nil, nil, fmt.Errorf("unknown discovery provider %q", cfg.DiscoveryProvider)
	}
	budget, err := store.NewSearchBudget(cfg.MaxSearchRequestsPerDay)
	if err != nil {
		return nil, nil, err
	}
	provider, err := discovery.NewBraveProvider(discovery.BraveConfig{
		APIKey: cfg.BraveAPIKey, Country: cfg.SearchCountry, Queries: cfg.Queries,
		Locations: cfg.Locations, MaxCandidates: cfg.MaxCandidatesPerRun,
		MaxRequests: cfg.MaxSearchRequestsPerRun, Budget: budget,
	})
	if err != nil {
		return nil, nil, err
	}
	return provider, fingerprint.NewLiveInspector(cfg.MaxConcurrentRequests), nil
}

func commandContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

func sessionID() (string, error) {
	value := make([]byte, 16)
	if _, err := rand.Read(value); err != nil {
		return "", fmt.Errorf("create session ID: %w", err)
	}
	return hex.EncodeToString(value), nil
}
