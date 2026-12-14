package fingerprint

import (
	"context"
	"html"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/Abdullah527382/BizSiteAgent/internal/model"
)

func inspectHTML(body string, headers http.Header, page *url.URL, now time.Time) ([]model.Technology, string) {
	var out []model.Technology
	seen := map[string]bool{}
	add := func(name, category, evidence string) {
		if !seen[name] {
			seen[name] = true
			out = append(out, model.Technology{Name: name, Category: category, Confidence: "high", Evidence: evidence, SourceURL: page.String(), ObservedAt: now})
		}
	}
	if strings.EqualFold(strings.TrimSpace(headers.Get("X-Powered-By")), "Next.js") {
		add("Next.js", "framework", "X-Powered-By: Next.js")
	}
	if headers.Get("X-Vercel-Id") != "" {
		add("Vercel", "edge", "X-Vercel-Id response header")
	}
	var contact string
	scanTags(body, func(tag string, attrs map[string]string) {
		if tag == "meta" && strings.EqualFold(attrs["name"], "generator") {
			generator := strings.ToLower(strings.TrimSpace(attrs["content"]))
			switch {
			case generator == "wordpress" || strings.HasPrefix(generator, "wordpress "):
				add("WordPress", "cms", "generator meta tag identifies WordPress")
			case generator == "wix.com website builder" || generator == "wix":
				add("Wix", "site builder", "generator meta tag identifies Wix")
			case generator == "base44":
				add("Base44", "site builder", "generator meta tag identifies Base44")
			case generator == "duda" || strings.HasPrefix(generator, "duda "):
				add("Duda", "site builder", "generator meta tag identifies Duda")
			}
		}
		if (tag == "html" || tag == "body") && attrs["data-duda-site"] != "" {
			add("Duda", "site builder", "Duda site attribute on document root")
		}
		for _, class := range strings.Fields(strings.ToLower(attrs["class"])) {
			if class == "elementor" || strings.HasPrefix(class, "elementor-") {
				add("Elementor", "site builder", "Elementor HTML class")
			}
		}
		if tag == "a" && contact == "" {
			if ref, err := url.Parse(attrs["href"]); err == nil && ref.User == nil && ref.RawQuery == "" {
				resolved := page.ResolveReference(ref)
				if checked, err := safeURL(resolved.String()); err == nil && sameOrigin(page, checked) && !strings.Contains(checked.Path, "@") {
					path := strings.ToLower(strings.Trim(checked.Path, "/"))
					parts := strings.Split(path, "/")
					last := parts[len(parts)-1]
					if last == "contact" || last == "contact-us" {
						contact = checked.String()
					}
				}
			}
		}
		var asset string
		if tag == "script" {
			asset = attrs["src"]
		} else if tag == "link" {
			asset = attrs["href"]
		} else if tag == "iframe" {
			asset = attrs["src"]
		}
		ref, err := url.Parse(asset)
		if asset == "" || err != nil || ref.User != nil {
			return
		}
		assetURL := page.ResolveReference(ref)
		if assetURL.Scheme != "http" && assetURL.Scheme != "https" {
			return
		}
		host := strings.ToLower(strings.TrimSuffix(assetURL.Hostname(), "."))
		path := strings.ToLower(assetURL.EscapedPath())
		if sameOrigin(page, assetURL) && (strings.HasPrefix(path, "/wp-content/") || strings.HasPrefix(path, "/wp-includes/")) {
			add("WordPress", "cms", "same-origin WordPress asset path")
		}
		if sameOrigin(page, assetURL) && strings.HasPrefix(path, "/_next/static/") {
			add("Next.js", "framework", "same-origin Next.js static asset path")
		}
		switch {
		case domainIs(host, "wixstatic.com"):
			add("Wix", "site builder", "Wix static asset domain")
		case domainIs(host, "calendly.com"), domainIs(host, "acuityscheduling.com"):
			add("Booking widget", "widget", "embedded booking provider asset")
		case domainIs(host, "userway.org"), domainIs(host, "accessibe.com"), domainIs(host, "equalweb.com"):
			add("Accessibility widget", "widget", "embedded accessibility provider asset")
		}
	}, nil)
	return out, contact
}

func domainIs(host, domain string) bool {
	return host == domain || strings.HasSuffix(host, "."+domain)
}

