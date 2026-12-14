package main

import (
	"path/filepath"
	"testing"

	"github.com/Abdullah527382/BizSiteAgent/internal/config"
	"github.com/Abdullah527382/BizSiteAgent/internal/discovery"
	"github.com/Abdullah527382/BizSiteAgent/internal/storage"
)

func TestDiscoveryComponents(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	provider, inspector, err := discoveryComponents(config.Config{DiscoveryProvider: "fixture"}, store)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := provider.(*discovery.FixtureProvider); !ok || inspector != nil {
		t.Fatal("fixture mode must use offline discovery")
	}
	_, _, err = discoveryComponents(config.Config{DiscoveryProvider: "brave", MaxSearchRequestsPerDay: 20}, store)
	if err == nil {
		t.Fatal("live mode must require credentials")
	}
	provider, inspector, err = discoveryComponents(config.Config{
		DiscoveryProvider: "brave", BraveAPIKey: "test-key", MaxSearchRequestsPerDay: 20,
	}, store)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := provider.(*discovery.BraveProvider); !ok || inspector == nil {
		t.Fatal("live mode must use Brave and a live inspector")
	}
}
