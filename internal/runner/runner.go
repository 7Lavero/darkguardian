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

func ProxyEnv(base []string, proxyURL, caPath string) []string {
	overrides := map[string]string{
		"http_proxy":          proxyURL,
		"https_proxy":         proxyURL,
		"all_proxy":           proxyURL,
		"ssl_cert_file":       caPath,
		"requests_ca_bundle":  caPath,
		"curl_ca_bundle":      caPath,
		"node_extra_ca_certs": caPath,
		"git_ssl_cainfo":      caPath,
	}
	noProxy := ""
	out := make([]string, 0, len(base)+len(overrides)+2)
	for _, kv := range base {
		key, value, ok := strings.Cut(kv, "=")
		if !ok {
			out = append(out, kv)
			continue
		}
		lower := strings.ToLower(key)
		if lower == "no_proxy" {
			if noProxy == "" {
				noProxy = value
			} else {
				noProxy += "," + value
			}
			continue
		}
		if _, overridden := overrides[lower]; overridden {
			continue
		}
		out = append(out, kv)
	}
	for key, value := range overrides {
		out = append(out, upperKey(key)+"="+value, key+"="+value)
	}
	parts := []string{}
	if noProxy != "" {
		parts = append(parts, noProxy)
	}
	parts = append(parts, "localhost", "127.0.0.1", "::1")
	joined := strings.Join(parts, ",")
	out = append(out, "NO_PROXY="+joined, "no_proxy="+joined)
	return out
}

func upperKey(key string) string {
	return strings.ToUpper(key)
}
