package discovery

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type testBraveBudget struct {
	mu    sync.Mutex
	used  int
	limit int
}

func (b *testBraveBudget) Consume(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if b.used >= b.limit {
		return errors.New("budget exhausted")
	}
	b.used++
	return nil
}

type braveTestTransport struct {
	target *url.URL
	base   http.RoundTripper
}

type braveTransportFunc func(*http.Request) (*http.Response, error)

func (f braveTransportFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

type braveErrorBudget struct{ err error }

func (b braveErrorBudget) Consume(context.Context) error { return b.err }

func (t braveTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	copy := req.Clone(req.Context())
	u := *req.URL
	u.Scheme, u.Host = t.target.Scheme, t.target.Host
	copy.URL = &u
	return t.base.RoundTrip(copy)
}

func testBraveProvider(t *testing.T, handler http.HandlerFunc, config BraveConfig) (*BraveProvider, *testBraveBudget) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	budget := &testBraveBudget{limit: 100}
	config.APIKey, config.Budget = "test-key", budget
	config.HTTPClient = &http.Client{Transport: braveTestTransport{target, http.DefaultTransport}}
	p, err := NewBraveProvider(config)
	if err != nil {
		t.Fatal(err)
	}
	return p, budget
}

func TestBraveDiscoveryAndFiltering(t *testing.T) {
	var queries []string
	p, budget := testBraveProvider(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/res/v1/web/search" || r.Header.Get("X-Subscription-Token") != "test-key" {
			t.Errorf("unexpected request: %s", r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("country") != "AU" || q.Get("search_lang") != "en" || q.Get("ui_lang") != "en-AU" {
			t.Errorf("unexpected locale: %v", q)
		}
		queries = append(queries, q.Get("q"))
		fmt.Fprint(w, `{"web":{"results":[
			{"url":"https://www.example.com/a","title":"Secret title","description":"Secret snippet"},
			{"url":"https://example.com/b"},
			{"url":"https://m.facebook.com/company"},
			{"url":"https://yellowpages.com.au/listing"},
			{"url":"http://127.0.0.1/"},
			{"url":"https://other.example/"}
		]}}`)
	}, BraveConfig{Queries: []string{"plumbers"}, Locations: []string{"Sydney", "Perth"}})
	got, err := p.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []Candidate{{URL: "https://www.example.com/a"}, {URL: "https://other.example/"}}
	if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(queries, []string{"plumbers Sydney", "plumbers Perth"}) || budget.used != 2 {
		t.Fatalf("got candidates %#v, queries %v, budget %d", got, queries, budget.used)
	}
}

func TestBraveEmptyQueryUsesConfiguredSearches(t *testing.T) {
	var queries []string
	p, budget := testBraveProvider(t, func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.Query().Get("q"))
		fmt.Fprint(w, `{"web":{"results":[]}}`)
	}, BraveConfig{Queries: []string{"plumbers", "bakers"}, Locations: []string{"Sydney", "Perth"}, MaxRequests: 7})
	if _, err := p.Search(context.Background(), "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Search(context.Background(), "  ", " Melbourne "); err != nil {
		t.Fatal(err)
	}
	want := []string{"plumbers Sydney", "plumbers Perth", "bakers Sydney", "bakers Perth", "plumbers Melbourne", "bakers Melbourne"}
	if !reflect.DeepEqual(queries, want) || budget.used != 6 {
		t.Fatalf("queries %v, budget %d", queries, budget.used)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.Search(ctx, "", ""); !errors.Is(err, context.Canceled) || budget.used != 6 {
		t.Fatalf("cancelled search error %v, budget %d", err, budget.used)
	}
	if _, err := p.Search(context.Background(), "", ""); err != nil || budget.used != 7 {
		t.Fatalf("capped search error %v, budget %d", err, budget.used)
	}
}

func TestBraveEmptyQueryRequiresConfiguredQueries(t *testing.T) {
	p, budget := testBraveProvider(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("unexpected request")
	}, BraveConfig{})
	if _, err := p.Search(context.Background(), "", "Sydney"); err == nil || budget.used != 0 {
		t.Fatalf("error %v, budget %d", err, budget.used)
	}
}

