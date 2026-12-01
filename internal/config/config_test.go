package config

import (
	"strings"
	"testing"
)

func TestTemplateIsValid(t *testing.T) {
	cfg, err := Parse([]byte(Template))
	if err != nil {
		t.Fatalf("template is invalid: %v", err)
	}
	if cfg.Version != Version {
		t.Fatalf("version = %d, want %d", cfg.Version, Version)
	}
	if len(cfg.Rules) != 1 || len(cfg.Rules[0].Faults) != 4 {
		t.Fatalf("unexpected template rules: %+v", cfg.Rules)
	}
	if cfg.Defaults.Seed != nil {
		t.Fatalf("template should not force a seed")
	}
}

func TestValidateErrors(t *testing.T) {
	valid := func() *Config {
		return &Config{Version: 1, Rules: []Rule{{Name: "r", MatchHost: "*", MatchPath: "*", Faults: []Fault{{Type: "latency", Probability: 0.5, MinMS: 10, MaxMS: 20}}}}}
	}
	tests := []struct {
		name string
		edit func(*Config)
	}{
		{"version", func(c *Config) { c.Version = 2 }},
		{"no rules", func(c *Config) { c.Rules = nil }},
		{"bad host pattern", func(c *Config) { c.Rules[0].MatchHost = "re:[" }},
		{"bad path pattern", func(c *Config) { c.Rules[0].MatchPath = "re:(" }},
		{"no faults", func(c *Config) { c.Rules[0].Faults = nil }},
		{"probability", func(c *Config) { c.Rules[0].Faults[0].Probability = 1.2 }},
		{"min_ms", func(c *Config) { c.Rules[0].Faults[0].MinMS = 0 }},
		{"max_ms", func(c *Config) { c.Rules[0].Faults[0].MaxMS = 1 }},
		{"status codes", func(c *Config) { c.Rules[0].Faults = []Fault{{Type: "http_error", Probability: 1}} }},
		{"invalid status", func(c *Config) {
			c.Rules[0].Faults = []Fault{{Type: "http_error", Probability: 1, StatusCodes: []int{200}}}
		}},
		{"unknown fault", func(c *Config) { c.Rules[0].Faults = []Fault{{Type: "boom", Probability: 1}} }},
		{"corrupt ratio", func(c *Config) {
			c.Rules[0].Faults = []Fault{{Type: "corrupt_body", Probability: 1, CorruptRatio: 2}}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := valid()
			tt.edit(cfg)
			if err := cfg.Validate(); err == nil {
				t.Fatalf("expected validation error for %s", tt.name)
			}
		})
	}
}

func TestMatchers(t *testing.T) {
	faults := []Fault{{Type: "latency", Probability: 1, MinMS: 1, MaxMS: 1}}
	compiled, err := Compile(&Config{Version: 1, Rules: []Rule{
		{Name: "all", MatchHost: "*", MatchPath: "*", Faults: faults},
		{Name: "sub", MatchHost: "*.example.com", MatchPath: "/v1/*", Faults: faults},
		{Name: "regex", MatchHost: `re:.*\.example\.com`, MatchPath: "re:/v[12]/.*", Faults: faults},
	}})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name       string
		host, path string
		want       []bool
	}{
		{"any", "api.other.org:443", "/whatever", []bool{true, false, false}},
		{"glob", "API.example.com:8443", "/v1/users", []bool{true, true, true}},
		{"glob wrong path", "api.example.com", "/v2/users", []bool{true, false, true}},
		{"regex", "api.example.com", "/v2/users", []bool{true, false, true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for i, rule := range compiled {
				got := rule.Matcher.Match(tt.host, tt.path)
				if got != tt.want[i] {
					t.Errorf("rule %s (%s) = %v, want %v", rule.Rule.Name, tt.host, got, tt.want[i])
				}
			}
		})
	}
}

func TestNormalizeHost(t *testing.T) {
	for in, want := range map[string]string{
		"API.Example.COM:443": "api.example.com",
		"[::1]:8080":          "::1",
		"example.com":         "example.com",
	} {
		if got := NormalizeHost(in); got != want {
			t.Errorf("NormalizeHost(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTemplateContainsDefaultFaults(t *testing.T) {
	for _, needle := range []string{"type: \"latency\"", "type: \"http_error\"", "type: \"connection_reset\"", "type: \"corrupt_body\"", "status_codes: [503, 429]"} {
		if !strings.Contains(Template, needle) {
			t.Errorf("template missing %q", needle)
		}
	}
}
