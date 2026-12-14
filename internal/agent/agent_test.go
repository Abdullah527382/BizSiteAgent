package agent

import (
	"context"
	"testing"
	"time"

	"github.com/Abdullah527382/BizSiteAgent/internal/discovery"
	"github.com/Abdullah527382/BizSiteAgent/internal/fingerprint"
	"github.com/Abdullah527382/BizSiteAgent/internal/model"
	"github.com/Abdullah527382/BizSiteAgent/internal/notification"
	"github.com/Abdullah527382/BizSiteAgent/internal/storage"
)

type fixedProvider struct {
	candidates []discovery.Candidate
}

func (p fixedProvider) Discover(context.Context) ([]discovery.Candidate, error) {
	return p.candidates, nil
}

type captureReporter struct {
	calls   int
	reports [][]model.Lead
}

func (r *captureReporter) Report(leads []model.Lead) error {
	r.calls++
	r.reports = append(r.reports, append([]model.Lead(nil), leads...))
	return nil
}

func TestRunnerDoesNotRedeliverLeads(t *testing.T) {
	store, err := storage.Open(t.TempDir() + "/leads.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	reporter := &captureReporter{}
	runner := Runner{
		Discovery: fixedProvider{candidates: []discovery.Candidate{
			{Name: "Example Cafe", URL: "https://example-cafe.example", Location: "Blacktown", Category: "cafe",
				HTML: `<div class="wp-content"></div>`, Available: true},
			{Name: "Example Cafe Duplicate", URL: "https://www.example-cafe.example/menu", Location: "Blacktown", Category: "cafe",
				HTML: `<div class="wp-content"></div>`, Available: true},
		}},
		Fingerprint: fingerprint.HTMLDetector{},
		Store:       store,
		Reporters:   []notification.Reporter{reporter},
		Limit:       5,
		Clock:       func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) },
	}
	for i := 0; i < 2; i++ {
		if err := runner.Run(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if reporter.calls != 2 {
		t.Fatalf("reporter called %d times, want one call per run", reporter.calls)
	}
	if len(reporter.reports[0]) != 1 || reporter.reports[0][0].URL != "https://example-cafe.example" || len(reporter.reports[1]) != 0 {
		t.Fatalf("expected one new lead then an empty report, got %+v", reporter.reports)
	}
}

type countInspector struct{ calls int }

func (c *countInspector) Inspect(_ context.Context, cand discovery.Candidate) (discovery.Candidate, []model.Technology, error) {
	c.calls++
	return cand, []model.Technology{{Name: "WordPress", Confidence: "high", Evidence: "live"}}, nil
}

func TestRunnerLiveModeReportsInspectedWithoutPersisting(t *testing.T) {
	store, err := storage.Open(t.TempDir() + "/leads.db")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	reporter := &captureReporter{}
	insp := &countInspector{}
	runner := Runner{
		Discovery: fixedProvider{candidates: []discovery.Candidate{
			{Name: "A", URL: "https://a.example"}, {Name: "A2", URL: "https://www.a.example/x"},
			{Name: "Local", URL: "http://localhost"},
		}},
		Store: store, Reporters: []notification.Reporter{reporter}, Limit: 5, Inspector: insp,
	}
	if err := runner.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if insp.calls != 1 || len(reporter.reports[0]) != 1 {
		t.Fatalf("calls=%d reports=%+v", insp.calls, reporter.reports)
	}
	if leads, _ := store.SearchLeads(context.Background(), "", "", time.Time{}, 10); len(leads) != 0 {
		t.Fatalf("live leads persisted: %+v", leads)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := runner.Run(ctx); err == nil {
		t.Fatal("expected cancellation error")
	}
}
