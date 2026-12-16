package checker

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Abdullah527382/BizSiteAgent/internal/discovery"
	"github.com/Abdullah527382/BizSiteAgent/internal/model"
)

const testToken = "test-token-with-enough-randomness-for-api-tests"

type testInspector struct {
	calls   atomic.Int32
	inspect func(context.Context, discovery.Candidate) (discovery.Candidate, []model.Technology, error)
}

func (i *testInspector) Inspect(ctx context.Context, candidate discovery.Candidate) (discovery.Candidate, []model.Technology, error) {
	i.calls.Add(1)
	return i.inspect(ctx, candidate)
}

func newTestHandler(t *testing.T, inspector *testInspector, quota int) http.Handler {
	t.Helper()
	handler, err := NewHandler(Config{
		Token: testToken, Inspector: inspector, MaxConcurrent: 2,
		MaxRequestsPerMinute: quota,
	})
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

func checkRequest(handler http.Handler, token, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, "/api/v1/check", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func TestHealthAndCheckResponse(t *testing.T) {
	inspector := &testInspector{inspect: func(_ context.Context, candidate discovery.Candidate) (discovery.Candidate, []model.Technology, error) {
		if candidate.URL != "https://example.com/start" {
			t.Fatalf("unexpected input URL %q", candidate.URL)
		}
		candidate.URL = "https://example.com/final"
		return candidate, []model.Technology{{
			Name: "ExampleCMS", Category: "cms", Confidence: "high",
			Evidence: "generator metadata", SourceURL: "https://example.com/final",
		}}, nil
	}}
	handler := newTestHandler(t, inspector, 10)

	health := httptest.NewRecorder()
	handler.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if health.Code != http.StatusOK || !strings.Contains(health.Body.String(), `"status":"ok"`) {
		t.Fatalf("unexpected health response: %d %s", health.Code, health.Body.String())
	}

	response := checkRequest(handler, testToken, `{"url":"https://example.com/start"}`)
	if response.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", response.Code, response.Body.String())
	}
	var result Response
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.RequestID == "" || result.InputURL != "https://example.com/start" ||
		result.FinalURL != "https://example.com/final" || result.AssessmentTimestamp.IsZero() {
		t.Fatalf("incomplete response: %+v", result)
	}
	if len(result.Technologies) != 1 || result.Technologies[0].Category != "cms" ||
		result.Technologies[0].Confidence != "high" || result.Technologies[0].Evidence == "" {
		t.Fatalf("technology evidence missing: %+v", result.Technologies)
	}
	if len(result.Limitations) == 0 || inspector.calls.Load() != 1 {
		t.Fatalf("limitations or inspection missing: %+v, calls=%d", result.Limitations, inspector.calls.Load())
	}
}

func TestAuthenticationAndInvalidRequestsDoNotInspect(t *testing.T) {
	inspector := &testInspector{inspect: func(context.Context, discovery.Candidate) (discovery.Candidate, []model.Technology, error) {
		t.Fatal("inspector called for an invalid request")
		return discovery.Candidate{}, nil, nil
	}}
	handler := newTestHandler(t, inspector, 10)
	for _, tc := range []struct {
		name   string
		token  string
		body   string
		status int
	}{
		{"missing auth", "", `{"url":"https://example.com"}`, http.StatusUnauthorized},
		{"invalid auth", "wrong", `{"url":"https://example.com"}`, http.StatusUnauthorized},
		{"malformed JSON", testToken, `{"url":`, http.StatusBadRequest},
		{"private destination", testToken, `{"url":"http://127.0.0.1"}`, http.StatusBadRequest},
		{"nonstandard port", testToken, `{"url":"https://example.com:8443"}`, http.StatusBadRequest},
		{"unknown field", testToken, `{"url":"https://example.com","html":"secret"}`, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := checkRequest(handler, tc.token, tc.body)
			if response.Code != tc.status {
				t.Fatalf("got status %d, want %d: %s", response.Code, tc.status, response.Body.String())
			}
		})
	}
	if got := inspector.calls.Load(); got != 0 {
		t.Fatalf("inspection started %d times", got)
	}
}

func TestRequestBodyLimitAndQuota(t *testing.T) {
	inspector := &testInspector{inspect: func(_ context.Context, candidate discovery.Candidate) (discovery.Candidate, []model.Technology, error) {
		return candidate, nil, nil
	}}
	handler := newTestHandler(t, inspector, 1)

	large := checkRequest(handler, testToken, `{"url":"`+strings.Repeat("a", maxRequestBytes)+`"}`)
	if large.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("got body-limit status %d", large.Code)
	}
	first := checkRequest(handler, testToken, `{"url":"https://example.com"}`)
	second := checkRequest(handler, testToken, `{"url":"https://example.com"}`)
	if first.Code != http.StatusOK || second.Code != http.StatusTooManyRequests {
		t.Fatalf("unexpected quota statuses %d and %d", first.Code, second.Code)
	}
	if inspector.calls.Load() != 1 {
		t.Fatalf("quota did not prevent inspection: %d calls", inspector.calls.Load())
	}
}

func TestInspectionTimeoutIsReported(t *testing.T) {
	inspector := &testInspector{inspect: func(ctx context.Context, _ discovery.Candidate) (discovery.Candidate, []model.Technology, error) {
		<-ctx.Done()
		return discovery.Candidate{}, nil, ctx.Err()
	}}
	handler := newTestHandler(t, inspector, 1)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/check", strings.NewReader(`{"url":"https://example.com"}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+testToken)
	ctx, cancel := context.WithTimeout(request.Context(), time.Millisecond)
	defer cancel()
	request = request.WithContext(ctx)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusGatewayTimeout {
		t.Fatalf("got status %d: %s", response.Code, response.Body.String())
	}
}
