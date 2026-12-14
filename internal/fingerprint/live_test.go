package fingerprint

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Abdullah527382/BizSiteAgent/internal/discovery"
)

type testResolver struct {
	ips   map[string][]netip.Addr
	cname string
	ns    []*net.NS
}

func (r testResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	if ips := r.ips[host]; len(ips) != 0 {
		return ips, nil
	}
	return nil, errors.New("unknown host")
}
func (r testResolver) LookupCNAME(context.Context, string) (string, error) { return r.cname, nil }
func (r testResolver) LookupNS(context.Context, string) ([]*net.NS, error) { return r.ns, nil }

func testInspector(server *httptest.Server, resolver testResolver) (*LiveInspector, *[]string) {
	i := NewLiveInspector(2)
	i.resolver = resolver
	var mu sync.Mutex
	addresses := []string{}
	serverURL, _ := url.Parse(server.URL)
	i.dial = func(ctx context.Context, network, address string) (net.Conn, error) {
		mu.Lock()
		addresses = append(addresses, address)
		mu.Unlock()
		return (&net.Dialer{}).DialContext(ctx, network, serverURL.Host)
	}
	return i, &addresses
}

func TestLiveInspectSignaturesAndPinnedDial(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			_, _ = w.Write([]byte("User-agent: *\nDisallow: /private\n"))
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!-- <meta name="generator" content="Wix"> -->
			<script>var x = '<script src="https://vercel.app/x">';</script>
			<meta name="generator" content="WordPress 6.0">
			<script src="/_next/static/main.js"></script>
			<script src="https://calendly.com/widget.js"></script>
			<script src="https://evilvercel.app/widget.js"></script>
			<a href="/contact">Contact</a><a href="mailto:test@example.org">Email</a>`))
	}))
	defer server.Close()
	resolver := testResolver{ips: map[string][]netip.Addr{"example.com": {netip.MustParseAddr("8.8.8.8")}}, ns: []*net.NS{{Host: "ns.cloudflare.com."}}}
	i, addresses := testInspector(server, resolver)
	candidate, got, err := i.Inspect(context.Background(), discovery.Candidate{URL: "http://example.com/"})
	if err != nil {
		t.Fatal(err)
	}
	if candidate.ContactPage != "http://example.com/contact" || candidate.HTML != "" || candidate.Phone != "" {
		t.Fatalf("unexpected candidate: %+v", candidate)
	}
	seen := map[string]string{}
	for _, tech := range got {
		if tech.SourceURL == "" || tech.ObservedAt.IsZero() || tech.Confidence == "" || tech.Evidence == "" {
			t.Errorf("incomplete technology: %+v", tech)
		}
		seen[tech.Name] = tech.Category
	}
	for name, category := range map[string]string{"WordPress": "cms", "Next.js": "framework", "Booking widget": "widget", "Cloudflare DNS": "dns"} {
		if seen[name] != category {
			t.Errorf("missing or incorrect %s: %v", name, seen)
		}
	}
	if _, ok := seen["Vercel"]; ok {
		t.Error("Next.js or third-party assets must not imply Vercel")
	}
	for _, address := range *addresses {
		if address != "8.8.8.8:80" {
			t.Errorf("not pinned to validated IP: %s", address)
		}
	}
	if len(*addresses) != 2 {
		t.Errorf("expected robots and page requests, got %v", *addresses)
	}
}

func TestLiveRejectsMixedDNSAndUnsafeRedirect(t *testing.T) {
	for _, tc := range []struct {
		name string
		ips  []netip.Addr
		dest string
	}{
		{"mixed DNS", []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("127.0.0.1")}, ""},
		{"redirect to metadata", []netip.Addr{netip.MustParseAddr("8.8.8.8")}, "http://169.254.169.254/latest"},
		{"redirect to credentials", []netip.Addr{netip.MustParseAddr("8.8.8.8")}, "http://x@example.com/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/robots.txt" {
					_, _ = w.Write([]byte("User-agent: *\nAllow: /\n"))
					return
				}
				http.Redirect(w, r, tc.dest, http.StatusFound)
			}))
			defer server.Close()
			i, addresses := testInspector(server, testResolver{ips: map[string][]netip.Addr{"example.com": tc.ips}})
			_, _, err := i.Inspect(context.Background(), discovery.Candidate{URL: "http://example.com/"})
			if err == nil {
				t.Fatal("expected rejection")
			}
			if tc.name == "mixed DNS" && len(*addresses) != 0 {
				t.Fatal("dialed despite non-public DNS answer")
			}
		})
	}
}

func TestLiveRobotsFailClosedAndRedirectRechecked(t *testing.T) {
	for _, mode := range []string{"missing", "robots-redirect", "disallowed", "redirect-disallowed"} {
		t.Run(mode, func(t *testing.T) {
			requests := []string{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests = append(requests, r.Host+r.URL.Path)
				if r.URL.Path == "/robots.txt" {
					switch mode {
					case "missing":
						http.NotFound(w, r)
					case "robots-redirect":
						http.Redirect(w, r, "/other", http.StatusFound)
					case "disallowed":
						_, _ = w.Write([]byte("User-agent: *\nDisallow: /\n"))
					default:
						if r.Host == "other.com" {
							_, _ = w.Write([]byte("User-agent: *\nDisallow: /\n"))
						} else {
							_, _ = w.Write([]byte("User-agent: *\nAllow: /\n"))
						}
					}
					return
				}
				if mode == "redirect-disallowed" {
					http.Redirect(w, r, "http://other.com/private", http.StatusFound)
				}
			}))
			defer server.Close()
			i, _ := testInspector(server, testResolver{ips: map[string][]netip.Addr{"example.com": {netip.MustParseAddr("8.8.8.8")}, "other.com": {netip.MustParseAddr("1.1.1.1")}}})
			if _, _, err := i.Inspect(context.Background(), discovery.Candidate{URL: "http://example.com/"}); err == nil {
				t.Fatal("expected robots rejection")
			}
			if strings.Contains(strings.Join(requests, ","), "other.com/private") {
				t.Fatal("followed disallowed redirect")
			}
		})
	}
}

func TestRobotsMatching(t *testing.T) {
	body := "User-agent: *\nDisallow: /\nUser-agent: BizSiteAgent\nDisallow: /private*\nAllow: /private/public$\n"
	for _, tc := range []struct {
		path string
		want bool
	}{{"/", true}, {"/private/secret", false}, {"/private/public", true}, {"/private/public?x=1", false}, {"/%70rivate", false}} {
		u, _ := url.Parse("https://example.com" + tc.path)
		got, err := robotsAllowed(body, u)
		if err != nil || got != tc.want {
			t.Errorf("%s: allowed %v, err %v", tc.path, got, err)
		}
	}
}

func TestRedirectAndDNSProviderEvidence(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			_, _ = w.Write([]byte("User-agent: *\nAllow: /\n"))
		} else if r.Host == "example.com" {
			http.Redirect(w, r, "http://other.com/home", http.StatusFound)
		} else {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<meta name="generator" content="Duda"><script src="https://oraclecloud.com/widget.js"></script>`))
		}
	}))
	defer server.Close()
	resolver := testResolver{
		ips: map[string][]netip.Addr{
			"example.com": {netip.MustParseAddr("8.8.8.8")},
			"other.com":   {netip.MustParseAddr("1.1.1.1")},
		},
		cname: "site.oraclecloud.com.",
		ns:    []*net.NS{{Host: "ns1.oracledns.com."}, {Host: "ns2.oracledns.com."}},
	}
	i, _ := testInspector(server, resolver)
	candidate, got, err := i.Inspect(context.Background(), discovery.Candidate{URL: "http://example.com/"})
	if err != nil {
		t.Fatal(err)
	}
	if candidate.URL != "http://other.com/home" {
		t.Fatalf("unexpected final URL %q", candidate.URL)
	}
	seen := map[string]int{}
	for _, tech := range got {
		seen[tech.Name]++
		if tech.Name == "Oracle Cloud" && tech.Category != "dns target" {
			t.Errorf("CNAME must not be reported as hosting: %+v", tech)
		}
	}
	for _, name := range []string{"Duda", "Oracle Cloud", "Oracle Cloud DNS"} {
		if seen[name] != 1 {
			t.Errorf("expected exactly one %s: %v", name, seen)
		}
	}
}

