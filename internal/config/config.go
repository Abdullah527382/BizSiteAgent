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
}

func Load() (Config, error) {
	cfg := Config{
		DatabasePath: envOr("BIZDEPLOY_DB_PATH", "bizdeploy.db"),
		CSVPath:      envOr("BIZDEPLOY_CSV_PATH", "reports/leads.csv"),
		Limit:        5,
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
