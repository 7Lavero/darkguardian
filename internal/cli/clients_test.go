package cli

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"

	"github.com/7Lavero/darkguardian/internal/chaos"
	"github.com/7Lavero/darkguardian/internal/config"
)

const pythonClient = `import sys, urllib.error, urllib.request
try:
    r = urllib.request.urlopen(sys.argv[1], timeout=10)
    print(r.status)
    print(r.read().decode())
except urllib.error.HTTPError as e:
    print(e.code)
    print(e.read().decode())
`

const nodeClient = `const url = process.argv[process.argv.length - 1];
fetch(url).then(async (r) => {
  console.log(r.status);
  console.log(await r.text());
}).catch((e) => {
  console.error(e);
  process.exit(1);
});
`

func requirePython3(t *testing.T) {
	t.Helper()
	path, err := exec.LookPath("python")
	if err != nil {
		t.Skip("python is not installed")
	}
	if err := exec.Command(path, "-c", "import sys; raise SystemExit(sys.version_info[0] != 3)").Run(); err != nil {
		t.Skip("python is not Python 3")
	}
}

func requireNodeEnvProxy(t *testing.T) {
	t.Helper()
	path, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	out, err := exec.Command(path, "--version").Output()
	if err != nil {
		t.Skipf("node --version failed: %v", err)
	}
	version := strings.TrimSpace(string(out))
	var major, minor int
	if _, err := fmt.Sscanf(version, "v%d.%d", &major, &minor); err != nil {
		t.Skipf("could not parse node version %q", version)
	}
	if (major == 22 && minor >= 21) || major >= 24 {
		return
	}
	t.Skipf("node %s does not honor NODE_USE_ENV_PROXY for fetch (requires 22.21+ or 24+)", version)
}

func runClient(t *testing.T, cfg *config.Config, argv []string, target string) (string, string) {
	t.Helper()
	path, err := exec.LookPath(argv[0])
	if err != nil {
		t.Skipf("%s is not installed", argv[0])
	}
	decider, err := chaos.NewRandom(cfg, 1)
	if err != nil {
		t.Fatal(err)
	}
	command := append([]string{path}, argv[1:]...)
	command = append(command, target)
	var stdout, stderr bytes.Buffer
	res, err := executeOnce(context.Background(), execOptions{
		command:      command,
		decider:      decider,
		seed:         1,
		includeLocal: true,
		stdout:       &stdout,
		stderr:       &stderr,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Result.StartErr != nil {
		t.Fatal(res.Result.StartErr)
	}
	if res.Result.ExitCode != 0 {
		t.Fatalf("exit=%d stdout=%q stderr=%q", res.Result.ExitCode, stdout.String(), stderr.String())
	}
	return stdout.String(), stderr.String()
}

func TestRealClientsUseProxyEnv(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "upstream")
	}))
	defer upstream.Close()

	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")

	cfg := &config.Config{Version: 1, Rules: []config.Rule{{
		Name: "all", MatchHost: "*", MatchPath: "*",
		Faults: []config.Fault{{Type: "http_error", Probability: 1, StatusCodes: []int{503}}},
	}}}
	clients := []struct {
		name string
		argv []string
	}{
		{name: "curl", argv: []string{"curl", "-sS"}},
		{name: "python-urllib", argv: []string{"python", "-c", pythonClient}},
		{name: "node-fetch", argv: []string{"node", "-e", nodeClient}},
	}
	for _, client := range clients {
		t.Run(client.name, func(t *testing.T) {
			switch client.name {
			case "python-urllib":
				requirePython3(t)
			case "node-fetch":
				requireNodeEnvProxy(t)
			}
			stdout, stderr := runClient(t, cfg, client.argv, upstream.URL+"/phase-c")
			if !strings.Contains(stdout+stderr, "injected by darkguardian") {
				t.Fatalf("client did not use the proxy: stdout=%q stderr=%q", stdout, stderr)
			}
		})
	}
}

func TestRealClientsHTTPSUseCAEnv(t *testing.T) {
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")

	cfg := &config.Config{Version: 1, Rules: []config.Rule{{
		Name: "all", MatchHost: "*", MatchPath: "*",
		Faults: []config.Fault{{Type: "http_error", Probability: 1, StatusCodes: []int{503}}},
	}}}
	clients := []struct {
		name string
		argv []string
	}{
		{name: "python-urllib", argv: []string{"python", "-c", pythonClient}},
		{name: "node-fetch", argv: []string{"node", "-e", nodeClient}},
	}
	for _, client := range clients {
		t.Run(client.name, func(t *testing.T) {
			switch client.name {
			case "python-urllib":
				requirePython3(t)
			case "node-fetch":
				requireNodeEnvProxy(t)
			}
			stdout, stderr := runClient(t, cfg, client.argv, "https://example.invalid/phase-c")
			if !strings.Contains(stdout+stderr, "injected by darkguardian") {
				t.Fatalf("client did not use the proxy: stdout=%q stderr=%q", stdout, stderr)
			}
		})
	}

	t.Run("curl-openssl", func(t *testing.T) {
		path, err := exec.LookPath("curl")
		if err != nil {
			t.Skip("curl is not installed")
		}
		version, err := exec.Command(path, "--version").Output()
		if err != nil || !strings.Contains(string(version), "OpenSSL") {
			t.Skip("curl does not use OpenSSL; Schannel ignores CA bundle environment variables")
		}
		stdout, stderr := runClient(t, cfg, []string{"curl", "-sS"}, "https://example.invalid/phase-c")
		if !strings.Contains(stdout+stderr, "injected by darkguardian") {
			t.Fatalf("client did not use the proxy: stdout=%q stderr=%q", stdout, stderr)
		}
	})
}
