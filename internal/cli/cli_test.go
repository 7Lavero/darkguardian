package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/7Lavero/darkguardian/internal/chaos"
	"github.com/7Lavero/darkguardian/internal/config"
	"github.com/7Lavero/darkguardian/internal/runner"
	"github.com/7Lavero/darkguardian/internal/trace"
)

func TestCLIHelperProcess(t *testing.T) {
	if os.Getenv("DG_CLI_HELPER") != "1" {
		return
	}
	if ms, err := strconv.Atoi(os.Getenv("DG_CLI_HELPER_SLEEP_MS")); err == nil && ms > 0 {
		time.Sleep(time.Duration(ms) * time.Millisecond)
	}
	code, _ := strconv.Atoi(os.Getenv("DG_CLI_HELPER_EXIT"))
	os.Exit(code)
}

func withTempCWD(t *testing.T) string {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	return dir
}

func TestInitCommand(t *testing.T) {
	dir := withTempCWD(t)
	root := NewRootCmd(&App{})
	root.SetArgs([]string{"init"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, config.DefaultFileName))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != config.Template {
		t.Fatal("init did not write the expected template")
	}
	second := NewRootCmd(&App{})
	second.SetArgs([]string{"init"})
	if err := second.Execute(); err == nil {
		t.Fatal("expected an error when the config already exists")
	}
	forced := NewRootCmd(&App{})
	forced.SetArgs([]string{"init", "--force"})
	if err := forced.Execute(); err != nil {
		t.Fatal(err)
	}
}

