package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"net/url"
	"strings"
)

type Candidate struct {
	Name        string
	URL         string
	Location    string
	Category    string
	ContactPage string
	Phone       string
	HTML        string
	Available   bool
}

type Provider interface {
	Discover(context.Context) ([]Candidate, error)
}

type FixtureProvider struct {
	candidates []Candidate
	locations  []string
	queries    []string
}

func NewFixtureProvider() (*FixtureProvider, error) {
	return NewFixtureProviderFor(nil, nil)
}

func NewFixtureProviderFor(locations, queries []string) (*FixtureProvider, error) {
	var candidates []Candidate
	if err := json.Unmarshal([]byte(fixtureJSON), &candidates); err != nil {
		return nil, fmt.Errorf("decode discovery fixtures: %w", err)
	}
	for _, candidate := range candidates {
		if err := ValidatePublicURL(candidate.URL); err != nil {
			return nil, fmt.Errorf("fixture %q has an invalid URL: %w", candidate.Name, err)
		}
		if candidate.ContactPage != "" {
			if err := ValidatePublicURL(candidate.ContactPage); err != nil {
				return nil, fmt.Errorf("fixture %q has an invalid contact page: %w", candidate.Name, err)
			}
		}
	}
	return &FixtureProvider{candidates: candidates, locations: locations, queries: queries}, nil
}

func (p *FixtureProvider) Discover(ctx context.Context) ([]Candidate, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var out []Candidate
	for _, candidate := range p.candidates {
		if !matches(candidate, p.locations, p.queries) {
			continue
		}
		out = append(out, candidate)
	}
	return out, nil
}

func (p *FixtureProvider) Search(ctx context.Context, query, location string) ([]Candidate, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var out []Candidate
	for _, candidate := range p.candidates {
		if location != "" && !strings.Contains(strings.ToLower(candidate.Location), strings.ToLower(strings.TrimSpace(location))) {
			continue
		}
		if query != "" {
			searchable := strings.ToLower(candidate.Name + " " + candidate.URL + " " + candidate.Category + " " + candidate.HTML)
			matched := false
			for _, word := range strings.Fields(strings.ToLower(query)) {
				word = strings.Trim(word, " ,.;:!?\"'")
				if len(word) > 2 && !searchStopWords[word] && strings.Contains(searchable, word) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		out = append(out, candidate)
	}
	return out, nil
}

var searchStopWords = map[string]bool{
	"find": true, "five": true, "show": true, "all": true, "business": true, "businesses": true,
	"discover": true, "discovered": true, "search": true, "please": true, "the": true, "for": true,
	"in": true, "on": true, "with": true, "website": true, "websites": true, "this": true,
	"week": true, "leads": true, "lead": true, "western": true, "sydney": true,
}

func matches(candidate Candidate, locations, queries []string) bool {
	if len(locations) > 0 {
		locationMatch := false
		for _, location := range locations {
			if strings.EqualFold(strings.TrimSpace(candidate.Location), strings.TrimSpace(location)) {
				locationMatch = true
				break
			}
		}
		if !locationMatch {
			return false
		}
	}
	if len(queries) == 0 {
		return true
	}
	searchable := strings.ToLower(candidate.Name + " " + candidate.Category)
	for _, query := range queries {
		for _, word := range strings.Fields(strings.ToLower(query)) {
			word = strings.Trim(word, " ,.;:")
			if len(word) > 3 && word != "website" && word != "business" && word != "organisation" {
				if strings.HasSuffix(word, "s") {
					word = strings.TrimSuffix(word, "s")
				}
				if strings.Contains(searchable, word) {
					return true
				}
			}
		}
	}
	return false
}

func ValidatePublicURL(raw string) error {
	u, err := url.ParseRequestURI(raw)
	if err != nil || u.Hostname() == "" || u.User != nil {
		return fmt.Errorf("must be an absolute HTTP(S) URL without user information")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return fmt.Errorf("unsupported URL scheme %q", u.Scheme)
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		host == "metadata.google.internal" || strings.HasSuffix(host, ".local") {
		return fmt.Errorf("local and metadata hosts are not allowed")
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if !isPublicIP(addr) {
			return fmt.Errorf("non-public IP addresses are not allowed")
		}
	} else if strings.Contains(host, ":") {
		return fmt.Errorf("invalid IP address")
	}
	return nil
}

func isPublicIP(addr netip.Addr) bool {
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || addr.IsLoopback() ||
		addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsUnspecified() ||
		addr.IsMulticast() {
		return false
	}
	for _, prefix := range nonPublicPrefixes {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}

var nonPublicPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
}