func TestBraveRetriesAndLimits(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		calls := 0
		p, budget := testBraveProvider(t, func(w http.ResponseWriter, r *http.Request) {
			calls++
			if calls < 3 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			fmt.Fprint(w, `{"web":{"results":[{"url":"https://example.com"}]}}`)
		}, BraveConfig{})
		got, err := p.Search(context.Background(), "business", "")
		if err != nil || len(got) != 1 || calls != 3 || budget.used != 3 {
			t.Fatalf("got %v, %v, calls %d, budget %d", got, err, calls, budget.used)
		}
	})
	t.Run("per-run", func(t *testing.T) {
		p, budget := testBraveProvider(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		}, BraveConfig{MaxRequests: 1})
		for i := 0; i < 2; i++ {
			_, err := p.Search(context.Background(), "business", "")
			if err == nil || (i == 0 && !strings.Contains(err.Error(), "503")) || (i == 1 && !strings.Contains(err.Error(), "per-provider")) {
				t.Fatalf("unexpected error: %v", err)
			}

		}
		if budget.used != 1 {
			t.Fatalf("budget used %d", budget.used)
		}
	})
	t.Run("daily", func(t *testing.T) {
		calls := 0
		p, budget := testBraveProvider(t, func(w http.ResponseWriter, r *http.Request) {
			calls++
			w.WriteHeader(http.StatusServiceUnavailable)
		}, BraveConfig{})
		budget.limit = 1
		if _, err := p.Search(context.Background(), "business", ""); err == nil || !strings.Contains(err.Error(), "daily budget") || calls != 1 {
			t.Fatalf("got error %v and %d requests", err, calls)
		}
	})
}

func TestBraveErrorHandling(t *testing.T) {
	for _, tt := range []struct {
		name string
		body string
		code int
	}{
		{"auth", "secret server response", http.StatusUnauthorized},
		{"redirect", "", http.StatusFound},
		{"bad json", "{", http.StatusOK},
		{"oversize", strings.Repeat("x", braveMaxResponse+1), http.StatusOK},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			p, budget := testBraveProvider(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.Header().Set("Location", "https://example.com/")
				w.WriteHeader(tt.code)
				fmt.Fprint(w, tt.body)
			}, BraveConfig{})
			_, err := p.Search(context.Background(), "test", "")
			if err == nil || strings.Contains(err.Error(), "secret server response") || calls != 1 || budget.used != 1 {
				t.Fatalf("error %v, calls %d, budget %d", err, calls, budget.used)
			}
		})
	}
}

func TestBraveServiceErrorsAreClearAndRedacted(t *testing.T) {
	for _, tt := range []struct {
		status int
		want   string
	}{
		{http.StatusUnauthorized, "authentication"},
		{http.StatusForbidden, "forbidden"},
		{http.StatusPaymentRequired, "credits"},
		{http.StatusTooManyRequests, "rate limited"},
	} {
		t.Run(fmt.Sprint(tt.status), func(t *testing.T) {
			p, budget := testBraveProvider(t, func(w http.ResponseWriter, r *http.Request) {
				if tt.status == http.StatusTooManyRequests {
					w.Header().Set("Retry-After", "0")
				}
				w.WriteHeader(tt.status)
				fmt.Fprint(w, "secret response test-key")
			}, BraveConfig{})
			_, err := p.Search(context.Background(), "test", "")
			if err == nil || !strings.Contains(err.Error(), fmt.Sprint(tt.status)) ||
				!strings.Contains(err.Error(), tt.want) || strings.Contains(err.Error(), "test-key") ||
				strings.Contains(err.Error(), "secret response") {
				t.Fatalf("unexpected error: %v", err)
			}
			wantRequests := 1
			if tt.status == http.StatusTooManyRequests {
				wantRequests = 3
			}
			if budget.used != wantRequests {
				t.Fatalf("budget used %d, want %d", budget.used, wantRequests)
			}
		})
	}
}

