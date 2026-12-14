package config

import "testing"

func TestLoadEnvironmentOverrides(t *testing.T) {
	t.Setenv("BIZDEPLOY_DB_PATH", "/tmp/leads.db")
	t.Setenv("BIZDEPLOY_LIMIT", "3")
	t.Setenv("BIZDEPLOY_LOCATIONS", "Blacktown, Parramatta")
	t.Setenv("BIZDEPLOY_QUERIES", "cafe, tradie")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DatabasePath != "/tmp/leads.db" || cfg.Limit != 3 {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	if len(cfg.Locations) != 2 || cfg.Locations[0] != "Blacktown" {
		t.Fatalf("unexpected locations: %#v", cfg.Locations)
	}
	if len(cfg.Queries) != 2 || cfg.Queries[1] != "tradie" {
		t.Fatalf("unexpected queries: %#v", cfg.Queries)
	}
}

func TestLoadRejectsInvalidLimit(t *testing.T) {
	t.Setenv("BIZDEPLOY_LIMIT", "0")
	if _, err := Load(); err == nil {
		t.Fatal("expected invalid limit error")
	}
}
