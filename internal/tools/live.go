package tools

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/Abdullah527382/BizSiteAgent/internal/discovery"
	"github.com/Abdullah527382/BizSiteAgent/internal/model"
)

// LiveInspector inspects one candidate and returns the observed candidate and
// technology evidence. Its output is ephemeral and must never be persisted.
type LiveInspector interface {
	Inspect(context.Context, discovery.Candidate) (discovery.Candidate, []model.Technology, error)
}

// Inspected is a candidate that a live inspector actually inspected.
type Inspected struct {
	Candidate    discovery.Candidate
	Technologies []model.Technology
}

// LiveOptions tunes InspectLive. Skip runs before inspection (an error aborts);
// Keep runs on inspected results and drops those that do not qualify.
type LiveOptions struct {
	Limit int
	Skip  func(context.Context, discovery.Candidate) (bool, error)
	Keep  func(Inspected) bool
}

// InspectLive validates, de-duplicates and inspects candidates until Limit
// kept inspections succeed. Invalid candidates and inspection failures are
// skipped; context cancellation is returned. The attempt count is bounded.
func InspectLive(ctx context.Context, inspector LiveInspector, candidates []discovery.Candidate, opts LiveOptions) ([]Inspected, error) {
	limit := opts.Limit
	if limit < 1 {
		limit = 20
	}
	maxAttempts := limit * 3
	if maxAttempts > 100 {
		maxAttempts = 100
	}
	seen := map[string]bool{}
	var out []Inspected
	attempts := 0
	for _, candidate := range candidates {
		if len(out) >= limit || attempts >= maxAttempts {
			break
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !validCandidate(candidate) {
			continue
		}
		key := liveKey(candidate.URL)
		if seen[key] {
			continue
		}
		seen[key] = true
		if opts.Skip != nil {
			skip, err := opts.Skip(ctx, candidate)
			if err != nil {
				return nil, err
			}
			if skip {
				continue
			}
		}
		attempts++
		inspected, technologies, err := inspector.Inspect(ctx, candidate)
		if cerr := ctx.Err(); cerr != nil {
			return nil, cerr
		}
		if err != nil || !validCandidate(inspected) {
			continue
		}
		// A redirect or rewrite may land on a host already inspected.
		if final := liveKey(inspected.URL); final != key {
			if seen[final] {
				continue
			}
			seen[final] = true
			if opts.Skip != nil {
				skip, err := opts.Skip(ctx, inspected)
				if err != nil {
					return nil, err
				}
				if skip {
					continue
				}
			}
		}
		item := Inspected{Candidate: inspected, Technologies: technologies}
		if opts.Keep != nil && !opts.Keep(item) {
			continue
		}
		out = append(out, item)
	}
	return out, nil
}

func validCandidate(c discovery.Candidate) bool {
	if discovery.ValidatePublicURL(c.URL) != nil {
		return false
	}
	return c.ContactPage == "" || discovery.ValidatePublicURL(c.ContactPage) == nil
}

func liveKey(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return strings.ToLower(raw)
	}
	return strings.TrimPrefix(strings.TrimSuffix(strings.ToLower(u.Hostname()), "."), "www.")
}

var knownTechnologies = []string{"Wix", "Duda", "WordPress", "Elementor", "Base44"}

// requestedTechnologies returns canonical technology names from explicit
// values, or from the query when none are given. all is true when every
// technology must be verified rather than any of them.
func requestedTechnologies(explicit []string, query, match string) (names []string, all bool, err error) {
	seen := map[string]bool{}
	add := func(raw string) bool {
		for _, known := range knownTechnologies {
			if strings.EqualFold(strings.TrimSpace(raw), known) && !seen[known] {
				seen[known] = true
				names = append(names, known)
				return true
			}
		}
		return false
	}
	for _, name := range explicit {
		if !add(name) {
			return nil, false, fmt.Errorf("unsupported technology %q; supported: %s", name, strings.Join(knownTechnologies, ", "))
		}
	}
	lower := strings.ToLower(query)
	if len(explicit) == 0 {
		for _, word := range strings.FieldsFunc(lower, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
		}) {
			add(word)
		}
		all = strings.Contains(lower, "both") || techJoin.MatchString(lower)
	}
	switch strings.ToLower(match) {
	case "all":
		all = true
	case "any":
		all = false
	}
	return names, all, nil
}

var techJoin = regexp.MustCompile(`\b(wix|duda|wordpress|elementor|base44)\s*(?:\+|&|and)\s*(wix|duda|wordpress|elementor|base44)\b`)

// verifiedTechnologies reports whether inspected evidence supports the
// requested technologies; names alone without evidence do not count.
func verifiedTechnologies(technologies []model.Technology, names []string, all bool) bool {
	has := func(name string) bool {
		for _, t := range technologies {
			if strings.EqualFold(t.Name, name) && strings.TrimSpace(t.Evidence) != "" {
				return true
			}
		}
		return false
	}
	for _, name := range names {
		if has(name) != all {
			return !all
		}
	}
	return all
}