func TestBraveCancellationAndCandidateLimit(t *testing.T) {
	t.Run("cancel during retry", func(t *testing.T) {
		p, budget := testBraveProvider(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
		}, BraveConfig{})
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		defer cancel()
		if _, err := p.Search(ctx, "test", ""); !errors.Is(err, context.DeadlineExceeded) || budget.used != 1 {
			t.Fatalf("error %v, budget %d", err, budget.used)
		}
	})
	t.Run("max candidates", func(t *testing.T) {
		p, budget := testBraveProvider(t, func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{"web":{"results":[{"url":"https://one.example"},{"url":"https://two.example"}]}}`)
		}, BraveConfig{Queries: []string{"one", "two"}, MaxCandidates: 1})
		got, err := p.Discover(context.Background())
		if err != nil || len(got) != 1 || budget.used != 1 {
			t.Fatalf("got %v, error %v, budget %d", got, err, budget.used)
		}
	})
}

func TestBraveConfigValidation(t *testing.T) {
	var nilBudget *testBraveBudget
	for _, cfg := range []BraveConfig{
		{},
		{APIKey: "key"},
		{APIKey: "key", Budget: nilBudget},
		{APIKey: "key", Budget: &testBraveBudget{}, Country: "Australia"},
		{APIKey: "key", Budget: &testBraveBudget{}, MaxRequests: 21},
		{APIKey: "key", Budget: &testBraveBudget{}, MaxCandidates: -1},
	} {
		if _, err := NewBraveProvider(cfg); err == nil {
			t.Fatalf("expected config error for %#v", cfg)
		}

	}
}

func TestBraveDiscoverStopsAtPlannedLimit(t *testing.T) {
	queries := []string{"a", "b", "c", "d", "e", "f", "g"}
	locations := []string{"a", "b", "c", "d", "e", "f", "g"}
	calls := 0
	p, budget := testBraveProvider(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		fmt.Fprintf(w, `{"web":{"results":[{"url":"https://site%d.example"}]}}`, calls)
	}, BraveConfig{Queries: queries, Locations: locations, MaxRequests: 10})
	got, err := p.Discover(context.Background())
	if err != nil || len(got) != 10 || calls != 10 || budget.used != 10 {
		t.Fatalf("got %d candidates, %d calls, budget %d, error %v", len(got), calls, budget.used, err)
	}
	for _, c := range got {
		if c.Name != "" || c.Location != "" || c.Category != "" {
			t.Fatalf("unverified fields populated: %+v", c)
		}
	}
}

func TestBraveDiscoverPropagatesFailuresAfterResults(t *testing.T) {
	for _, daily := range []bool{false, true} {
		t.Run(fmt.Sprintf("daily=%t", daily), func(t *testing.T) {
			calls := 0
			p, budget := testBraveProvider(t, func(w http.ResponseWriter, r *http.Request) {
				calls++
				if calls == 1 {
					fmt.Fprint(w, `{"web":{"results":[{"url":"https://one.example"}]}}`)
					return
				}
				w.WriteHeader(http.StatusServiceUnavailable)
			}, BraveConfig{Queries: []string{"one", "two"}, MaxRequests: 2})
			if daily {
				budget.limit = 1
			}
			got, err := p.Discover(context.Background())
			if err == nil || len(got) != 0 {
				t.Fatalf("expected failure without partial results, got %v, %v", got, err)
			}
			if daily && !strings.Contains(err.Error(), "daily budget") {
				t.Fatalf("expected daily budget error, got %v", err)
			}
			if !daily && !strings.Contains(err.Error(), "503") {
				t.Fatalf("expected HTTP error, got %v", err)
			}
		})
	}
}

func TestBraveProviderLifetimeLimitConcurrent(t *testing.T) {
	p, budget := testBraveProvider(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"web":{"results":[]}}`)
	}, BraveConfig{MaxRequests: 2, Queries: []string{"test"}})
	if _, err := p.Discover(context.Background()); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 10)
	for i := 0; i < cap(errs); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := p.Search(context.Background(), "test", "")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	succeeded := 0
	for err := range errs {
		if err == nil {
			succeeded++
		} else if !strings.Contains(err.Error(), "per-provider") {
			t.Fatal(err)
		}
	}
	if succeeded != 1 || budget.used != 2 {
		t.Fatalf("successful searches %d, budget %d", succeeded, budget.used)
	}
}