func TestThirdPartyReferencesDoNotEstablishProviders(t *testing.T) {
	page, _ := url.Parse("https://example.com/")
	got, _ := inspectHTML(`<script src="https://oraclecloud.com/widget.js"></script><script src="https://vercel.app/widget.js"></script><script>ı <meta name="generator" content="Duda"></script>`, nil, page, time.Now())
	if len(got) != 0 {
		t.Fatalf("unrelated assets or script text treated as evidence: %+v", got)
	}
}

func TestInspectionLimitsAndCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			_, _ = w.Write([]byte("User-agent: *\nAllow: /\n"))
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(strings.Repeat("x", maxPageBytes+1)))
	}))
	defer server.Close()
	i, _ := testInspector(server, testResolver{ips: map[string][]netip.Addr{"example.com": {netip.MustParseAddr("8.8.8.8")}}})
	c := discovery.Candidate{URL: "http://example.com/"}
	if _, _, err := i.Inspect(context.Background(), c); err == nil || !strings.Contains(err.Error(), "exceeds limit") {
		t.Fatalf("expected size limit error, got %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := i.Inspect(ctx, c); err == nil {
		t.Fatal("canceled inspection succeeded")
	}
}

func TestPublicAddressAndURLValidation(t *testing.T) {
	for _, raw := range []string{"127.0.0.1", "10.0.0.1", "100.64.0.1", "192.0.2.1", "240.0.0.1", "::1", "64:ff9b::808:808", "::ffff:127.0.0.1"} {
		if publicIP(netip.MustParseAddr(raw)) {
			t.Errorf("accepted non-public %s", raw)
		}
	}
	for _, raw := range []string{"http://user@example.com/", "http://example.com:8080/", "http://localhost/", "file:///etc/passwd"} {
		if _, err := safeURL(raw); err == nil {
			t.Errorf("accepted unsafe URL %q", raw)
		}
	}
}
