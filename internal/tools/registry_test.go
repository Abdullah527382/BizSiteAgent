package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Abdullah527382/BizSiteAgent/internal/discovery"
	"github.com/Abdullah527382/BizSiteAgent/internal/fingerprint"
	"github.com/Abdullah527382/BizSiteAgent/internal/storage"
)

func TestRegistryExposesAndExecutesAllTools(t *testing.T) {
	store, err := storage.Open(t.TempDir() + "/leads.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	provider, err := discovery.NewFixtureProvider()
	if err != nil {
		t.Fatal(err)
	}
	registry := NewRegistry(provider, fingerprint.HTMLDetector{}, store)
	if got := len(registry.Specs()); got != 8 {
		t.Fatalf("registered %d tools, want 8", got)
	}

	result, err := registry.Call(context.Background(), "discover_businesses",
		json.RawMessage(`{"query":"wix","location":"Blacktown","limit":5}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := result.(map[string]any)["count"]; got != 1 {
		t.Fatalf("discovery returned count %v, want 1", got)
	}
	const wixURL = "https://blacktowncornercafe.wixsite.com/home"
	for _, name := range []string{"fingerprint_website", "enrich_business", "analyse_migration"} {
		if _, err := registry.Call(context.Background(), name, json.RawMessage(`{"website_url":"`+wixURL+`"}`)); err != nil {
			t.Errorf("%s failed: %v", name, err)
		}
	}
	for _, call := range []struct {
		name string
		args string
	}{
		{"score_leads", `{"limit":5}`},
		{"search_lead_database", `{"query":"Wix","limit":5}`},
		{"get_recent_leads", `{"days":7,"limit":5}`},
		{"generate_report", `{"location":"Blacktown","limit":5}`},
	} {
		if _, err := registry.Call(context.Background(), call.name, json.RawMessage(call.args)); err != nil {
			t.Errorf("%s failed: %v", call.name, err)
		}
	}
}

func TestRegistryRejectsInvalidToolArguments(t *testing.T) {
	store, err := storage.Open(t.TempDir() + "/leads.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	provider, err := discovery.NewFixtureProvider()
	if err != nil {
		t.Fatal(err)
	}
	registry := NewRegistry(provider, fingerprint.HTMLDetector{}, store)
	for _, test := range []struct {
		name string
		args string
	}{
		{"unknown fields", `{"query":"Wix","unexpected":true}`},
		{"local URL", `{"website_url":"http://127.0.0.1/"}`},
		{"invalid limit", `{"limit":101}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			tool := "discover_businesses"
			if strings.Contains(test.name, "URL") {
				tool = "fingerprint_website"
			}
			if _, err := registry.Call(context.Background(), tool, json.RawMessage(test.args)); err == nil {
				t.Fatal("expected invalid arguments to fail")
			}
		})
	}
}
