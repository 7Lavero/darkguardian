package cli

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/7Lavero/darkguardian/internal/chaos"
	"github.com/7Lavero/darkguardian/internal/proxy"
	"github.com/7Lavero/darkguardian/internal/runner"
	"github.com/7Lavero/darkguardian/internal/trace"
	"github.com/spf13/cobra"
)

var runChild = runner.Run

type App struct {
	ExitCode int
}

func NewRootCmd(app *App) *cobra.Command {
	root := &cobra.Command{
		Use:           "dg",
		Short:         "DarkGuardian - deterministic local chaos engineering",
		Long:          "Wrap any command with a deterministic HTTP/HTTPS chaos proxy, replay failures and shrink them.",
		Version:       Version(),
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetVersionTemplate(VersionString() + "\n")
	root.AddCommand(newInitCmd(), newRunCmd(app), newReplayCmd(app), newFuzzCmd(app), newVersionCmd())
	return root
}

type execOptions struct {
	command      []string
	decider      chaos.Decider
	seed         int64
	configPath   string
	includeLocal bool
	log          proxy.LogFunc
	stdout       io.Writer
	stderr       io.Writer
}

type execResult struct {
	Result runner.Result
	Trace  *trace.Trace
}

func executeOnce(ctx context.Context, opts execOptions) (execResult, error) {
	cleanupStaleCAFiles(os.TempDir(), time.Now())
	srv, err := proxy.Start(opts.decider, opts.log)
	if err != nil {
		return execResult{}, err
	}
	defer srv.Close()

	caPath, cleanup, err := prepareCA(srv.CAPEM())
	if err != nil {
		return execResult{}, err
	}
	defer cleanup()

	env := runner.ProxyEnv(os.Environ(), srv.ProxyURL(), caPath, opts.includeLocal)
	tr := trace.New(opts.seed, opts.command, opts.configPath, time.Now())
	tr.IncludeLocal = opts.includeLocal
	stdout, stderr := opts.stdout, opts.stderr
	if stdout == nil {
		stdout = os.Stdout
	}
	if stderr == nil {
		stderr = os.Stderr
	}
	res := runChild(ctx, opts.command, env, stdout, stderr)
	tr.ExitCode = res.ExitCode
	tr.Events = srv.Events()
	return execResult{Result: res, Trace: tr}, nil
}

func prepareCA(caPEM []byte) (string, func(), error) {
	f, err := os.CreateTemp("", fmt.Sprintf("dg-ca-%d-*.pem", os.Getpid()))
	if err != nil {
		return "", nil, fmt.Errorf("create CA file: %w", err)
	}
	name := f.Name()
	cleanup := func() { _ = os.Remove(name) }
	data := append([]byte(nil), caPEM...)
	for _, key := range []string{"SSL_CERT_FILE", "REQUESTS_CA_BUNDLE", "CURL_CA_BUNDLE", "NODE_EXTRA_CA_CERTS", "GIT_SSL_CAINFO"} {
		if path := os.Getenv(key); path != "" {
			if existing, err := os.ReadFile(path); err == nil {
				data = append(data, '\n')
				data = append(data, existing...)
			}
		}
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		cleanup()
		return "", nil, fmt.Errorf("write CA file: %w", err)
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		cleanup()
		return "", nil, fmt.Errorf("chmod CA file: %w", err)
	}
	if err := f.Close(); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("close CA file: %w", err)
	}
	return name, cleanup, nil
}

const staleCAFileAge = 24 * time.Hour

var caOwnerPattern = regexp.MustCompile(`^dg-ca-([0-9]+)-[0-9]+\.pem$`)

func cleanupStaleCAFiles(dir string, now time.Time) {
	matches, err := filepath.Glob(filepath.Join(dir, "dg-ca-*.pem"))
	if err != nil {
		return
	}
	cutoff := now.Add(-staleCAFileAge)
	for _, path := range matches {
		owner, ok := caFileOwner(filepath.Base(path))
		if !ok || processAlive(owner) {
			continue
		}
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || !info.ModTime().Before(cutoff) {
			continue
		}
		_ = os.Remove(path)
	}
}

func caFileOwner(name string) (int, bool) {
	m := caOwnerPattern.FindStringSubmatch(name)
	if m == nil {
		return 0, false
	}
	pid, err := strconv.Atoi(m[1])
	if err != nil || pid <= 0 {
		return 0, false
	}
	return pid, true
}

func randomSeed() (int64, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0, fmt.Errorf("generate seed: %w", err)
	}
	return int64(binary.LittleEndian.Uint64(b[:])), nil
}

func saveFailure(t *trace.Trace, path string) error {
	if err := trace.Save(path, t); err != nil {
		return err
	}
	fmt.Printf("[DG] trace saved to %s\n", path)
	fmt.Printf("[DG] replay with: dg replay %s\n", shellQuote(path))
	return nil
}

func shellQuote(s string) string {
	if s == "" || strings.ContainsAny(s, " \t\n\"'") {
		return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
	}
	return s
}

func printWarnings(warnings []string) {
	for _, w := range warnings {
		fmt.Println("[DG] warning:", w)
	}
}
