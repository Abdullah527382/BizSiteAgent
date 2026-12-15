package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Abdullah527382/BizSiteAgent/internal/discovery"
	"github.com/Abdullah527382/BizSiteAgent/internal/fingerprint"
	"github.com/Abdullah527382/BizSiteAgent/internal/model"
	"github.com/Abdullah527382/BizSiteAgent/internal/storage"
)

type fakeInspector struct {
	calls  []string
	failOn string
	cancel context.CancelFunc
}

func (f *fakeInspector) Inspect(_ context.Context, c discovery.Candidate) (discovery.Candidate, []model.Technology, error) {
	f.calls = append(f.calls, c.URL)
	if f.cancel != nil {
		f.cancel()
	}
	if c.URL == f.failOn {
		return c, nil, errors.New("boom")
	}
	c.Name = "Live " + c.URL
	return c, []model.Technology{{Name: "Wix", Confidence: "high", Evidence: "live"}}, nil
}

type techInspector map[string]string

func (m techInspector) Inspect(_ context.Context, c discovery.Candidate) (discovery.Candidate, []model.Technology, error) {
	if name := m[c.URL]; name != "" {
		return c, []model.Technology{{Name: name, Confidence: "high", Evidence: "marker"}}, nil
	}
	return c, nil, nil
}

type liveProvider struct{ candidates []discovery.Candidate }

func (p liveProvider) Discover(context.Context) ([]discovery.Candidate, error) {
	return p.candidates, nil
}

func newLiveRegistry(t *testing.T, insp LiveInspector, urls ...string) (*Registry, *storage.Store) {
	t.Helper()
	store, err := storage.Open(t.TempDir() + "/leads.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	var cands []discovery.Candidate
	for _, u := range urls {
		cands = append(cands, discovery.Candidate{Name: "n", URL: u})
	}
	return NewRegistry(liveProvider{cands}, fingerprint.HTMLDetector{}, store).WithLiveInspector(insp), store
}

func TestLiveDiscoveryIsEphemeralDedupedAndSkipsFailures(t *testing.T) {
	insp := &fakeInspector{failOn: "https://bad.example"}
	registry, store := newLiveRegistry(t, insp, "https://a.example", "https://www.a.example/x",
		"https://bad.example", "http://localhost/x", "https://b.example")
	result, err := registry.Call(context.Background(), "discover_businesses", json.RawMessage(`{"limit":5}`))
	if err != nil {
		t.Fatal(err)
	}
	out := result.(map[string]any)
	if out["count"] != 2 || out["persisted"] != false {
		t.Fatalf("unexpected result %+v", out)
	}
	if len(insp.calls) != 3 {
		t.Fatalf("inspected %v, want duplicates and invalid URLs skipped", insp.calls)
	}
	leads, err := store.SearchLeads(context.Background(), "", "", time.Time{}, 10)
	if err != nil || len(leads) != 0 {
		t.Fatalf("live data persisted: %v %v", leads, err)
	}
}

func TestLiveFingerprintUsesInspectorWithoutStoredLead(t *testing.T) {
	registry, _ := newLiveRegistry(t, &fakeInspector{})
	result, err := registry.Call(context.Background(), "fingerprint_website", json.RawMessage(`{"website_url":"https://c.example"}`))
	if err != nil {
		t.Fatal(err)
	}
	if techs := result.(map[string]any)["technologies"].([]model.Technology); len(techs) != 1 {
		t.Fatalf("unexpected technologies %+v", techs)
	}
	registry, _ = newLiveRegistry(t, &fakeInspector{failOn: "https://c.example"})
	if _, err := registry.Call(context.Background(), "fingerprint_website", json.RawMessage(`{"website_url":"https://c.example"}`)); err == nil ||
		strings.Contains(err.Error(), "c.example") {
		t.Fatalf("want generic inspection error, got %v", err)
	}
	if !registry.EphemeralTool("discover_businesses") || registry.EphemeralTool("score_leads") {
		t.Fatal("ephemeral tool classification is wrong")
	}
}

func TestLiveDiscoveryReturnsCancellationAndHonorsLimit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	registry, _ := newLiveRegistry(t, &fakeInspector{cancel: cancel}, "https://a.example", "https://b.example")
	if _, err := registry.Call(ctx, "discover_businesses", json.RawMessage(`{"limit":5}`)); !errors.Is(err, context.Canceled) {
		t.Fatalf("want cancellation, got %v", err)
	}
	insp := &fakeInspector{}
	registry, _ = newLiveRegistry(t, insp, "https://a.example", "https://b.example", "https://c.example")
	if _, err := registry.Call(context.Background(), "discover_businesses", json.RawMessage(`{"limit":1}`)); err != nil || len(insp.calls) != 1 {
		t.Fatalf("limit not honored: %v %v", err, insp.calls)
	}
}

