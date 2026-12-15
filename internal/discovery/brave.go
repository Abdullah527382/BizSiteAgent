package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"time"
)

const (
	braveEndpoint       = "https://api.search.brave.com/res/v1/web/search"
	braveMaxRequests    = 20
	braveMaxResponse    = 1 << 20
	braveRequestTimeout = 10 * time.Second
)

var errBraveRequestLimit = errors.New("brave: per-provider request limit exhausted")

// BraveBudget must atomically consume one request from a persistent daily budget.
// Implementations shared between providers must also be safe for concurrent use.
type BraveBudget interface {
	Consume(context.Context) error
}

// BraveConfig configures live Brave web search. Zero limits default to 20.
// MaxRequests and MaxCandidates limit the lifetime of a provider, across calls.
// HTTPClient is optional; redirects are disabled on a copy of the supplied client.
// A custom RoundTripper must not perform retries or redirects internally.
type BraveConfig struct {
	APIKey        string
	Country       string
	Queries       []string
	Locations     []string
	MaxCandidates int
	MaxRequests   int
	Budget        BraveBudget
	HTTPClient    *http.Client
}

type BraveProvider struct {
	key           string
	country       string
	queries       []string
	locations     []string
	maxCandidates int
	maxRequests   int
	budget        BraveBudget
	client        http.Client
	runLock       chan struct{}
	operationLock chan struct{}
	requests      int
	seen          map[string]bool
}

