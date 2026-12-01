package runner

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestHelperProcess(t *testing.T) {
	if os.Getenv("DG_RUNNER_HELPER") != "1" {
		return
	}
	fmt.Fprintln(os.Stdout, "helper-out:"+os.Getenv("DG_RUNNER_OUT"))
	fmt.Fprintln(os.Stderr, "helper-err")
	code, _ := strconv.Atoi(os.Getenv("DG_RUNNER_EXIT"))
	os.Exit(code)
}

func helperArgv() []string {
	return []string{os.Args[0], "-test.run=TestHelperProcess"}
}

func helperEnv(t *testing.T, code int) []string {
	t.Setenv("DG_RUNNER_HELPER", "1")
	t.Setenv("DG_RUNNER_OUT", "hello")
	t.Setenv("DG_RUNNER_EXIT", strconv.Itoa(code))
	return ProxyEnv(os.Environ(), "http://127.0.0.1:18321", "")
}

func TestRunCapturesOutputAndExitCode(t *testing.T) {
	var stdout, stderr bytes.Buffer
	res := Run(context.Background(), helperArgv(), helperEnv(t, 7), &stdout, &stderr)
	if res.StartErr != nil {
		t.Fatal(res.StartErr)
	}
	if res.ExitCode != 7 {
		t.Fatalf("exit code = %d, want 7", res.ExitCode)
	}
	if !strings.Contains(stdout.String(), "helper-out:hello") {
		t.Errorf("stdout = %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "helper-err") {
		t.Errorf("stderr = %q", stderr.String())
	}
}

func TestRunSuccess(t *testing.T) {
	res := Run(context.Background(), helperArgv(), helperEnv(t, 0), nil, nil)
	if res.ExitCode != 0 || res.Err != nil {
		t.Fatalf("result = %+v", res)
	}
}

func TestProxyEnvInjection(t *testing.T) {
	env := ProxyEnv([]string{"PATH=/bin", "NO_PROXY=example.com", "no_proxy=other.com", "HTTPS_PROXY=http://old", "KEEP=yes"}, "http://127.0.0.1:9999", "/tmp/ca.pem")
	got := map[string]string{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		got[k] = v
	}
	for _, key := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy"} {
		if got[key] != "http://127.0.0.1:9999" {
			t.Errorf("%s = %q", key, got[key])
		}
	}
	if !strings.Contains(got["NO_PROXY"], "example.com") || !strings.Contains(got["NO_PROXY"], "localhost") {
		t.Errorf("NO_PROXY = %q", got["NO_PROXY"])
	}
	if got["SSL_CERT_FILE"] != "/tmp/ca.pem" || got["NODE_EXTRA_CA_CERTS"] != "/tmp/ca.pem" {
		t.Errorf("CA variables missing: %+v", got)
	}
	if got["KEEP"] != "yes" || got["PATH"] != "/bin" {
		t.Errorf("unrelated variables lost: %+v", got)
	}
}

func TestRunEmptyCommand(t *testing.T) {
	res := Run(context.Background(), nil, nil, nil, nil)
	if res.ExitCode != 1 || res.StartErr == nil {
		t.Fatalf("result = %+v", res)
	}
}