func TestLiveDiscoveryFiltersByVerifiedTechnology(t *testing.T) {
	insp := techInspector{"https://a.example": "Wix", "https://b.example": "Duda", "https://c.example": "WordPress"}
	registry, _ := newLiveRegistry(t, insp, "https://a.example", "https://b.example", "https://c.example", "https://d.example")
	for _, tc := range []struct {
		args string
		want int
	}{
		{`{"query":"find Wix sites","limit":10}`, 1},
		{`{"query":"Wix or Duda sites","limit":10}`, 2},
		{`{"query":"Wix and Duda sites","limit":10}`, 0},
		{`{"technologies":["wix","Duda"],"match":"any","limit":10}`, 2},
		{`{"query":"websites","limit":10}`, 4},
	} {
		result, err := registry.Call(context.Background(), "discover_businesses", json.RawMessage(tc.args))
		if err != nil {
			t.Fatal(err)
		}
		if got := result.(map[string]any)["count"]; got != tc.want {
			t.Errorf("%s: count %v, want %d", tc.args, got, tc.want)
		}
	}
}

func TestLiveExcludeKnownComparesDatabaseAndSpecsDescribeLive(t *testing.T) {
	registry, store := newLiveRegistry(t, &fakeInspector{}, "https://known.example", "https://fresh.example")
	if err := store.AddNew(context.Background(), []model.Lead{{Name: "k", URL: "https://known.example"}}); err != nil {
		t.Fatal(err)
	}
	result, err := registry.Call(context.Background(), "discover_businesses", json.RawMessage(`{"exclude_known":true}`))
	if err != nil {
		t.Fatal(err)
	}
	out := result.(map[string]any)
	if out["count"] != 1 || out["known_excluded"] != 1 || out["compared_with_database"] != true {
		t.Fatalf("unexpected result %+v", out)
	}
	if _, err := NewRegistry(liveProvider{}, fingerprint.HTMLDetector{}, store).Call(context.Background(),
		"discover_businesses", json.RawMessage(`{"exclude_known":true}`)); err == nil {
		t.Fatal("exclude_known must require live mode")
	}
	base := NewRegistry(liveProvider{}, fingerprint.HTMLDetector{}, store)
	if strings.Contains(base.Specs()[0].Description, "Live mode") || !strings.Contains(registry.Specs()[0].Description, "Live mode") {
		t.Fatal("live specs must be updated without mutating the base registry")
	}
}

func (p liveProvider) Search(context.Context, string, string) ([]discovery.Candidate, error) {
	return p.candidates, nil
}

type redirectInspector map[string]string

func (m redirectInspector) Inspect(_ context.Context, c discovery.Candidate) (discovery.Candidate, []model.Technology, error) {
	if to := m[c.URL]; to != "" {
		c.URL = to
	}
	return c, nil, nil
}

func TestLiveExcludeKnownRechecksRedirectedDomain(t *testing.T) {
	registry, store := newLiveRegistry(t, redirectInspector{"https://alias.example": "https://known.example"},
		"https://alias.example", "https://fresh.example")
	if err := store.AddNew(context.Background(), []model.Lead{{Name: "k", URL: "https://known.example"}}); err != nil {
		t.Fatal(err)
	}
	result, err := registry.Call(context.Background(), "discover_businesses", json.RawMessage(`{"exclude_known":true}`))
	if err != nil {
		t.Fatal(err)
	}
	out := result.(map[string]any)
	if out["count"] != 1 || out["known_excluded"] != 1 {
		t.Fatalf("redirect to a stored lead was reported as new: %+v", out)
	}
}

func TestLiveRejectsUnknownExplicitTechnology(t *testing.T) {
	registry, _ := newLiveRegistry(t, &fakeInspector{}, "https://a.example")
	_, err := registry.Call(context.Background(), "discover_businesses", json.RawMessage(`{"technologies":["Wix","Squarespace"]}`))
	if err == nil || !strings.Contains(err.Error(), "Squarespace") {
		t.Fatalf("want unsupported technology error, got %v", err)
	}
}