func TestRunSavesTraceOnFailure(t *testing.T) {
	withTempCWD(t)
	if err := os.WriteFile(config.DefaultFileName, []byte(config.Template), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DG_CLI_HELPER", "1")
	t.Setenv("DG_CLI_HELPER_EXIT", "7")

	app := &App{}
	root := NewRootCmd(app)
	argv := []string{os.Args[0], "-test.run=TestCLIHelperProcess"}
	root.SetArgs(append([]string{"run", "--seed", "7", "--"}, argv...))
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if app.ExitCode != 7 {
		t.Fatalf("exit code = %d, want 7", app.ExitCode)
	}
	tr, err := trace.Load(trace.DefaultOut)
	if err != nil {
		t.Fatal(err)
	}
	if tr.Seed != 7 || tr.ExitCode != 7 {
		t.Fatalf("trace seed/exit = %d/%d", tr.Seed, tr.ExitCode)
	}
	if !reflect.DeepEqual(tr.Command, argv) {
		t.Fatalf("trace command = %v, want %v", tr.Command, argv)
	}
}

func TestRunRecordsIncludeLocal(t *testing.T) {
	withTempCWD(t)
	if err := os.WriteFile(config.DefaultFileName, []byte(config.Template), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DG_CLI_HELPER", "1")
	t.Setenv("DG_CLI_HELPER_EXIT", "7")
	app := &App{}
	root := NewRootCmd(app)
	argv := []string{os.Args[0], "-test.run=TestCLIHelperProcess"}
	root.SetArgs(append([]string{"run", "--seed", "1", "--include-local", "--"}, argv...))
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	tr, err := trace.Load(trace.DefaultOut)
	if err != nil {
		t.Fatal(err)
	}
	if !tr.IncludeLocal {
		t.Fatal("trace should record include_local")
	}
}

func TestRunSucceedsWithoutTrace(t *testing.T) {
	withTempCWD(t)
	if err := os.WriteFile(config.DefaultFileName, []byte(config.Template), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DG_CLI_HELPER", "1")
	t.Setenv("DG_CLI_HELPER_EXIT", "0")
	app := &App{}
	root := NewRootCmd(app)
	root.SetArgs([]string{"run", "--seed", "1", "--", os.Args[0], "-test.run=TestCLIHelperProcess"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if app.ExitCode != 0 {
		t.Fatalf("exit code = %d, want 0", app.ExitCode)
	}
	if _, err := os.Stat(trace.DefaultOut); !os.IsNotExist(err) {
		t.Fatal("no trace should be written on success")
	}
}
func TestPrepareCARemovedOnCleanup(t *testing.T) {
	path, cleanup, err := prepareCA([]byte("-----BEGIN CERTIFICATE-----\nTEST\n-----END CERTIFICATE-----\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("CA file missing: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 && info.Mode().Perm() != 0o666 { // Windows may not enforce POSIX perms
		t.Fatalf("CA file perm = %v", info.Mode().Perm())
	}
	cleanup()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("CA file should be removed, stat err=%v", err)
	}
}
func assertNoCAFiles(t *testing.T, dir string) {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, "dg-ca-*.pem"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 0 {
		t.Fatalf("CA temp files left behind: %v", matches)
	}
}

func writeOldFile(t *testing.T, path string, now time.Time) {
	t.Helper()
	if err := os.WriteFile(path, []byte("test"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldTime := now.Add(-staleCAFileAge - time.Hour)
	if err := os.Chtimes(path, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
}

func deadOwnerPID(t *testing.T) int {
	t.Helper()
	for attempt := 0; attempt < 5; attempt++ {
		cmd := exec.Command(os.Args[0], "-test.run=TestCLIHelperProcess")
		cmd.Env = append(os.Environ(), "DG_CLI_HELPER=1", "DG_CLI_HELPER_EXIT=0")
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
		if pid := cmd.Process.Pid; !processAlive(pid) {
			return pid
		}
	}
	t.Skip("could not obtain a dead owner pid (pid reuse)")
	return 0
}

func TestCleanupStaleCAFiles(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	deadPID := deadOwnerPID(t)

	deadPath := filepath.Join(dir, fmt.Sprintf("dg-ca-%d-1.pem", deadPID))
	livePath := filepath.Join(dir, fmt.Sprintf("dg-ca-%d-2.pem", os.Getpid()))
	youngPath := filepath.Join(dir, fmt.Sprintf("dg-ca-%d-3.pem", deadPID))
	legacyPath := filepath.Join(dir, "dg-ca-123456789.pem")
	unrelatedPath := filepath.Join(dir, "unrelated.pem")
	for _, path := range []string{deadPath, livePath, youngPath, legacyPath, unrelatedPath} {
		if err := os.WriteFile(path, []byte("test"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	oldTime := now.Add(-staleCAFileAge - time.Hour)
	if err := os.Chtimes(legacyPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	writeOldFile(t, deadPath, now)
	writeOldFile(t, livePath, now)

	cleanupStaleCAFiles(dir, now)

	if _, err := os.Stat(deadPath); !os.IsNotExist(err) {
		t.Fatalf("dead-owner CA file should be removed, stat err=%v", err)
	}
	for _, path := range []string{livePath, youngPath, legacyPath, unrelatedPath} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("%s should be kept: %v", path, err)
		}
	}
}

func TestCleanupStaleCAFilesDoesNotFollowSymlink(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	target := filepath.Join(dir, "target.pem")
	writeOldFile(t, target, now)
	targetInfo, err := os.Lstat(target)
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, fmt.Sprintf("dg-ca-%d-1.pem", deadOwnerPID(t)))
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	cleanupStaleCAFiles(dir, now)
	info, err := os.Lstat(link)
	if err != nil {
		t.Fatalf("symlink should not be removed, lstat err=%v", err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("symlink should still be a symlink, mode=%v", info.Mode())
	}
	after, err := os.Lstat(target)
	if err != nil {
		t.Fatalf("symlink target should be untouched: %v", err)
	}
	if !after.ModTime().Equal(targetInfo.ModTime()) {
		t.Fatalf("symlink target mtime changed: got %v, want %v", after.ModTime(), targetInfo.ModTime())
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("symlink target should be readable: %v", err)
	}
	if string(data) != "test" {
		t.Fatalf("symlink target content = %q, want %q", data, "test")
	}
}

type noopDecider struct{}

func (noopDecider) Decide(chaos.Request) chaos.Decision {
	return chaos.Decision{Faults: []trace.AppliedFault{}}
}

func TestExecuteOnceRemovesCAOnCancel(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMP", tmp)
	t.Setenv("TEMP", tmp)
	t.Setenv("TMPDIR", tmp)
	t.Setenv("DG_CLI_HELPER", "1")
	t.Setenv("DG_CLI_HELPER_EXIT", "0")
	t.Setenv("DG_CLI_HELPER_SLEEP_MS", "30000")

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := executeOnce(ctx, execOptions{
			command: []string{os.Args[0], "-test.run=TestCLIHelperProcess"},
			decider: noopDecider{},
			seed:    1,
		})
		done <- err
	}()

	deadline := time.Now().Add(5 * time.Second)
	for {
		matches, err := filepath.Glob(filepath.Join(tmp, "dg-ca-*.pem"))
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		if len(matches) > 0 {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatal("CA temp file was not created")
		}
		time.Sleep(10 * time.Millisecond)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("executeOnce did not return after cancellation")
	}
	assertNoCAFiles(t, tmp)
}

func TestRunRemovesCATempOnSuccessAndFailure(t *testing.T) {
	cases := []struct {
		name string
		code string
	}{
		{name: "success", code: "0"},
		{name: "child-failure", code: "7"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			withTempCWD(t)
			if err := os.WriteFile(config.DefaultFileName, []byte(config.Template), 0o644); err != nil {
				t.Fatal(err)
			}
			tmp := t.TempDir()
			t.Setenv("TMP", tmp)
			t.Setenv("TEMP", tmp)
			t.Setenv("TMPDIR", tmp)
			t.Setenv("DG_CLI_HELPER", "1")
			t.Setenv("DG_CLI_HELPER_EXIT", tc.code)

			app := &App{}
			root := NewRootCmd(app)
			root.SetArgs([]string{"run", "--seed", "1", "--", os.Args[0], "-test.run=TestCLIHelperProcess"})
			if err := root.Execute(); err != nil {
				t.Fatal(err)
			}
			assertNoCAFiles(t, tmp)
		})
	}
}

func TestCleanupStaleCAFilesKeepsLiveOwner(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	path := filepath.Join(dir, fmt.Sprintf("dg-ca-%d-1.pem", os.Getpid()))
	writeOldFile(t, path, now)
	cleanupStaleCAFiles(dir, now)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("CA file owned by live process %d should be kept: %v", os.Getpid(), err)
	}
}

func TestExecuteOnceRemovesCAOnPanic(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMP", tmp)
	t.Setenv("TEMP", tmp)
	t.Setenv("TMPDIR", tmp)

	created := false
	runChild = func(context.Context, []string, []string, io.Writer, io.Writer) runner.Result {
		matches, err := filepath.Glob(filepath.Join(tmp, "dg-ca-*.pem"))
		if err != nil {
			panic(err)
		}
		created = len(matches) > 0
		panic("forced panic in run path")
	}
	t.Cleanup(func() { runChild = runner.Run })

	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic to propagate")
		}
		if !created {
			t.Fatal("CA file was not created before the panic")
		}
		assertNoCAFiles(t, tmp)
	}()

	_, _ = executeOnce(context.Background(), execOptions{
		command: []string{"does-not-run"},
		decider: noopDecider{},
		seed:    1,
	})
}
