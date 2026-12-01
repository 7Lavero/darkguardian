package config

import (
	"fmt"
	"net"
	"os"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	DefaultFileName = "darkguardian.yaml"
	Version         = 1
)

type Config struct {
	Version  int      `yaml:"version" json:"version"`
	Defaults Defaults `yaml:"defaults" json:"defaults"`
	Rules    []Rule   `yaml:"rules" json:"rules"`
}

type Defaults struct {
	Seed *int64 `yaml:"seed" json:"seed,omitempty"`
}

type Rule struct {
	Name      string  `yaml:"name" json:"name"`
	MatchHost string  `yaml:"match_host" json:"match_host"`
	MatchPath string  `yaml:"match_path" json:"match_path"`
	Faults    []Fault `yaml:"faults" json:"faults"`
}

type Fault struct {
	Type         string  `yaml:"type" json:"type"`
	Probability  float64 `yaml:"probability" json:"probability"`
	MinMS        int     `yaml:"min_ms,omitempty" json:"min_ms,omitempty"`
	MaxMS        int     `yaml:"max_ms,omitempty" json:"max_ms,omitempty"`
	StatusCodes  []int   `yaml:"status_codes,omitempty" json:"status_codes,omitempty"`
	CorruptRatio float64 `yaml:"corrupt_ratio,omitempty" json:"corrupt_ratio,omitempty"`
	Truncate     bool    `yaml:"truncate,omitempty" json:"truncate,omitempty"`
}

type CompiledRule struct {
	Rule    Rule
	Matcher Matcher
}

type Matcher struct {
	host *regexp.Regexp
	path *regexp.Regexp
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %q: %w", path, err)
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config %q: %w", path, err)
	}
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config %q: %w", path, err)
	}
	return &cfg, nil
}

func Parse(data []byte) (*Config, error) {
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}
	return &cfg, nil
}

func (c *Config) Validate() error {
	if c.Version != Version {
		return fmt.Errorf("unsupported version %d (expected %d)", c.Version, Version)
	}
	if len(c.Rules) == 0 {
		return fmt.Errorf("at least one rule is required")
	}
	for i := range c.Rules {
		r := &c.Rules[i]
		if r.Name == "" {
			r.Name = fmt.Sprintf("rule-%d", i+1)
		}
		if _, err := compilePattern(r.MatchHost, true); err != nil {
			return fmt.Errorf("rules[%d].match_host: %w", i, err)
		}
		if _, err := compilePattern(r.MatchPath, false); err != nil {
			return fmt.Errorf("rules[%d].match_path: %w", i, err)
		}
		if len(r.Faults) == 0 {
			return fmt.Errorf("rules[%d] (%s): at least one fault is required", i, r.Name)
		}
		for j, f := range r.Faults {
			if err := validateFault(f); err != nil {
				return fmt.Errorf("rules[%d] (%s).faults[%d]: %w", i, r.Name, j, err)
			}
		}
	}
	return nil
}

func validateFault(f Fault) error {
	if f.Probability < 0 || f.Probability > 1 {
		return fmt.Errorf("probability must be between 0 and 1, got %v", f.Probability)
	}
	switch f.Type {
	case "latency":
		if f.MinMS <= 0 {
			return fmt.Errorf("min_ms must be > 0")
		}
		if f.MaxMS < f.MinMS {
			return fmt.Errorf("max_ms (%d) must be >= min_ms (%d)", f.MaxMS, f.MinMS)
		}
	case "http_error":
		if len(f.StatusCodes) == 0 {
			return fmt.Errorf("status_codes must not be empty")
		}
		for _, code := range f.StatusCodes {
			if code < 400 || code > 599 {
				return fmt.Errorf("status code %d must be in [400, 599]", code)
			}
		}
	case "connection_reset":
	case "corrupt_body":
		if f.CorruptRatio < 0 || f.CorruptRatio > 1 {
			return fmt.Errorf("corrupt_ratio must be between 0 and 1, got %v", f.CorruptRatio)
		}
	default:
		return fmt.Errorf("unknown fault type %q (want latency, http_error, connection_reset or corrupt_body)", f.Type)
	}
	return nil
}

func Compile(cfg *Config) ([]CompiledRule, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	out := make([]CompiledRule, 0, len(cfg.Rules))
	for _, r := range cfg.Rules {
		host, err := compilePattern(r.MatchHost, true)
		if err != nil {
			return nil, err
		}
		path, err := compilePattern(r.MatchPath, false)
		if err != nil {
			return nil, err
		}
		out = append(out, CompiledRule{Rule: r, Matcher: Matcher{host: host, path: path}})
	}
	return out, nil
}

func (m Matcher) Match(host, path string) bool {
	return m.host.MatchString(NormalizeHost(host)) && m.path.MatchString(path)
}

func NormalizeHost(hostport string) string {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	return strings.ToLower(host)
}

func compilePattern(pattern string, caseInsensitive bool) (*regexp.Regexp, error) {
	expr := strings.TrimSpace(pattern)
	if expr == "" || expr == "*" {
		expr = ".*"
	} else if strings.HasPrefix(expr, "re:") {
		expr = strings.TrimPrefix(expr, "re:")
	} else {
		expr = strings.ReplaceAll(regexp.QuoteMeta(expr), `\*`, `.*`)
		expr = strings.ReplaceAll(expr, `\?`, `.`)
	}
	if caseInsensitive {
		expr = "(?i)" + expr
	}
	re, err := regexp.Compile("^" + expr + "$")
	if err != nil {
		return nil, fmt.Errorf("invalid pattern %q: %w", pattern, err)
	}
	return re, nil
}
