package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	DatabasePath string
	CSVPath      string
	Limit        int
	Locations    []string
	Queries      []string
	OpenAIKey    string
	OpenAIModel  string
	MaxToolCalls int
	MaxRequests  int
	MaxTokens    int
	TimeoutSec   int
}

func Load() (Config, error) {
	cfg := Config{
		DatabasePath: envOr("BIZDEPLOY_DB_PATH", "bizdeploy.db"),
		CSVPath:      envOr("BIZDEPLOY_CSV_PATH", "reports/leads.csv"),
		Limit:        5,
		OpenAIKey:    strings.TrimSpace(os.Getenv("BIZDEPLOY_OPENAI_API_KEY")),
		OpenAIModel:  envOr("BIZDEPLOY_OPENAI_MODEL", "gpt-4o-mini"),
		MaxToolCalls: 8,
		MaxRequests:  6,
		MaxTokens:    2048,
		TimeoutSec:   30,
		Locations: []string{
			"Rooty Hill", "Mount Druitt", "Blacktown", "Parramatta",
			"Auburn", "Lakemba", "Greater Western Sydney",
		},
		Queries: []string{
			"tradies website", "restaurant website", "cafe website", "barber website",
			"cleaning business website", "halal business website", "Islamic organisation website",
		},
	}
	if value := strings.TrimSpace(os.Getenv("BIZDEPLOY_LIMIT")); value != "" {
		limit, err := strconv.Atoi(value)
		if err != nil || limit < 1 || limit > 100 {
			return Config{}, fmt.Errorf("BIZDEPLOY_LIMIT must be an integer from 1 to 100")
		}
		cfg.Limit = limit
	}
	if value := strings.TrimSpace(os.Getenv("BIZDEPLOY_LOCATIONS")); value != "" {
		cfg.Locations = splitList(value)
	}
	if value := strings.TrimSpace(os.Getenv("BIZDEPLOY_QUERIES")); value != "" {
		cfg.Queries = splitList(value)
	}
	for _, setting := range []struct {
		key     string
		target  *int
		minimum int
		maximum int
	}{
		{"BIZDEPLOY_MAX_TOOL_CALLS", &cfg.MaxToolCalls, 1, 32},
		{"BIZDEPLOY_MAX_REQUESTS", &cfg.MaxRequests, 1, 16},
		{"BIZDEPLOY_MAX_TOKENS", &cfg.MaxTokens, 1, 8192},
		{"BIZDEPLOY_AGENT_TIMEOUT_SECONDS", &cfg.TimeoutSec, 1, 300},
	} {
		if value := strings.TrimSpace(os.Getenv(setting.key)); value != "" {
			parsed, err := strconv.Atoi(value)
			if err != nil || parsed < setting.minimum || parsed > setting.maximum {
				return Config{}, fmt.Errorf("%s must be an integer from %d to %d",
					setting.key, setting.minimum, setting.maximum)
			}
			*setting.target = parsed
		}
	}
	return cfg, nil
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func splitList(value string) []string {
	var values []string
	for _, item := range strings.Split(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			values = append(values, item)
		}
	}
	return values
}