func (i *LiveInspector) inspectDNS(ctx context.Context, page *url.URL, now time.Time) []model.Technology {
	host := page.Hostname()
	var out []model.Technology
	add := func(name, category, evidence string) {
		out = append(out, model.Technology{Name: name, Category: category, Confidence: "high", Evidence: evidence, SourceURL: "dns://" + host, ObservedAt: now})
	}
	if cname, err := i.resolver.LookupCNAME(ctx, host); err == nil {
		cname = strings.ToLower(strings.TrimSuffix(cname, "."))
		if domainIs(cname, "vercel-dns.com") {
			add("Vercel", "dns target", "CNAME points to vercel-dns.com")
		}
		if domainIs(cname, "oraclecloud.com") {
			add("Oracle Cloud", "dns target", "CNAME points to oraclecloud.com")
		}
	}
	if servers, err := i.resolver.LookupNS(ctx, host); err == nil {
		cloudflare, oracle := false, false
		for _, server := range servers {
			if server != nil && !cloudflare && domainIs(strings.ToLower(strings.TrimSuffix(server.Host, ".")), "cloudflare.com") {
				add("Cloudflare DNS", "dns", "NS record names a Cloudflare nameserver")
				cloudflare = true
			}
			if server != nil && !oracle && domainIs(strings.ToLower(strings.TrimSuffix(server.Host, ".")), "oracledns.com") {
				add("Oracle Cloud DNS", "dns", "NS record names an Oracle DNS nameserver")
				oracle = true
			}
		}
	}
	return out
}

// scanTags extracts start tags and attributes, ignoring comments and raw-text bodies.
func scanTags(s string, visit func(string, map[string]string), script func(map[string]string, string)) {
	lowerBytes := []byte(s)
	for j, c := range lowerBytes {
		if c >= 'A' && c <= 'Z' {
			lowerBytes[j] = c + ('a' - 'A')
		}
	}
	lower := string(lowerBytes)
	for pos := 0; pos < len(s); {
		start := strings.IndexByte(s[pos:], '<')
		if start < 0 {
			return
		}
		pos += start
		if strings.HasPrefix(s[pos:], "<!--") {
			end := strings.Index(s[pos+4:], "-->")
			if end < 0 {
				return
			}
			pos += 4 + end + 3
			continue
		}
		j := pos + 1
		if j >= len(s) || !isName(s[j]) {
			pos++
			continue
		}
		for j < len(s) && isName(s[j]) {
			j++
		}
		tag := lower[pos+1 : j]
		attrs := map[string]string{}
		for j < len(s) {
			for j < len(s) && (unicode.IsSpace(rune(s[j])) || s[j] == '/') {
				j++
			}
			if j >= len(s) || s[j] == '>' {
				break
			}
			start = j
			for j < len(s) && !unicode.IsSpace(rune(s[j])) && !strings.ContainsRune("=/>", rune(s[j])) {
				j++
			}
			if start == j {
				j++
				continue
			}
			key := strings.ToLower(s[start:j])
			for j < len(s) && unicode.IsSpace(rune(s[j])) {
				j++
			}
			value := ""
			if j < len(s) && s[j] == '=' {
				j++
				for j < len(s) && unicode.IsSpace(rune(s[j])) {
					j++
				}
				if j < len(s) && (s[j] == '"' || s[j] == '\'') {
					quote := s[j]
					j++
					start = j
					for j < len(s) && s[j] != quote {
						j++
					}
					value = s[start:j]
					if j < len(s) {
						j++
					}
				} else {
					start = j
					for j < len(s) && !unicode.IsSpace(rune(s[j])) && s[j] != '>' {
						j++
					}
					value = s[start:j]
				}
			}
			if _, exists := attrs[key]; !exists {
				attrs[key] = html.UnescapeString(value)
			}
		}
		if j >= len(s) {
			return
		}
		if visit != nil {
			visit(tag, attrs)
		}
		pos = j + 1
		if tag == "script" || tag == "style" || tag == "textarea" || tag == "title" || tag == "template" || tag == "iframe" || tag == "xmp" || tag == "noembed" || tag == "noframes" {
			closing := "</" + tag
			contentStart := pos
			for {
				end := strings.Index(lower[pos:], closing)
				if end < 0 {
					return
				}
				pos += end
				next := pos + len(closing)
				if next == len(s) || s[next] == '>' || s[next] == '/' || unicode.IsSpace(rune(s[next])) {
					break
				}
				pos = next
			}
			if tag == "script" && script != nil {
				script(attrs, s[contentStart:pos])
			}
		}
	}
}

func isName(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-'
}
