package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

type Result struct {
	ExitCode int
	Err      error
	StartErr error
}

func Run(ctx context.Context, argv []string, env []string, stdout, stderr io.Writer) Result {
	if len(argv) == 0 {
		err := fmt.Errorf("empty command")
		return Result{ExitCode: 1, Err: err, StartErr: err}
	}
	if stdout == nil {
		stdout = os.Stdout
	}
	if stderr == nil {
		stderr = os.Stderr
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = env
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		startErr := fmt.Errorf("start %q: %w", argv[0], err)
		return Result{ExitCode: 1, Err: startErr, StartErr: startErr}
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	select {
	case err := <-done:
		return fromError(err)
	case <-ctx.Done():
		_ = cmd.Process.Signal(os.Interrupt)
		select {
		case err := <-done:
			return fromError(err)
		case <-time.After(2 * time.Second):
			_ = cmd.Process.Kill()
			return fromError(<-done)
		}
	}
}

func fromError(err error) Result {
	if err == nil {
		return Result{ExitCode: 0}
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return Result{ExitCode: exitErr.ExitCode(), Err: err}
	}
	return Result{ExitCode: 1, Err: err}
}

type envOverride struct {
	key   string
	value string
}

func ProxyEnv(base []string, proxyURL, caPath string, includeLocal bool) []string {
	overrides := []envOverride{
		{key: "http_proxy", value: proxyURL},
		{key: "https_proxy", value: proxyURL},
		{key: "all_proxy", value: proxyURL},
		{key: "ssl_cert_file", value: caPath},
		{key: "requests_ca_bundle", value: caPath},
		{key: "curl_ca_bundle", value: caPath},
		{key: "node_extra_ca_certs", value: caPath},
		{key: "node_use_env_proxy", value: "1"},
		{key: "git_ssl_cainfo", value: caPath},
	}
	overrideKeys := map[string]bool{}
	for _, o := range overrides {
		overrideKeys[o.key] = true
	}

	parts := []string{}
	seen := map[string]bool{}
	appendPart := func(value string) {
		for _, part := range strings.Split(value, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			key := strings.ToLower(part)
			if seen[key] {
				continue
			}
			seen[key] = true
			parts = append(parts, part)
		}
	}

	out := make([]string, 0, len(base)+len(overrides)*2+2)
	for _, kv := range base {
		key, value, ok := strings.Cut(kv, "=")
		if !ok {
			out = append(out, kv)
			continue
		}
		lower := strings.ToLower(key)
		if lower == "no_proxy" {
			appendPart(value)
			continue
		}
		if overrideKeys[lower] {
			continue
		}
		out = append(out, kv)
	}
	if !includeLocal {
		appendPart("localhost,127.0.0.1,::1")
	}
	for _, o := range overrides {
		out = append(out, upperKey(o.key)+"="+o.value, o.key+"="+o.value)
	}
	joined := strings.Join(parts, ",")
	out = append(out, "NO_PROXY="+joined, "no_proxy="+joined)
	return out
}

func upperKey(key string) string {
	return strings.ToUpper(key)
}