// NewBraveProvider constructs a live provider; it never falls back to fixtures.
func NewBraveProvider(config BraveConfig) (*BraveProvider, error) {
	if strings.TrimSpace(config.APIKey) == "" || strings.ContainsAny(config.APIKey, "\r\n") {
		return nil, errors.New("brave: API key is required and must not contain newlines")
	}
	if braveNilBudget(config.Budget) {
		return nil, errors.New("brave: daily budget is required")
	}
	country := strings.ToUpper(strings.TrimSpace(config.Country))
	if country == "" {
		country = "AU"
	}
	if len(country) != 2 || country[0] < 'A' || country[0] > 'Z' || country[1] < 'A' || country[1] > 'Z' {
		return nil, errors.New("brave: country must be a two-letter code")
	}
	if config.MaxRequests < 0 || config.MaxRequests > braveMaxRequests {
		return nil, errors.New("brave: max requests must be between 1 and 20, or zero for the default")
	}
	if config.MaxCandidates < 0 || config.MaxCandidates > 400 {
		return nil, errors.New("brave: max candidates must be between 1 and 400, or zero for the default")
	}
	if config.MaxRequests == 0 {
		config.MaxRequests = braveMaxRequests
	}
	if config.MaxCandidates == 0 {
		config.MaxCandidates = 20
	}
	client := http.Client{}
	if config.HTTPClient != nil {
		client = *config.HTTPClient
	}
	transport := client.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	if transport, ok := transport.(*http.Transport); ok {
		transport = transport.Clone()
		transport.DisableKeepAlives = true
		transport.ForceAttemptHTTP2 = false
		client.Transport = transport
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &BraveProvider{
		key: config.APIKey, country: country, queries: append([]string(nil), config.Queries...),
		locations: append([]string(nil), config.Locations...), maxCandidates: config.MaxCandidates,
		maxRequests: config.MaxRequests, budget: config.Budget, client: client, runLock: make(chan struct{}, 1),
		operationLock: make(chan struct{}, 1), seen: make(map[string]bool),
	}, nil
}

func braveNilBudget(budget BraveBudget) bool {
	if budget == nil {
		return true
	}
	value := reflect.ValueOf(budget)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

// Discover searches the Cartesian product of configured queries and locations.
// An empty location list searches each query without a location. Reaching the
// provider request or candidate limit between searches returns candidates found so far.
func (p *BraveProvider) Discover(ctx context.Context) ([]Candidate, error) {
	if err := p.lockOperation(ctx); err != nil {
		return nil, err
	}
	defer func() { <-p.operationLock }()
	return p.discover(ctx, p.locations)
}

func (p *BraveProvider) discover(ctx context.Context, locations []string) ([]Candidate, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(p.queries) == 0 {
		return nil, errors.New("brave: at least one query is required for discovery")
	}
	if len(locations) == 0 {
		locations = []string{""}
	}
	for _, query := range p.queries {
		if strings.TrimSpace(query) == "" {
			return nil, errors.New("brave: query must not be empty")
		}
	}
	run := braveRun{provider: p, seen: make(map[string]bool), remaining: p.maxCandidates - len(p.seen)}
	if run.remaining == 0 {
		return nil, nil
	}
	for _, query := range p.queries {
		for _, location := range locations {
			if err := run.search(ctx, query, location); err != nil {
				if errors.Is(err, errBraveRequestLimit) {
					return run.finish(), nil
				}
				return nil, err
			}
			if len(run.candidates) >= run.remaining {
				return run.finish(), nil
			}
		}
	}
	return run.finish(), nil
}

// Search runs one query and optional location against the provider's shared request limit.
// An empty query uses configured queries and locations, unless a location overrides them.
func (p *BraveProvider) Search(ctx context.Context, query, location string) ([]Candidate, error) {
	if err := p.lockOperation(ctx); err != nil {
		return nil, err
	}
	defer func() { <-p.operationLock }()
	if strings.TrimSpace(query) == "" {
		locations := p.locations
		if strings.TrimSpace(location) != "" {
			locations = []string{location}
		}
		return p.discover(ctx, locations)
	}
	run := braveRun{provider: p, seen: make(map[string]bool), remaining: p.maxCandidates - len(p.seen)}
	if run.remaining == 0 {
		return nil, nil
	}
	if err := run.search(ctx, query, location); err != nil {
		return nil, err
	}
	return run.finish(), nil
}

func (p *BraveProvider) lockOperation(ctx context.Context) error {
	select {
	case p.operationLock <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-p.operationLock
			return err
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type braveRun struct {
	provider   *BraveProvider
	seen       map[string]bool
	candidates []Candidate
	remaining  int
}

func (r *braveRun) finish() []Candidate {
	for host := range r.seen {
		r.provider.seen[host] = true
	}
	return r.candidates
}

func (r *braveRun) search(ctx context.Context, query, location string) error {
	p := r.provider
	params := url.Values{
		"q":           {strings.TrimSpace(strings.TrimSpace(query) + " " + strings.TrimSpace(location))},
		"country":     {p.country},
		"search_lang": {"en"},
		"ui_lang":     {"en-AU"},
		"count":       {"20"},
	}
	var response struct {
		Web struct {
			Results []struct {
				URL string `json:"url"`
			} `json:"results"`
		} `json:"web"`
	}
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := p.consumeRequest(ctx); err != nil {
			if errors.Is(err, errBraveRequestLimit) && lastErr != nil {
				return lastErr
			}
			return err
		}
		requestCtx, cancel := context.WithTimeout(ctx, braveRequestTimeout)
		req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, braveEndpoint+"?"+params.Encode(), nil)
		if err != nil {
			cancel()
			return p.safeError("brave: create request: ", err)
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("X-Subscription-Token", p.key)
		resp, err := p.client.Do(req)
		if err != nil {
			cancel()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			lastErr = p.safeError("brave: request failed: ", err)
			if attempt == 2 {
				return lastErr
			}
			if err := braveWait(ctx, time.Duration(attempt+1)*100*time.Millisecond); err != nil {
				return err
			}
			continue
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			cancel()
			lastErr = braveStatusError(resp.StatusCode)
			if !braveRetryable(resp.StatusCode) || attempt == 2 {
				return lastErr
			}
			delay := time.Duration(attempt+1) * 100 * time.Millisecond
			if value := resp.Header.Get("Retry-After"); value != "" {
				seconds, parseErr := strconv.Atoi(value)
				if parseErr != nil || seconds < 0 || seconds > 1 {
					return fmt.Errorf("%w; retry delay exceeds limit or is unsupported", lastErr)
				}
				delay = time.Duration(seconds) * time.Second
			}
			if err := braveWait(ctx, delay); err != nil {
				return err
			}
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, braveMaxResponse+1))
		resp.Body.Close()
		cancel()
		if readErr != nil {
			return p.safeError("brave: read response: ", readErr)
		}
		if len(body) > braveMaxResponse {
			return errors.New("brave: response exceeds size limit")
		}
		if err := json.Unmarshal(body, &response); err != nil {
			return p.safeError("brave: invalid JSON response: ", err)
		}
		for _, result := range response.Web.Results {
			if err := ValidatePublicURL(result.URL); err != nil {
				continue
			}
			u, err := url.Parse(result.URL)
			if err != nil {
				continue
			}
			host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
			host = strings.TrimPrefix(host, "www.")
			if braveExcluded(host) || r.seen[host] || p.seen[host] {
				continue
			}
			r.seen[host] = true
			r.candidates = append(r.candidates, Candidate{URL: result.URL})
			if len(r.candidates) >= r.remaining {
				break
			}
		}
		return nil
	}
	return errors.New("brave: retries exhausted")
}

func (p *BraveProvider) consumeRequest(ctx context.Context) error {
	select {
	case p.runLock <- struct{}{}:
		defer func() { <-p.runLock }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if p.requests >= p.maxRequests {
		return errBraveRequestLimit
	}
	if err := p.budget.Consume(ctx); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return p.safeError("brave: daily budget: ", err)
	}
	p.requests++
	return nil
}

func (p *BraveProvider) safeError(prefix string, err error) error {
	message := err.Error()
	redacted := strings.ReplaceAll(message, p.key, "[REDACTED]")
	redacted = strings.ReplaceAll(redacted, url.QueryEscape(p.key), "[REDACTED]")
	if message != redacted {
		return errors.New(prefix + redacted)
	}
	return fmt.Errorf("%s%w", prefix, err)
}

func braveRetryable(status int) bool {
	return status == http.StatusTooManyRequests || status == http.StatusInternalServerError ||
		status == http.StatusBadGateway || status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout
}

func braveStatusError(status int) error {
	switch status {
	case http.StatusUnauthorized:
		return errors.New("brave: HTTP 401: authentication failed")
	case http.StatusForbidden:
		return errors.New("brave: HTTP 403: access forbidden")
	case http.StatusPaymentRequired:
		return errors.New("brave: HTTP 402: payment or credits required")
	case http.StatusTooManyRequests:
		return errors.New("brave: HTTP 429: rate limited")
	default:
		return fmt.Errorf("brave: HTTP status %d", status)
	}
}

func braveWait(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func braveExcluded(host string) bool {
	for _, domain := range []string{
		"facebook.com", "instagram.com", "linkedin.com", "twitter.com", "x.com", "tiktok.com",
		"youtube.com", "pinterest.com", "reddit.com", "yelp.com", "yelp.com.au",
		"yellowpages.com.au", "truelocal.com.au", "hotfrog.com.au", "localsearch.com.au",
		"tripadvisor.com", "tripadvisor.com.au", "google.com", "google.com.au",
		"bing.com", "apple.com", "whitepages.com.au", "oneflare.com.au",
	} {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}
