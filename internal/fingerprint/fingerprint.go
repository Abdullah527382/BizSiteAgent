package fingerprint

import (
	"strings"

	"github.com/Abdullah527382/BizSiteAgent/internal/discovery"
	"github.com/Abdullah527382/BizSiteAgent/internal/model"
)

type Detector interface {
	Detect(discovery.Candidate) []model.Technology
}

type HTMLDetector struct{}

func (HTMLDetector) Detect(candidate discovery.Candidate) []model.Technology {
	page := strings.ToLower(candidate.HTML)
	host := strings.ToLower(candidate.URL)
	var technologies []model.Technology
	add := func(name, evidence string, confidence int) {
		if confidence < 1 {
			return
		}
		level := "low"
		if confidence >= 2 {
			level = "medium"
		}
		if confidence >= 3 {
			level = "high"
		}
		technologies = append(technologies, model.Technology{
			Name: name, Confidence: level, Evidence: evidence,
		})
	}
	contains := func(needles ...string) int {
		found := 0
		for _, needle := range needles {
			if strings.Contains(page, needle) || strings.Contains(host, needle) {
				found++
			}
		}
		return found
	}
	if n := contains("wixsite.com", "wixstatic.com", "wix.com"); n > 0 {
		add("Wix", "Wix platform domain or asset reference in the public URL/HTML", n)
	}
	if n := contains("base44.com", "generator\" content=\"base44", "base44"); n > 0 {
		add("Base44", "Base44 platform domain or generator reference in the public URL/HTML", n)
	}
	if n := contains("wp-content", "wp-includes", "wordpress"); n > 0 {
		add("WordPress", "WordPress path or generator reference in HTML", n)
	}
	if n := contains("elementor"); n > 0 {
		add("Elementor", "Elementor widget reference in HTML", n)
	}
	if n := contains("dudamobile.com", "duda.co", "data-duda-site"); n > 0 {
		add("Duda", "Duda domain or site marker in the public URL/HTML", n)
	}
	if strings.Contains(host, "vercel.app") || strings.Contains(page, "vercel.app") {
		add("Vercel", "Vercel public subdomain reference", 2)
	}
	if strings.Contains(page, "oraclecloud.com") || strings.Contains(page, "oraclecloud") {
		add("Oracle Cloud reference", "Oracle Cloud domain reference in public HTML; hosting is not verified", 1)
	}
	if n := contains("calendly.com", "acuityscheduling.com", "squareup.com/appointments", "reservation-widget"); n > 0 {
		add("Booking widget", "Embedded third-party booking widget reference in HTML", n)
	}
	if n := contains("accessibe", "userway", "equalweb"); n > 0 {
		add("Accessibility widget", "Embedded third-party accessibility widget reference in HTML", n)
	}
	return technologies
}
