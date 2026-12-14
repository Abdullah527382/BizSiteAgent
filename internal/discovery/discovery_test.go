package discovery

import (
	"context"
	"testing"
)

func TestValidatePublicURL(t *testing.T) {
	for _, test := range []struct {
		raw  string
		want bool
	}{
		{"https://business.example", true},
		{"https://8.8.8.8/", true},
		{"http://127.0.0.1/admin", false},
		{"http://[::1]/", false},
		{"http://[::ffff:127.0.0.1]/", false},
		{"http://100.64.0.1/", false},
		{"http://169.254.169.254/latest/meta-data", false},
		{"http://192.0.2.1/", false},
		{"http://[2001:db8::1]/", false},
		{"http://localhost/", false},
		{"http://service.local/", false},
		{"file:///etc/passwd", false},
		{"******business.example", false},
		{"/relative/path", false},
	} {
		t.Run(test.raw, func(t *testing.T) {
			err := ValidatePublicURL(test.raw)
			if (err == nil) != test.want {
				t.Fatalf("ValidatePublicURL(%q) error = %v, want valid=%v", test.raw, err, test.want)
			}
		})
	}
}

func TestFixtureProviderReturnsCandidates(t *testing.T) {
	provider, err := NewFixtureProvider()
	if err != nil {
		t.Fatal(err)
	}
	candidates, err := provider.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) < 5 {
		t.Fatalf("got %d candidates, want fixture businesses", len(candidates))
	}
	if candidates[0].HTML == "" {
		t.Fatal("fixture HTML is missing")
	}
}

func TestFixtureProviderFiltersByConfiguredLocationAndQuery(t *testing.T) {
	provider, err := NewFixtureProviderFor([]string{"Blacktown"}, []string{"cafe website"})
	if err != nil {
		t.Fatal(err)
	}
	candidates, err := provider.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 || candidates[0].Name != "Blacktown Corner Cafe" {
		t.Fatalf("unexpected filtered candidates: %+v", candidates)
	}
}
