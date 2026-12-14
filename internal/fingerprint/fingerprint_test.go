package fingerprint

import (
	"testing"

	"github.com/Abdullah527382/BizSiteAgent/internal/discovery"
)

func TestDetectPlatformsAndWidgets(t *testing.T) {
	candidate := discovery.Candidate{
		URL:  "https://shop.wixsite.com/home",
		HTML: `<meta name="generator" content="WordPress"><div class="elementor-widget"></div><script src="https://userway.org/widget.js"></script>`,
	}
	got := HTMLDetector{}.Detect(candidate)
	found := make(map[string]bool)
	for _, technology := range got {
		found[technology.Name] = true
		if technology.Evidence == "" || technology.Confidence == "" {
			t.Errorf("incomplete technology record: %+v", technology)
		}
	}
	for _, name := range []string{"Wix", "WordPress", "Elementor", "Accessibility widget"} {
		if !found[name] {
			t.Errorf("missing detection %q in %#v", name, got)
		}
	}
}
