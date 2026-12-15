package fingerprint

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Abdullah527382/BizSiteAgent/internal/discovery"
	"github.com/Abdullah527382/BizSiteAgent/internal/model"
)

const (
	inspectorAgent = "BizSiteAgent"
	maxPageBytes   = 2 << 20
	maxRobotsBytes = 512 << 10
)

type liveResolver interface {
	LookupNetIP(context.Context, string, string) ([]netip.Addr, error)
	LookupNS(context.Context, string) ([]*net.NS, error)
	LookupCNAME(context.Context, string) (string, error)
}

// LiveInspector inspects public HTTP(S) sites. The zero value is not usable;
// use NewLiveInspector.
type LiveInspector struct {
	resolver liveResolver
	dial     func(context.Context, string, string) (net.Conn, error)
	slots    chan struct{}
}

// NewLiveInspector creates an inspector with no proxy and a 20-second overall
// deadline. maxConcurrent <= 0 selects the default of five.
func NewLiveInspector(maxConcurrent int) *LiveInspector {
	if maxConcurrent <= 0 {
		maxConcurrent = 5
	}
	d := &net.Dialer{Timeout: 5 * time.Second}
	return &LiveInspector{resolver: net.DefaultResolver, dial: d.DialContext, slots: make(chan struct{}, maxConcurrent)}
}

// Inspect fetches a robots-permitted page and returns observations without
// storing the page body or extracting email addresses.
func (i *LiveInspector) Inspect(ctx context.Context, candidate discovery.Candidate) (discovery.Candidate, []model.Technology, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	select {
	case i.slots <- struct{}{}:
		defer func() { <-i.slots }()
	case <-ctx.Done():
		return candidate, nil, ctx.Err()
	}
	u, err := safeURL(candidate.URL)
	if err != nil {
		return candidate, nil, err
	}
	for redirects := 0; redirects <= 5; redirects++ {
		robotsURL := *u
		robotsURL.Path, robotsURL.RawPath, robotsURL.RawQuery, robotsURL.Fragment = "/robots.txt", "", "", ""
		robots, err := i.get(ctx, &robotsURL, maxRobotsBytes)
		if err != nil {
			return candidate, nil, fmt.Errorf("robots.txt: %w", err)
		}
		if robots.status != http.StatusOK || !utf8.Valid(robots.body) {
			return candidate, nil, fmt.Errorf("robots.txt unavailable or invalid (status %d)", robots.status)
		}
		allowed, err := robotsAllowed(string(robots.body), u)
		if err != nil || !allowed {
			if err != nil {
				return candidate, nil, fmt.Errorf("robots.txt: %w", err)
			}
			return candidate, nil, errors.New("robots.txt disallows URL")
		}
		page, err := i.get(ctx, u, maxPageBytes)
		if err != nil {
			return candidate, nil, err
		}
		if page.status >= 300 && page.status < 400 {
			if redirects == 5 {
				return candidate, nil, errors.New("too many redirects")
			}
			loc := page.header.Get("Location")
			if loc == "" {
				return candidate, nil, errors.New("redirect without location")
			}
			ref, err := url.Parse(loc)
			if err != nil {
				return candidate, nil, errors.New("invalid redirect")
			}
			u, err = safeURL(u.ResolveReference(ref).String())
			if err != nil {
				return candidate, nil, fmt.Errorf("redirect: %w", err)
			}
			continue
		}
		if page.status != http.StatusOK {
			return candidate, nil, fmt.Errorf("page returned status %d", page.status)
		}
		contentType := strings.ToLower(strings.TrimSpace(strings.Split(page.header.Get("Content-Type"), ";")[0]))
		if contentType != "text/html" || !utf8.Valid(page.body) {
			return candidate, nil, errors.New("page is not UTF-8 HTML")
		}
		now := time.Now().UTC()
		technologies, contact := inspectHTML(string(page.body), page.header, u, now)
		if candidate.ContactPage == "" && contact != "" {
			candidate.ContactPage = contact
		}
		enrichStructuredBusiness(&candidate, string(page.body), u)
		technologies = append(technologies, i.inspectDNS(ctx, u, now)...)
		if err := ctx.Err(); err != nil {
			return candidate, nil, err
		}
		candidate.URL = u.String()
		return candidate, technologies, nil
	}
	return candidate, nil, errors.New("too many redirects")
}

type liveResponse struct {
	status int
	header http.Header
	body   []byte
}

func safeURL(raw string) (*url.URL, error) {
	if len(raw) > 8192 || strings.ContainsAny(raw, "\r\n\t") {
		return nil, errors.New("invalid URL")
	}
	if err := discovery.ValidatePublicURL(raw); err != nil {
		return nil, err
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.Host == "" || u.User != nil {
		return nil, errors.New("invalid URL")
	}
	port := u.Port()
	if port != "" && !((u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443")) {
		return nil, errors.New("only default HTTP(S) ports are allowed")
	}
	u.Fragment = ""
	return u, nil
}

func (i *LiveInspector) get(ctx context.Context, u *url.URL, limit int64) (liveResponse, error) {
	transport := &http.Transport{
		Proxy: nil, DisableKeepAlives: true, DisableCompression: true,
		TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 10 * time.Second,
		MaxResponseHeaderBytes: 64 << 10,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil || !strings.EqualFold(host, u.Hostname()) {
				return nil, errors.New("unexpected dial destination")
			}
			ips, err := i.resolver.LookupNetIP(ctx, "ip", host)
			if err != nil || len(ips) == 0 {
				return nil, errors.New("DNS resolution failed")
			}
			if len(ips) > 64 {
				return nil, errors.New("too many DNS addresses")
			}
			for _, ip := range ips {
				if !publicIP(ip) {
					return nil, errors.New("DNS returned a non-public address")
				}
			}
			var lastErr error
			for _, ip := range ips {
				var conn net.Conn
				conn, lastErr = i.dial(ctx, "tcp", net.JoinHostPort(ip.Unmap().String(), port))
				if lastErr == nil {
					return conn, nil
				}
			}
			return nil, lastErr
		},
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return liveResponse{}, err
	}
	req.Header.Set("User-Agent", inspectorAgent)
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := client.Do(req)
	if err != nil {
		return liveResponse{}, fmt.Errorf("fetch failed: %w", err)
	}
	defer resp.Body.Close()
	if encoding := strings.TrimSpace(resp.Header.Get("Content-Encoding")); encoding != "" && !strings.EqualFold(encoding, "identity") {
		return liveResponse{}, errors.New("encoded response rejected")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return liveResponse{}, err
	}
	if int64(len(body)) > limit {
		return liveResponse{}, errors.New("response body exceeds limit")
	}
	return liveResponse{status: resp.StatusCode, header: resp.Header.Clone(), body: body}, nil
}

var blockedIPPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

func publicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return false
	}
	if ip.Is6() && !netip.MustParsePrefix("2000::/3").Contains(ip) {
		return false
	}
	for _, prefix := range blockedIPPrefixes {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

func sameOrigin(a, b *url.URL) bool {
	port := func(u *url.URL) string {
		if u.Port() != "" {
			return u.Port()
		}
		if u.Scheme == "https" {
			return strconv.Itoa(443)
		}
		return strconv.Itoa(80)
	}
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Hostname(), b.Hostname()) && port(a) == port(b)
}
