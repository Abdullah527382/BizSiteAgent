package checker

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Abdullah527382/BizSiteAgent/internal/discovery"
	"github.com/Abdullah527382/BizSiteAgent/internal/model"
)

const (
	maxRequestBytes = 8 << 10
	maxURLBytes     = 8192
	defaultQuota    = 60
)

type Inspector interface {
	Inspect(context.Context, discovery.Candidate) (discovery.Candidate, []model.Technology, error)
}

type Config struct {
	Token                string
	Inspector            Inspector
	MaxConcurrent        int
	MaxRequestsPerMinute int
}

type Response struct {
	RequestID           string             `json:"request_id"`
	InputURL            string             `json:"input_url"`
	FinalURL            string             `json:"final_url"`
	AssessmentTimestamp time.Time          `json:"assessment_timestamp"`
	Technologies        []model.Technology `json:"technologies"`
	Limitations         []string           `json:"limitations"`
}

type Server struct {
	tokenHash [sha256.Size]byte
	inspector Inspector
	slots     chan struct{}
	quota     int
	now       func() time.Time

	mu          sync.Mutex
	windowStart time.Time
	requests    int
}

func NewHandler(cfg Config) (http.Handler, error) {
	if strings.TrimSpace(cfg.Token) == "" {
		return nil, errors.New("checker token is required")
	}
	if len(cfg.Token) < 32 {
		return nil, errors.New("checker token must be at least 32 bytes")
	}
	if cfg.Inspector == nil {
		return nil, errors.New("checker inspector is required")
	}
	if cfg.MaxConcurrent <= 0 {
		cfg.MaxConcurrent = 5
	}
	if cfg.MaxConcurrent > 100 {
		return nil, errors.New("checker concurrency limit must not exceed 100")
	}
	if cfg.MaxRequestsPerMinute == 0 {
		cfg.MaxRequestsPerMinute = defaultQuota
	}
	if cfg.MaxRequestsPerMinute < 1 {
		return nil, errors.New("checker request quota must be positive")
	}
	server := &Server{
		tokenHash: sha256.Sum256([]byte(cfg.Token)),
		inspector: cfg.Inspector,
		slots:     make(chan struct{}, cfg.MaxConcurrent),
		quota:     cfg.MaxRequestsPerMinute,
		now:       time.Now,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", server.health)
	mux.HandleFunc("/api/v1/check", server.check)
	return mux, nil
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) check(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !s.authenticated(r) {
		w.Header().Set("WWW-Authenticate", `Bearer`)
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "content type must be application/json")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	var request struct {
		URL string `json:"url"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		} else {
			writeError(w, http.StatusBadRequest, "invalid JSON request")
		}
		return
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid JSON request")
		return
	}
	if len(request.URL) > maxURLBytes || validateURL(request.URL) != nil {
		writeError(w, http.StatusBadRequest, "invalid public website URL")
		return
	}
	if !s.takeQuota() {
		w.Header().Set("Retry-After", "60")
		writeError(w, http.StatusTooManyRequests, "request quota exceeded")
		return
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		writeError(w, http.StatusTooManyRequests, "inspection capacity reached")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	requestID, err := newRequestID()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create request ID")
		return
	}
	candidate, technologies, err := s.inspector.Inspect(ctx, discovery.Candidate{URL: request.URL})
	if err != nil {
		if ctx.Err() != nil {
			writeError(w, http.StatusGatewayTimeout, "website assessment timed out")
			return
		}
		writeError(w, http.StatusBadGateway, "website assessment failed")
		return
	}
	if err := ctx.Err(); err != nil {
		writeError(w, http.StatusGatewayTimeout, "website assessment timed out")
		return
	}
	if technologies == nil {
		technologies = []model.Technology{}
	}
	writeJSON(w, http.StatusOK, Response{
		RequestID:           requestID,
		InputURL:            request.URL,
		FinalURL:            candidate.URL,
		AssessmentTimestamp: s.now().UTC(),
		Technologies:        technologies,
		Limitations: []string{
			"Only bounded, publicly accessible, robots-permitted content was inspected.",
			"Results reflect observable technology indicators and may be incomplete.",
			"Absence of a detection does not prove that a technology is not in use.",
		},
	})
}

func (s *Server) authenticated(r *http.Request) bool {
	value := r.Header.Get("Authorization")
	token, ok := strings.CutPrefix(value, "Bearer ")
	if !ok {
		return false
	}
	sum := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(s.tokenHash[:], sum[:]) == 1
}

func (s *Server) takeQuota() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	window := now.Truncate(time.Minute)
	if !window.Equal(s.windowStart) {
		s.windowStart = window
		s.requests = 0
	}
	if s.requests >= s.quota {
		return false
	}
	s.requests++
	return true
}

func validateURL(raw string) error {
	if err := discovery.ValidatePublicURL(raw); err != nil {
		return err
	}
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	port := u.Port()
	if port != "" && !((u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443")) {
		return fmt.Errorf("only standard HTTP(S) ports are allowed")
	}
	return nil
}

func newRequestID() (string, error) {
	value := make([]byte, 16)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return hex.EncodeToString(value), nil
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