func TestBraveCandidatesLimitedAcrossCalls(t *testing.T) {
	var calls int
	p, budget := testBraveProvider(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			fmt.Fprint(w, `{"web":{"results":[{"url":"https://www.one.example/a"}]}}`)
		} else {
			fmt.Fprint(w, `{"web":{"results":[{"url":"https://one.example/b"},{"url":"https://two.example/"},{"url":"https://three.example/"}]}}`)
		}
	}, BraveConfig{Queries: []string{"test"}, MaxCandidates: 2})
	first, err := p.Discover(context.Background())
	if err != nil || len(first) != 1 {
		t.Fatalf("first: %v, %v", first, err)
	}
	second, err := p.Search(context.Background(), "another", "")
	if err != nil || len(second) != 1 || second[0].URL != "https://two.example/" {
		t.Fatalf("second: %v, %v", second, err)
	}
	third, err := p.Search(context.Background(), "more", "")
	if err != nil || len(third) != 0 || calls != 2 || budget.used != 2 {
		t.Fatalf("third: %v, %v, calls %d, budget %d", third, err, calls, budget.used)
	}
}

func TestBraveCandidateLimitConcurrent(t *testing.T) {
	var calls atomic.Int32
	p, _ := testBraveProvider(t, func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		fmt.Fprintf(w, `{"web":{"results":[{"url":"https://site%d.example/"}]}}`, n)
	}, BraveConfig{MaxCandidates: 2})
	var wg sync.WaitGroup
	counts := make(chan int, 8)
	for i := 0; i < cap(counts); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := p.Search(context.Background(), "business", "")
			if err != nil {
				t.Error(err)
			}
			counts <- len(got)
		}()
	}
	wg.Wait()
	close(counts)
	total := 0
	for count := range counts {
		total += count
	}
	if total != 2 || calls.Load() != 2 {
		t.Fatalf("returned %d candidates in %d calls", total, calls.Load())
	}
}

func TestBraveCandidateLimitWaitRespectsCancellation(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	p, _ := testBraveProvider(t, func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		fmt.Fprint(w, `{"web":{"results":[{"url":"https://one.example/"}]}}`)
	}, BraveConfig{MaxCandidates: 1})
	done := make(chan error, 1)
	go func() {
		_, err := p.Search(context.Background(), "first", "")
		done <- err
	}()
	<-started
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := p.Search(ctx, "second", "")
	close(release)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("waiting search: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestBraveFailedDiscoveryDoesNotConsumeCandidateLimit(t *testing.T) {
	p, budget := testBraveProvider(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("q") == "failure" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		fmt.Fprint(w, `{"web":{"results":[{"url":"https://one.example/"}]}}`)
	}, BraveConfig{Queries: []string{"success", "failure"}, MaxCandidates: 2})
	if got, err := p.Discover(context.Background()); err == nil || len(got) != 0 {
		t.Fatalf("failed discovery: %v, %v", got, err)
	}
	got, err := p.Search(context.Background(), "success", "")
	if err != nil || len(got) != 1 || budget.used != 5 {
		t.Fatalf("following search: %v, %v, budget %d", got, err, budget.used)
	}
}

func TestBraveRedactsCredentialsInErrors(t *testing.T) {
	key := "a+b/key"
	for _, tt := range []struct {
		name   string
		budget BraveBudget
		client *http.Client
	}{
		{"budget", braveErrorBudget{fmt.Errorf("failed: %s", key)}, nil},
		{"transport", &testBraveBudget{limit: 3}, &http.Client{Transport: braveTransportFunc(func(*http.Request) (*http.Response, error) {
			return nil, fmt.Errorf("failed: %s %s", key, url.QueryEscape(key))
		})}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p, err := NewBraveProvider(BraveConfig{APIKey: key, Budget: tt.budget, HTTPClient: tt.client})
			if err != nil {
				t.Fatal(err)
			}
			_, err = p.Search(context.Background(), "test", "")
			if err == nil || strings.Contains(err.Error(), key) || strings.Contains(err.Error(), url.QueryEscape(key)) || !strings.Contains(err.Error(), "[REDACTED]") {
				t.Fatalf("credential not redacted: %v", err)
			}
		})
	}
}
