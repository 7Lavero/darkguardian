package config

const Template = `# DarkGuardian configuration — https://github.com/7Lavero/darkguardian
# Documentation: dg --help, or the README.md
version: 1

defaults:
  # Uncomment to make every run deterministic by default.
  # CLI flag --seed always takes precedence.
  # seed: 42

rules:
  - name: "api-instability"
    # "*" matches everything. Simple wildcards (* and ?) are supported.
    # Prefix with "re:" for a Go regular expression, e.g. "re:.*\.example\.com"
    match_host: "*"
    match_path: "*"
    faults:
      - type: "latency"
        probability: 0.15
        min_ms: 200
        max_ms: 1500

      - type: "http_error"
        probability: 0.10
        status_codes: [503, 429]

      - type: "connection_reset"
        probability: 0.05

      - type: "corrupt_body"
        probability: 0.05
        # Fraction of response bytes flipped (default 0.02); truncate cuts the body.
        corrupt_ratio: 0.02
        truncate: false
`
