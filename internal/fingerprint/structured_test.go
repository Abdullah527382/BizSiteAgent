package fingerprint

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"

	"github.com/Abdullah527382/BizSiteAgent/internal/discovery"
)

func TestInspectEnrichesOnlyFetchedStructuredBusiness(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			_, _ = w.Write([]byte("User-agent: *\nAllow: /\n"))
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<script type="application/ld+json">{
		  "@context":"https://schema.org",
		  "@graph":[{"@type":["Organization","LocalBusiness"],"url":"http://example.com/",
		    "name":"Example Shop","telephone":"+1 (212) 555-1234",
		    "address":{"addressLocality":"Sydney","streetAddress":"private field ignored"},
		    "email":"ignored@example.com"}]
		}</script>`))
	}))
	defer server.Close()
	i, _ := testInspector(server, testResolver{ips: map[string][]netip.Addr{"example.com": {netip.MustParseAddr("8.8.8.8")}}, ns: []*net.NS{}})
	candidate := discovery.Candidate{URL: "http://example.com/", HTML: `<script type="application/ld+json">{"@type":"LocalBusiness","name":"wrong"}</script>`}
	got, _, err := i.Inspect(context.Background(), candidate)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Example Shop" || got.Location != "Sydney" || got.Phone != "+1 (212) 555-1234" || got.Category != "" {
		t.Fatalf("unexpected enrichment: %+v", got)
	}
	if got.HTML != candidate.HTML {
		t.Fatal("candidate input HTML unexpectedly modified")
	}
}

func TestStructuredBusinessAmbiguityAndValidation(t *testing.T) {
	page, _ := url.Parse("https://example.com/")
	for _, tc := range []struct {
		name, body               string
		wantName, wantLoc, phone string
	}{
		{"graph", `{"@context":"https://schema.org","@graph":[{"@type":"LocalBusiness","name":"Shop","address":{"addressLocality":"Perth"},"telephone":"+61 2 5555 0101"}]}`, "Shop", "Perth", "+61 2 5555 0101"},
		{"multiple", `{"@context":"https://schema.org","@graph":[{"@type":"LocalBusiness","name":"A"},{"@type":"LocalBusiness","name":"B"}]}`, "", "", ""},
		{"not business", `{"@context":"https://schema.org","@type":"Organization","name":"A"}`, "", "", ""},
		{"spoofed context", `{"@context":"https://evil.example","@type":"LocalBusiness","name":"A"}`, "", "", ""},
		{"different site", `{"@context":"https://schema.org","@type":"LocalBusiness","url":"https://other.example/","name":"A"}`, "", "", ""},
		{"duplicate keys", `{"@context":"https://schema.org","@type":"LocalBusiness","name":"A","name":"B"}`, "", "", ""},
		{"bad values", `{"@context":"https://schema.org","@type":"LocalBusiness","name":"contact@example.com","address":{"addressLocality":"A\nB"},"telephone":"+61 123;ext=42"}`, "", "", ""},
		{"malformed second script", `{"@context":"https://schema.org","@type":"LocalBusiness","name":"A"}</script><script type="application/ld+json">{`, "", "", ""},
		{"nested context", `{"@context":"https://schema.org","@type":"LocalBusiness","name":"A","address":{"@context":"https://evil.example","addressLocality":"B"}}`, "A", "", ""},
		{"unbounded name", `{"@context":"https://schema.org","@type":"LocalBusiness","name":"` + strings.Repeat("x", 121) + `"}`, "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := discovery.Candidate{}
			enrichStructuredBusiness(&candidate, `<script type="application/ld+json">`+tc.body+`</script>`, page)
			if candidate.Name != tc.wantName || candidate.Location != tc.wantLoc || candidate.Phone != tc.phone {
				t.Fatalf("unexpected result: %+v", candidate)
			}
		})
	}
}

func TestStructuredBusinessPreservesExistingFieldsAndIgnoresExternalScript(t *testing.T) {
	page, _ := url.Parse("https://example.com/")
	candidate := discovery.Candidate{Name: "Existing", Location: "Existing place", Phone: "1234567", Category: "Existing category"}
	html := `<script type="application/ld+json" src="https://other.example/data.json">{"@context":"https://schema.org","@type":"LocalBusiness","name":"External"}</script>
	<script type="application/ld+json">{"@context":"https://schema.org","@type":"LocalBusiness","name":"New","address":{"addressLocality":"New place"},"telephone":"123456789"}</script>`
	enrichStructuredBusiness(&candidate, html, page)
	if candidate.Name != "Existing" || candidate.Location != "Existing place" || candidate.Phone != "1234567" || candidate.Category != "Existing category" {
		t.Fatalf("existing fields changed: %+v", candidate)
	}
}
