package agent

import (
	"context"
	"fmt"
	"time"

	"github.com/Abdullah527382/BizSiteAgent/internal/discovery"
	"github.com/Abdullah527382/BizSiteAgent/internal/enrichment"
	"github.com/Abdullah527382/BizSiteAgent/internal/fingerprint"
	"github.com/Abdullah527382/BizSiteAgent/internal/model"
	"github.com/Abdullah527382/BizSiteAgent/internal/notification"
	"github.com/Abdullah527382/BizSiteAgent/internal/scoring"
	"github.com/Abdullah527382/BizSiteAgent/internal/storage"
	"github.com/Abdullah527382/BizSiteAgent/internal/tools"
)

type Runner struct {
	Discovery   discovery.Provider
	Fingerprint fingerprint.Detector
	Store       *storage.Store
	Reporters   []notification.Reporter
	Limit       int
	Clock       func() time.Time
	// Inspector enables ephemeral live mode: candidates are inspected, reported
	// and never written to the store, including delivery tracking.
	Inspector tools.LiveInspector
}

func (r Runner) Run(ctx context.Context) error {
	candidates, err := r.Discovery.Discover(ctx)
	if err != nil {
		return fmt.Errorf("discover candidates: %w", err)
	}
	now := time.Now
	if r.Clock != nil {
		now = r.Clock
	}
	if r.Inspector != nil {
		return r.runLive(ctx, candidates, now)
	}
	leads := make([]model.Lead, 0, len(candidates))
	for _, candidate := range candidates {
		if err := discovery.ValidatePublicURL(candidate.URL); err != nil {
			return fmt.Errorf("reject candidate %q: %w", candidate.Name, err)
		}
		if candidate.ContactPage != "" {
			if err := discovery.ValidatePublicURL(candidate.ContactPage); err != nil {
				return fmt.Errorf("reject contact page for %q: %w", candidate.Name, err)
			}
		}
		technologies := r.Fingerprint.Detect(candidate)
		score, reasons := scoring.Score(candidate, technologies)
		lead := enrichment.FromCandidate(candidate, technologies, now())
		lead.Score = score
		lead.ScoreExplanation = reasons
		leads = append(leads, lead)
	}
	if err := r.Store.AddNew(ctx, leads); err != nil {
		return err
	}
	undelivered, err := r.Store.Undelivered(ctx)
	if err != nil {
		return err
	}
	ranked := scoring.Rank(undelivered, r.Limit)
	for _, reporter := range r.Reporters {
		if err := reporter.Report(ranked); err != nil {
			return fmt.Errorf("report leads: %w", err)
		}
	}
	return r.Store.MarkDelivered(ctx, ranked)
}

func (r Runner) runLive(ctx context.Context, candidates []discovery.Candidate, now func() time.Time) error {
	inspected, err := tools.InspectLive(ctx, r.Inspector, candidates, tools.LiveOptions{Limit: r.Limit})
	if err != nil {
		return fmt.Errorf("inspect candidates: %w", err)
	}
	leads := make([]model.Lead, 0, len(inspected))
	for _, item := range inspected {
		score, reasons := scoring.Score(item.Candidate, item.Technologies)
		lead := enrichment.FromCandidate(item.Candidate, item.Technologies, now())
		lead.Score, lead.ScoreExplanation = score, reasons
		leads = append(leads, lead)
	}
	ranked := scoring.Rank(leads, len(leads))
	for _, reporter := range r.Reporters {
		if err := reporter.Report(ranked); err != nil {
			return fmt.Errorf("report leads: %w", err)
		}
	}
	return nil
}
