package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// clauBin and fakeClaudeDir are built once in TestMain and shared read-only
// across every test in this file, instead of each test shelling out to `go
// build` for its own private copy.
var (
	clauBin       string
	fakeClaudeDir string
)

func TestMain(m *testing.M) {
	os.Exit(runIntegrationTests(m))
}

// runIntegrationTests builds clau and the fake agent (see
// testdata/fakeclaude) once into a shared temp dir, then runs the test
// suite. The fake is built as `claude` and copied to `codex`, `agy` and
// `fakeagent`, the commands the tests' tools run. It's a separate
// function from TestMain so the `defer os.RemoveAll` actually runs:
// os.Exit skips deferred calls, so TestMain itself must not defer
// anything.
func runIntegrationTests(m *testing.M) int {
	dir, err := os.MkdirTemp("", "clau-integration")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(dir)

	exe := ""
	if runtime.GOOS == "windows" {
		exe = ".exe"
	}
	clauBin = filepath.Join(dir, "clau"+exe)
	fakeClaudeDir = dir

	if out, err := exec.Command("go", "build", "-o", clauBin, ".").CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build clau: %v\n%s", err, out)
		return 1
	}
	fake := filepath.Join(fakeClaudeDir, "claude"+exe)
	if out, err := exec.Command("go", "build", "-o", fake, "./testdata/fakeclaude").CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build fake claude: %v\n%s", err, out)
		return 1
	}
	data, err := os.ReadFile(fake)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	for _, name := range []string{"codex", "agy", "fakeagent"} {
		if err := os.WriteFile(filepath.Join(fakeClaudeDir, name+exe), data, 0o755); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}

	return m.Run()
}

// buildClau returns the path to the clau binary built once in TestMain.
// It keeps the `bin := buildClau(t)` call sites in every test below intact.
func buildClau(t *testing.T) string {
	t.Helper()
	return clauBin
}

type recorded struct {
	bin  string // the name the fake agent ran as, e.g. "codex"
	argv []string
	env  map[string]string
}

// parseRecorded reads the fake agent's output file (see
// testdata/fakeclaude). The zero recorded, with an empty env, means it
// never ran.
func parseRecorded(outFile string) (recorded, bool) {
	rec := recorded{env: map[string]string{}}
	data, err := os.ReadFile(outFile)
	if err != nil {
		return rec, false
	}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		fields := strings.Split(line, "\t")
		switch fields[0] {
		case "BIN":
			rec.bin = fields[1]
		case "ARGV":
			rec.argv = fields[1:]
		case "ENV":
			k, v, _ := strings.Cut(fields[1], "=")
			rec.env[k] = v
		}
	}
	return rec, true
}

// shortcutCmd sets up a run of bin invoked as invokeAs ("" or "clau" runs
// bin itself; any other name is a symlink to it, skipped on Windows), with
// configTOML as the global config and the fake agents on PATH. It returns
// the command and the file the fake agent writes.
func shortcutCmd(t *testing.T, bin, invokeAs, configTOML string, args ...string) (*exec.Cmd, string) {
	t.Helper()
	dir := t.TempDir()
	outFile := filepath.Join(dir, "out.txt")
	cfgFile := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(cfgFile, []byte(configTOML), 0o644); err != nil {
		t.Fatal(err)
	}
	target := bin
	if invokeAs != "" && invokeAs != "clau" {
		if runtime.GOOS == "windows" {
			t.Skip("argv[0] symlink dispatch not exercised on windows")
		}
		target = filepath.Join(dir, invokeAs)
		if err := os.Symlink(bin, target); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(target, args...)
	cmd.Env = append(os.Environ(),
		// The fake agents live in the shared dir built once by TestMain,
		// not in this test's own per-run dir.
		"PATH="+fakeClaudeDir+string(os.PathListSeparator)+os.Getenv("PATH"),
		"CLAU_TEST_OUT="+outFile,
		"CLAU_CONFIG="+cfgFile,
		"CLAU_NO_PROJECT=1",
	)
	return cmd, outFile
}

func runShortcut(t *testing.T, bin, invokeAs, configTOML string, args ...string) recorded {
	t.Helper()
	cmd, outFile := shortcutCmd(t, bin, invokeAs, configTOML, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run %s %v: %v\n%s", cmd.Path, args, err, out)
	}
	rec, ran := parseRecorded(outFile)
	if !ran {
		t.Fatalf("fake agent never ran\n%s", out)
	}
	return rec
}

// runShortcutFails is runShortcut for a run that must fail: it returns
// the combined output, and fails the test on exit 0 or if an agent ran.
func runShortcutFails(t *testing.T, bin, invokeAs, configTOML string, args ...string) string {
	t.Helper()
	cmd, outFile := shortcutCmd(t, bin, invokeAs, configTOML, args...)
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("run %s %v: want failure, got exit 0\n%s", cmd.Path, args, out)
	}
	if rec, ran := parseRecorded(outFile); ran {
		t.Errorf("run %s %v failed, but %s ran: %+v", cmd.Path, args, rec.bin, rec)
	}
	return string(out)
}

const integrationConfig = `
[profiles.rev]
model = "opus"
effort = "high"
flags = ["--append-system-prompt", "Review code."]

[profiles.work]
env = { ANTHROPIC_BASE_URL = "https://gw.example" }
`

func TestIntegrationArgStyle(t *testing.T) {
	bin := buildClau(t)
	rec := runShortcut(t, bin, "clau", integrationConfig, "o5", "hello")
	want := "--model\topus\t--effort\tmax\thello"
	if got := strings.Join(rec.argv, "\t"); got != want {
		t.Errorf("argv = %q, want %q", got, want)
	}
}

func TestIntegrationSymlinkStyle(t *testing.T) {
	bin := buildClau(t)
	rec := runShortcut(t, bin, "cs3", integrationConfig, "hi")
	want := "--model\tsonnet\t--effort\thigh\thi"
	if got := strings.Join(rec.argv, "\t"); got != want {
		t.Errorf("argv = %q, want %q", got, want)
	}
}

func TestIntegrationUserModelFlagWins(t *testing.T) {
	bin := buildClau(t)
	rec := runShortcut(t, bin, "co5", integrationConfig, "--model", "sonnet", "hi")
	if got := strings.Join(rec.argv, "\t"); got != "--effort\tmax\t--model\tsonnet\thi" {
		t.Errorf("argv = %q", got)
	}
}

func TestIntegrationDigitOnly(t *testing.T) {
	bin := buildClau(t)
	rec := runShortcut(t, bin, "c4", integrationConfig)
	if got := strings.Join(rec.argv, "\t"); got != "--effort\txhigh" {
		t.Errorf("argv = %q", got)
	}
}

func TestIntegrationProfileViaSymlink(t *testing.T) {
	bin := buildClau(t)
	rec := runShortcut(t, bin, "crev", integrationConfig)
	want := "--model\topus\t--effort\thigh\t--append-system-prompt\tReview code."
	if got := strings.Join(rec.argv, "\t"); got != want {
		t.Errorf("argv = %q, want %q", got, want)
	}
}

func TestIntegrationPassthrough(t *testing.T) {
	bin := buildClau(t)
	rec := runShortcut(t, bin, "c", integrationConfig, "fix this bug", "-x")
	want := "fix this bug\t-x"
	if got := strings.Join(rec.argv, "\t"); got != want {
		t.Errorf("argv = %q, want %q", got, want)
	}
}

func TestIntegrationDoubleDashEscape(t *testing.T) {
	bin := buildClau(t)
	rec := runShortcut(t, bin, "c", integrationConfig, "--", "o5")
	if got := strings.Join(rec.argv, "\t"); got != "o5" {
		t.Errorf("argv = %q, want o5 alone", got)
	}
}

func TestIntegrationProfileEnv(t *testing.T) {
	bin := buildClau(t)
	rec := runShortcut(t, bin, "cwork", integrationConfig)
	if rec.env["ANTHROPIC_BASE_URL"] != "https://gw.example" {
		t.Errorf("env = %v", rec.env)
	}
	if len(rec.argv) != 0 {
		t.Errorf("zero-arg launch recorded argv %q, want none", rec.argv)
	}
}

func TestIntegrationStaleNameErrors(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink test")
	}
	bin := buildClau(t)
	dir := t.TempDir()
	link := filepath.Join(dir, "cgone")
	if err := os.Symlink(bin, link); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(link)
	cmd.Env = append(os.Environ(), "CLAU_CONFIG="+filepath.Join(dir, "none.toml"), "CLAU_NO_PROJECT=1")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("expected failure, got: %s", out)
	}
	if !strings.Contains(string(out), `shortcut "gone" no longer exists`) {
		t.Errorf("stderr = %s", out)
	}
}

func TestIntegrationBrokenConfigFailsEvenOnPassthrough(t *testing.T) {
	bin := buildClau(t)
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.toml")
	os.WriteFile(cfg, []byte("[models\n"), 0o644)
	cmd := exec.Command(bin, "hello")
	cmd.Env = append(os.Environ(), "CLAU_CONFIG="+cfg, "CLAU_NO_PROJECT=1")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("expected failure, got: %s", out)
	}
	if !strings.Contains(string(out), "clau:") {
		t.Errorf("stderr = %s", out)
	}
}

// runInProject runs bin with cwd set to dir, CLAU_CONFIG pointing at a
// global config written from globalTOML, XDG_STATE_HOME at state, and
// the fake agents on PATH. It returns combined output, the error, and
// whatever the fake agent recorded (zero recorded if it never ran).
func runInProject(t *testing.T, bin, dir, globalTOML, state string, extraEnv []string, args ...string) (string, error, recorded) {
	t.Helper()
	outFile := filepath.Join(t.TempDir(), "out.txt")
	cfgFile := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(cfgFile, []byte(globalTOML), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"PATH="+fakeClaudeDir+string(os.PathListSeparator)+os.Getenv("PATH"),
		"CLAU_TEST_OUT="+outFile,
		"CLAU_CONFIG="+cfgFile,
		"XDG_STATE_HOME="+state,
	)
	cmd.Env = append(cmd.Env, extraEnv...)
	out, err := cmd.CombinedOutput()
	rec, _ := parseRecorded(outFile)
	return string(out), err, rec
}

// seedTrust writes a trust store in state covering the given project file.
func seedTrust(t *testing.T, state, proj string) {
	t.Helper()
	data, err := os.ReadFile(proj)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	dir := filepath.Join(state, "clau")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	entry := fmt.Sprintf("[trusted]\n%q = %q\n", proj, hex.EncodeToString(sum[:]))
	if err := os.WriteFile(filepath.Join(dir, "trust.toml"), []byte(entry), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeProject(t *testing.T, body string) (string, string) {
	t.Helper()
	// Resolve symlinks so trust-store keys and output assertions use the
	// same path the clau child sees via os.Getwd (macOS /var -> /private/var).
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	proj := filepath.Join(dir, ".clau.toml")
	if err := os.WriteFile(proj, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, proj
}

const projectGlobal = "[profiles.rev]\nmodel = \"opus\"\n"
const projectLayer = "[profiles.rev]\nmodel = \"haiku\"\n"

func TestIntegrationProjectTrustedOverrides(t *testing.T) {
	bin := buildClau(t)
	dir, proj := writeProject(t, projectLayer)
	state := t.TempDir()
	seedTrust(t, state, proj)
	out, err, rec := runInProject(t, bin, dir, projectGlobal, state, nil, "rev")
	if err != nil {
		t.Fatalf("launch failed: %v\n%s", err, out)
	}
	if got := strings.Join(rec.argv, "\t"); got != "--model\thaiku" {
		t.Errorf("argv = %q, want project override --model haiku", got)
	}
}

func TestIntegrationProjectUntrustedFails(t *testing.T) {
	bin := buildClau(t)
	dir, _ := writeProject(t, projectLayer)
	out, err, rec := runInProject(t, bin, dir, projectGlobal, t.TempDir(), nil, "rev")
	if err == nil {
		t.Fatalf("expected failure, got: %s", out)
	}
	if !strings.Contains(out, "not trusted") || !strings.Contains(out, "clau trust") {
		t.Errorf("stderr = %s", out)
	}
	if len(rec.argv) != 0 || len(rec.env) != 0 {
		t.Errorf("claude must not run untrusted, recorded %+v", rec)
	}
}

func TestIntegrationProjectChangedFails(t *testing.T) {
	bin := buildClau(t)
	dir, proj := writeProject(t, projectLayer)
	state := t.TempDir()
	seedTrust(t, state, proj)
	if err := os.WriteFile(proj, []byte("[profiles.rev]\nmodel = \"sonnet\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err, rec := runInProject(t, bin, dir, projectGlobal, state, nil, "rev")
	if err == nil {
		t.Fatalf("expected failure, got: %s", out)
	}
	if !strings.Contains(out, "changed since it was trusted") {
		t.Errorf("stderr = %s", out)
	}
	if len(rec.argv) != 0 || len(rec.env) != 0 {
		t.Errorf("claude must not run on a changed project config, recorded %+v", rec)
	}
}

func TestIntegrationNoProjectEnvSkips(t *testing.T) {
	bin := buildClau(t)
	dir, _ := writeProject(t, projectLayer)
	out, err, rec := runInProject(t, bin, dir, projectGlobal, t.TempDir(),
		[]string{"CLAU_NO_PROJECT=1"}, "rev")
	if err != nil {
		t.Fatalf("launch failed: %v\n%s", err, out)
	}
	if got := strings.Join(rec.argv, "\t"); got != "--model\topus" {
		t.Errorf("argv = %q, want global --model opus", got)
	}
}

func TestIntegrationTrustVerbFlow(t *testing.T) {
	bin := buildClau(t)
	dir, proj := writeProject(t, projectLayer)
	state := t.TempDir()

	out, err, _ := runInProject(t, bin, dir, projectGlobal, state, nil, "trust", "--show")
	if err != nil {
		t.Fatalf("trust --show: %v\n%s", err, out)
	}
	if !strings.Contains(out, proj) || !strings.Contains(out, "haiku") {
		t.Errorf("trust --show output = %s", out)
	}

	out, err, _ = runInProject(t, bin, dir, projectGlobal, state, nil, "trust")
	if err != nil {
		t.Fatalf("trust: %v\n%s", err, out)
	}
	if !strings.Contains(out, "trusted "+proj) {
		t.Errorf("trust output = %s", out)
	}

	out, err, rec := runInProject(t, bin, dir, projectGlobal, state, nil, "rev")
	if err != nil {
		t.Fatalf("launch after trust: %v\n%s", err, out)
	}
	if got := strings.Join(rec.argv, "\t"); got != "--model\thaiku" {
		t.Errorf("argv = %q, want --model haiku", got)
	}

	out, err, _ = runInProject(t, bin, dir, projectGlobal, state, nil, "untrust")
	if err != nil {
		t.Fatalf("untrust: %v\n%s", err, out)
	}
	out, err, _ = runInProject(t, bin, dir, projectGlobal, state, nil, "rev")
	if err == nil {
		t.Fatalf("launch after untrust must fail, got: %s", out)
	}
}

func TestIntegrationTrustRefusesBrokenFile(t *testing.T) {
	bin := buildClau(t)
	dir, _ := writeProject(t, "[models\n")
	out, err, _ := runInProject(t, bin, dir, projectGlobal, t.TempDir(), nil, "trust")
	if err == nil {
		t.Fatalf("expected refusal, got: %s", out)
	}
	if !strings.Contains(out, "refusing to trust") {
		t.Errorf("stderr = %s", out)
	}
}

func TestIntegrationListShowsProvenance(t *testing.T) {
	bin := buildClau(t)
	dir, proj := writeProject(t, projectLayer)
	state := t.TempDir()

	out, err, _ := runInProject(t, bin, dir, projectGlobal, state, nil, "list")
	if err != nil {
		t.Fatalf("list untrusted: %v\n%s", err, out)
	}
	// Untrusted: loud banner, global shape only — no project badge anywhere.
	if !strings.Contains(out, "NOT trusted") || strings.Contains(out, "project ·") {
		t.Errorf("untrusted list must warn and stay in the global shape:\n%s", out)
	}
	if line := lineContaining(out, "rev"); !strings.Contains(line, "opus") {
		t.Errorf("untrusted rev row must show the global model:\n%s", out)
	}

	seedTrust(t, state, proj)
	out, err, _ = runInProject(t, bin, dir, projectGlobal, state, nil, "list")
	if err != nil {
		t.Fatalf("list trusted: %v\n%s", err, out)
	}
	if line := lineContaining(out, "rev"); !strings.Contains(line, "haiku") || !strings.Contains(line, "project") {
		t.Errorf("trusted rev row must show the project override and badge:\n%s", out)
	}
	if !strings.Contains(out, "MODELS") {
		t.Errorf("list must render the sectioned view:\n%s", out)
	}
}

// TestIntegrationShowDirEitherSideOfToken guards that `clau show` reads
// --dir before or after the token, in each spelling the flag package
// takes. The linked row only says yes when the folder holds this binary's
// link, so pairing a linked folder with an empty one proves --dir was
// used, not just accepted.
func TestIntegrationShowDirEitherSideOfToken(t *testing.T) {
	bin := buildClau(t)
	cwd, state := t.TempDir(), t.TempDir()
	env := []string{"CLAU_NO_PROJECT=1"}
	linkDir, emptyDir := t.TempDir(), t.TempDir()
	// --force so a crev elsewhere on PATH can't make link skip it.
	if out, err, _ := runInProject(t, bin, cwd, projectGlobal, state, env, "link", "--force", "--dir", linkDir); err != nil {
		t.Fatalf("link: %v\n%s", err, out)
	}

	layouts := [][]string{
		{"--dir", "DIR", "rev"},
		{"--dir=DIR", "rev"},
		{"-dir", "DIR", "rev"},
		{"rev", "--dir", "DIR"},
		{"rev", "--dir=DIR"},
		{"rev", "-dir", "DIR"},
	}
	for _, layout := range layouts {
		for _, c := range []struct{ dir, want string }{{linkDir, "yes"}, {emptyDir, "no"}} {
			args := []string{"show"}
			for _, a := range layout {
				args = append(args, strings.Replace(a, "DIR", c.dir, 1))
			}
			out, err, _ := runInProject(t, bin, cwd, projectGlobal, state, env, args...)
			if err != nil {
				t.Errorf("show %s (want %s): %v\n%s", strings.Join(layout, " "), c.want, err, out)
				continue
			}
			if f := strings.Fields(lineContaining(out, "linked")); len(f) < 2 || f[1] != c.want {
				t.Errorf("show %s: linked row must say %s for %s:\n%s", strings.Join(layout, " "), c.want, c.dir, out)
			}
		}
	}
}

// TestIntegrationShowNeedsOneToken guards that letting --dir sit on
// either side of the token still rejects zero tokens or more than one.
func TestIntegrationShowNeedsOneToken(t *testing.T) {
	bin := buildClau(t)
	cwd, state, dir := t.TempDir(), t.TempDir(), t.TempDir()
	env := []string{"CLAU_NO_PROJECT=1"}
	for _, args := range [][]string{
		{"show"},
		{"show", "--dir", dir},
		{"show", "rev", "rev"},
		{"show", "rev", "--dir", dir, "rev"},
		{"show", "--dir", dir, "rev", "rev"},
	} {
		out, err, _ := runInProject(t, bin, cwd, projectGlobal, state, env, args...)
		if err == nil || !strings.Contains(out, "usage: clau show <token> [--dir DIR]") {
			t.Errorf("%v: want the usage error, got err=%v:\n%s", args, err, out)
		}
	}
}

// TestIntegrationFlagsOnlyCommandsRejectArgs guards that commands taking
// only flags refuse a stray argument. flag stops at the first non-flag,
// so `clau link foo --dir X` used to drop --dir and link into the default
// folder, and `clau trust foo --show` trusted instead of printing.
func TestIntegrationFlagsOnlyCommandsRejectArgs(t *testing.T) {
	bin := buildClau(t)
	dir, _ := writeProject(t, projectLayer)
	state, home, linkDir := t.TempDir(), t.TempDir(), t.TempDir()
	// A temp home keeps the default link folder away from the real one.
	env := []string{"HOME=" + home, "USERPROFILE=" + home}
	// Checked after every run, so a later unlink can't hide a link's writes.
	untouched := []string{filepath.Join(home, ".local", "bin"), linkDir, filepath.Join(state, "clau")}
	for _, c := range []struct {
		usage string
		flags []string
	}{
		{"clau link [--dir DIR] [--force]", []string{"--dir", linkDir}},
		{"clau unlink [--dir DIR]", []string{"--dir", linkDir}},
		{"clau list [--tokens] [--dir DIR]", []string{"--dir", linkDir}},
		{"clau doctor [--dir DIR]", []string{"--dir", linkDir}},
		{"clau init [--force]", []string{"--force"}},
		{"clau trust [--show]", []string{"--show"}},
	} {
		verb := strings.Fields(c.usage)[1]
		for _, args := range [][]string{
			{verb, "stray"},
			append([]string{verb, "stray"}, c.flags...),
			append(append([]string{verb}, c.flags...), "stray"),
		} {
			out, err, _ := runInProject(t, bin, dir, projectGlobal, state, env, args...)
			if err == nil || !strings.Contains(out, "usage: "+c.usage) {
				t.Errorf("%v: want the usage error, got err=%v:\n%s", args, err, out)
			}
			for _, d := range untouched {
				if entries, _ := os.ReadDir(d); len(entries) > 0 {
					t.Errorf("%v wrote to %s", args, d)
				}
			}
		}
	}
}

// TestIntegrationLinkIgnoresProjectProfiles guards that `clau link` stays
// global-only: even a trusted project file defining its own profile must
// not produce a link for it, while global tokens still link normally.
func TestIntegrationLinkIgnoresProjectProfiles(t *testing.T) {
	bin := buildClau(t)
	dir, proj := writeProject(t, projectLayer+"\n[profiles.deploy]\nflags = [\"-p\"]\n")
	state := t.TempDir()
	seedTrust(t, state, proj)
	linkDir := t.TempDir()

	out, err, _ := runInProject(t, bin, dir, projectGlobal, state, nil, "link", "--dir", linkDir)
	if err != nil {
		t.Fatalf("link: %v\n%s", err, out)
	}

	entries, rerr := os.ReadDir(linkDir)
	if rerr != nil {
		t.Fatal(rerr)
	}
	names := make(map[string]bool, len(entries))
	for _, e := range entries {
		names[e.Name()] = true
	}
	has := func(base string) bool {
		// On Windows, link files get a .cmd suffix.
		return names[base] || names[base+".cmd"]
	}
	if has("cdeploy") {
		t.Errorf("clau link must ignore project-only profiles, but cdeploy exists: %v", names)
	}
	if !has("crev") {
		t.Errorf("clau link must still link global tokens, crev missing: %v", names)
	}
}

// TestIntegrationLinkHintsWhenDirOffPath guards the README Quick start:
// `clau link` into a folder the shell can't see must say so on stderr,
// on every run, while stdout and the exit code stay the same whether or
// not the folder is on PATH.
func TestIntegrationLinkHintsWhenDirOffPath(t *testing.T) {
	bin := buildClau(t)
	home := t.TempDir()
	cfgFile := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(cfgFile, []byte(projectGlobal), 0o644); err != nil {
		t.Fatal(err)
	}
	linkDir := filepath.Join(home, ".local", "bin")
	run := func(path string) (string, string) {
		t.Helper()
		cmd := exec.Command(bin, "link")
		cmd.Dir = t.TempDir()
		// A temp home puts the default link folder there and lets the
		// hint show it as ~/.local/bin.
		cmd.Env = append(os.Environ(),
			"HOME="+home, "USERPROFILE="+home,
			"PATH="+path,
			"CLAU_CONFIG="+cfgFile,
		)
		var stdout, stderr strings.Builder
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("link with PATH=%s: %v\nstdout:\n%s\nstderr:\n%s", path, err, stdout.String(), stderr.String())
		}
		return stdout.String(), stderr.String()
	}
	hint := filepath.Join("~", ".local", "bin") + " is not on PATH"

	offOut, offErr := run(fakeClaudeDir)
	if !strings.Contains(offErr, hint) {
		t.Errorf("link dir off PATH: stderr must contain %q, got:\n%s", hint, offErr)
	}
	// Nothing new to link this time; the folder is still unreachable.
	if _, againErr := run(fakeClaudeDir); !strings.Contains(againErr, hint) {
		t.Errorf("rerun with link dir off PATH: stderr must contain %q, got:\n%s", hint, againErr)
	}

	// Start over so the on-PATH run links the same set from scratch.
	if err := os.RemoveAll(linkDir); err != nil {
		t.Fatal(err)
	}
	onOut, onErr := run(linkDir + string(os.PathListSeparator) + fakeClaudeDir)
	if strings.Contains(onErr, "not on PATH") {
		t.Errorf("link dir on PATH: stderr must not warn, got:\n%s", onErr)
	}
	if onOut != offOut {
		t.Errorf("stdout must not depend on PATH:\noff PATH: %q\non PATH:  %q", offOut, onOut)
	}
	if !strings.HasPrefix(offOut, "linked ") {
		t.Errorf("stdout must be the link summary, got %q", offOut)
	}
}

// TestIntegrationLinkSkipsMissingCommand: a shortcut whose binary isn't
// installed gets no link, and `clau link` says which.
func TestIntegrationLinkSkipsMissingCommand(t *testing.T) {
	bin := buildClau(t)
	cfgFile := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(cfgFile, []byte("[profiles.work]\nclaude = \"missing-claude-wrapper\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	linkDir := t.TempDir()
	cmd := exec.Command(bin, "link", "--dir", linkDir)
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), "PATH="+fakeClaudeDir, "CLAU_CONFIG="+cfgFile)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("link: %v\nstdout:\n%s\nstderr:\n%s", err, stdout.String(), stderr.String())
	}
	if want := "clau: skipped cwork: `missing-claude-wrapper` not found on PATH"; !strings.Contains(stderr.String(), want) {
		t.Errorf("stderr must contain %q, got:\n%s", want, stderr.String())
	}
	if !strings.Contains(stdout.String(), " for claude") {
		t.Errorf("summary must name the linked tool, got %q", stdout.String())
	}
	if _, err := os.Lstat(filepath.Join(linkDir, linkFileName("co5", runtime.GOOS))); err != nil {
		t.Errorf("co5 missing: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(linkDir, linkFileName("cwork", runtime.GOOS))); !os.IsNotExist(err) {
		t.Errorf("cwork must not be linked: %v", err)
	}
}

// TestIntegrationProfileWithMissingCommand: `clau link` skips a profile
// whose own binary isn't installed, so list and show must not ask for
// `clau link` there; they name the missing binary instead.
func TestIntegrationProfileWithMissingCommand(t *testing.T) {
	bin := buildClau(t)
	cwd, state, linkDir := t.TempDir(), t.TempDir(), t.TempDir()
	env := []string{"CLAU_NO_PROJECT=1"}
	cfg := "[profiles.fork]\ncommand = \"claude-fork-not-here\"\n"
	// --force so a command elsewhere on PATH can't make link skip one.
	if out, err, _ := runInProject(t, bin, cwd, cfg, state, env, "link", "--force", "--dir", linkDir); err != nil {
		t.Fatalf("link: %v\n%s", err, out)
	}

	out, err, _ := runInProject(t, bin, cwd, cfg, state, env, "list", "--dir", linkDir)
	if err != nil {
		t.Fatalf("list: %v\n%s", err, out)
	}
	if row := lineContaining(out, "fork"); strings.Contains(row, "run clau link") || !strings.Contains(row, "claude-fork-not-here not on PATH") {
		t.Errorf("fork row = %q, want the missing binary and no link warning", row)
	}
	if footer := lineContaining(out, "commands linked"); !strings.HasPrefix(footer, "all ") {
		t.Errorf("footer = %q, want every linkable command linked", footer)
	}

	out, err, _ = runInProject(t, bin, cwd, cfg, state, env, "show", "fork", "--dir", linkDir)
	if err != nil {
		t.Fatalf("show: %v\n%s", err, out)
	}
	if row := lineContaining(out, "  linked "); row != "  linked    no — claude-fork-not-here not on PATH" {
		t.Errorf("show fork linked row = %q", row)
	}
}

func TestIntegrationExtendsReachesLaunch(t *testing.T) {
	bin := buildClau(t)
	rec := runShortcut(t, bin, "clau", `
[bases.ollama]
flags = ["--bare"]
env = { ANTHROPIC_BASE_URL = "http://ollama.lan:11434", ANTHROPIC_AUTH_TOKEN = "ollama" }

[profiles.q27]
extends = "ollama"
model = "qwen3.6:27b"
env = { ANTHROPIC_DEFAULT_HAIKU_MODEL = "qwen3.6:27b" }
`, "run", "q27")
	if got := strings.Join(rec.argv, "\t"); got != "--model\tqwen3.6:27b\t--bare" {
		t.Errorf("argv = %q, want model then inherited flags", got)
	}
	if rec.env["ANTHROPIC_BASE_URL"] != "http://ollama.lan:11434" {
		t.Errorf("inherited env missing: ANTHROPIC_BASE_URL = %q", rec.env["ANTHROPIC_BASE_URL"])
	}
	if rec.env["ANTHROPIC_AUTH_TOKEN"] != "ollama" {
		t.Errorf("inherited env missing: ANTHROPIC_AUTH_TOKEN = %q", rec.env["ANTHROPIC_AUTH_TOKEN"])
	}
	if rec.env["ANTHROPIC_DEFAULT_HAIKU_MODEL"] != "qwen3.6:27b" {
		t.Errorf("child env missing: ANTHROPIC_DEFAULT_HAIKU_MODEL = %q", rec.env["ANTHROPIC_DEFAULT_HAIKU_MODEL"])
	}
}

func TestIntegrationProjectProfileExtendsGlobalBase(t *testing.T) {
	bin := buildClau(t)
	dir, proj := writeProject(t, "[profiles.team]\nextends = \"ollama\"\nmodel = \"qwen3.6:27b\"\n")
	state := t.TempDir()
	seedTrust(t, state, proj)
	global := "[bases.ollama]\nenv = { ANTHROPIC_BASE_URL = \"http://ollama.lan:11434\" }\n"
	out, err, rec := runInProject(t, bin, dir, global, state, nil, "team")
	if err != nil {
		t.Fatalf("launch failed: %v\n%s", err, out)
	}
	if got := strings.Join(rec.argv, "\t"); got != "--model\tqwen3.6:27b" {
		t.Errorf("argv = %q", got)
	}
	if rec.env["ANTHROPIC_BASE_URL"] != "http://ollama.lan:11434" {
		t.Errorf("project profile must inherit the global base env, got %q", rec.env["ANTHROPIC_BASE_URL"])
	}
}

// lineContaining returns the first output line containing substr.
func lineContaining(out, substr string) string {
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, substr) {
			return line
		}
	}
	return ""
}

const toolsConfig = `
[tools.codex.models]
s = "gpt-6.2-sol"
[tools.agy.models]
n = "gemini-4-neon"
[tools.pi]
command = "fakeagent"
prefix = "p"
model_flag = "--model"
effort_flag = "--thinking"
args = ["chat"]
[tools.pi.models]
o = "anthropic/claude-opus-5-5"
`

// launchCase is one run through runShortcut: the name clau is invoked
// as, its args, and the agent and argv (tab-joined) that must come out.
type launchCase struct {
	invokeAs  string
	args      []string
	bin, argv string
}

// checkLaunches runs each case in its own subtest, so runShortcut's
// Windows skip for a symlink name skips only that case.
func checkLaunches(t *testing.T, cfg string, cases []launchCase) {
	t.Helper()
	bin := buildClau(t)
	for _, c := range cases {
		t.Run(strings.Join(append([]string{c.invokeAs}, c.args...), " "), func(t *testing.T) {
			rec := runShortcut(t, bin, c.invokeAs, cfg, c.args...)
			if rec.bin != c.bin {
				t.Errorf("ran %q, want %q", rec.bin, c.bin)
			}
			if got := strings.Join(rec.argv, "\t"); got != c.argv {
				t.Errorf("argv = %q, want %q", got, c.argv)
			}
		})
	}
}

func TestIntegrationToolShortcuts(t *testing.T) {
	checkLaunches(t, toolsConfig, []launchCase{
		{"xs4", []string{"hi"}, "codex", "-m\tgpt-6.2-sol\t-c\tmodel_reasoning_effort=xhigh\thi"},
		{"x4", nil, "codex", "-c\tmodel_reasoning_effort=xhigh"},
		{"xs4", []string{"-m", "other"}, "codex", "-c\tmodel_reasoning_effort=xhigh\t-m\tother"},
		{"xs4", []string{"-c", "model=other"}, "codex", "-c\tmodel_reasoning_effort=xhigh\t-c\tmodel=other"},
		{"an2", nil, "agy", "--model\tgemini-4-neon\t--effort\tmedium"},
		{"po3", []string{"hi"}, "fakeagent", "chat\t--model\tanthropic/claude-opus-5-5\t--thinking\thigh\thi"},
		{"x", []string{"s4", "fix it"}, "codex", "-m\tgpt-6.2-sol\t-c\tmodel_reasoning_effort=xhigh\tfix it"},
		{"x", []string{"fix it"}, "codex", "fix it"},
		{"x", []string{"--", "s4"}, "codex", "s4"},
		{"clau", []string{"xs4", "hi"}, "codex", "-m\tgpt-6.2-sol\t-c\tmodel_reasoning_effort=xhigh\thi"},
		{"clau", []string{"run", "an2"}, "agy", "--model\tgemini-4-neon\t--effort\tmedium"},
		{"clau", []string{"__as", "xs4", "hi"}, "codex", "-m\tgpt-6.2-sol\t-c\tmodel_reasoning_effort=xhigh\thi"},
		{"clau", []string{"o5"}, "claude", "--model\topus\t--effort\tmax"},
		// Before digit-only tokens, c's launcher passed 4 through as a prompt.
		{"c", []string{"4"}, "claude", "--effort\txhigh"},
		{"clau", []string{"__as", "c", "4"}, "claude", "--effort\txhigh"},
		{"clau", []string{"__as", "x", "s4", "fix it"}, "codex", "-m\tgpt-6.2-sol\t-c\tmodel_reasoning_effort=xhigh\tfix it"},
	})
}

// TestIntegrationPromptStartingWithPrefix: only a word that fully
// resolves as a token dispatches; prompt text that starts with a tool's
// letter reaches the agent untouched.
func TestIntegrationPromptStartingWithPrefix(t *testing.T) {
	checkLaunches(t, toolsConfig, []launchCase{
		{"clau", []string{"x marks it"}, "claude", "x marks it"},
		{"clau", []string{"a quick fix"}, "claude", "a quick fix"},
		{"x", []string{"a2 broke"}, "codex", "a2 broke"},
		{"clau", []string{"__as", "x", "a2 broke"}, "codex", "a2 broke"},
		// c's launcher reads Claude tokens only.
		{"c", []string{"xs4"}, "claude", "xs4"},
		{"clau", []string{"__as", "c", "xs4"}, "claude", "xs4"},
	})
}

// TestIntegrationLegacyShimVerbs: v0.5 .cmd shims call `__launch` and
// `run <token>`, and must keep launching until `clau link` rewrites them.
func TestIntegrationLegacyShimVerbs(t *testing.T) {
	checkLaunches(t, toolsConfig, []launchCase{
		{"clau", []string{"__launch", "hi"}, "claude", "hi"},
		{"clau", []string{"run", "o5"}, "claude", "--model\topus\t--effort\tmax"},
	})
}

func TestIntegrationDisabledToolErrors(t *testing.T) {
	bin := buildClau(t)
	noCodex := toolsConfig + "[tools.codex]\nenabled = false\n"
	noClaude := "[tools.claude]\nenabled = false\n"
	for _, c := range []struct {
		cfg, want string
		invokeAs  string
		args      []string
	}{
		{noCodex, "codex is disabled", "xs4", nil},
		{noCodex, "codex is disabled", "clau", []string{"xs4"}},
		{noCodex, "codex is disabled", "clau", []string{"__as", "xs4"}},
		// Passthrough to Claude Code checks it too.
		{noClaude, "claude is disabled", "clau", []string{"fix it"}},
	} {
		t.Run(strings.Join(append([]string{c.invokeAs}, c.args...), " "), func(t *testing.T) {
			out := runShortcutFails(t, bin, c.invokeAs, c.cfg, c.args...)
			if !strings.Contains(out, c.want) {
				t.Errorf("output must contain %q, got:\n%s", c.want, out)
			}
		})
	}
}

func TestIntegrationUnknownPrefixErrors(t *testing.T) {
	bin := buildClau(t)
	for _, c := range []struct {
		invokeAs string
		args     []string
	}{
		{"zq", nil},
		{"clau", []string{"__as", "zq"}},
	} {
		t.Run(strings.Join(append([]string{c.invokeAs}, c.args...), " "), func(t *testing.T) {
			out := runShortcutFails(t, bin, c.invokeAs, integrationConfig, c.args...)
			want := `unrecognized invocation name "zq"; expected clau or a tool prefix (c, a, x)`
			if !strings.Contains(out, want) {
				t.Errorf("output must contain %q, got:\n%s", want, out)
			}
		})
	}
}

// TestIntegrationProjectOnlyTool: a tool that only a trusted project file
// defines launches by its full command name through `clau`.
func TestIntegrationProjectOnlyTool(t *testing.T) {
	bin := buildClau(t)
	dir, proj := writeProject(t, `
[tools.kiro]
command = "fakeagent"
prefix = "k"
model_flag = "--model"
[tools.kiro.models]
o = "kiro-opus"
`)
	state := t.TempDir()
	seedTrust(t, state, proj)
	out, err, rec := runInProject(t, bin, dir, projectGlobal, state, nil, "ko", "hi")
	if err != nil {
		t.Fatalf("launch failed: %v\n%s", err, out)
	}
	if rec.bin != "fakeagent" {
		t.Errorf("ran %q, want fakeagent", rec.bin)
	}
	if got := strings.Join(rec.argv, "\t"); got != "--model\tkiro-opus\thi" {
		t.Errorf("argv = %q", got)
	}
}

// TestIntegrationToolProfileEnv: a profile's env reaches a tool other
// than Claude Code.
func TestIntegrationToolProfileEnv(t *testing.T) {
	bin := buildClau(t)
	rec := runShortcut(t, bin, "clau", toolsConfig+`
[tools.codex.profiles.work]
env = { CLAU_FAKE_HOME = "/srv/codex-work" }
`, "__as", "xwork")
	if rec.bin != "codex" || rec.env["CLAU_FAKE_HOME"] != "/srv/codex-work" {
		t.Errorf("recorded %+v, want codex with CLAU_FAKE_HOME", rec)
	}
}

func TestIntegrationListTokensForTool(t *testing.T) {
	bin := buildClau(t)
	run := func(cfg string, args ...string) (string, error) {
		t.Helper()
		cmd, _ := shortcutCmd(t, bin, "clau", cfg, args...)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	codex := "1 2 3 4 5 s s1 s2 s3 s4 s5"
	claude := "1 2 3 4 5 f f1 f2 f3 f4 f5 h h1 h2 h3 h4 h5 o o1 o2 o3 o4 o5 s s1 s2 s3 s4 s5"
	for _, c := range []struct {
		name, cfg string
		args      []string
		want      string
	}{
		{"codex", toolsConfig, []string{"list", "--tokens", "--tool", "codex"}, codex},
		{"codex disabled", toolsConfig + "[tools.codex]\nenabled = false\n", []string{"list", "--tokens", "--tool", "codex"}, codex},
		{"claude", toolsConfig, []string{"list", "--tokens"}, claude},
	} {
		out, err := run(c.cfg, c.args...)
		if err != nil {
			t.Errorf("%s: %v\n%s", c.name, err, out)
			continue
		}
		if want := strings.ReplaceAll(c.want, " ", "\n") + "\n"; out != want {
			t.Errorf("%s: output = %q, want %q", c.name, out, want)
		}
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"list", "--tokens", "--tool", "nope"}, `unknown tool "nope"`},
		{[]string{"list", "--tool", "codex"}, "usage: clau list [--tokens] [--dir DIR]"},
	} {
		if out, err := run(toolsConfig, c.args...); err == nil || !strings.Contains(out, c.want) {
			t.Errorf("%v: want a failure containing %q, got err=%v:\n%s", c.args, c.want, err, out)
		}
	}
}

func TestIntegrationInitPrint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("X"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(buildClau(t), "init", "--print")
	cmd.Env = append(os.Environ(), "CLAU_CONFIG="+path, "PATH="+t.TempDir())
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("init --print: %v", err)
	}
	for _, want := range []string{"[tools.codex.models]", "clau configuration"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "X" {
		t.Errorf("init --print changed the config: %q", data)
	}
}

func TestIntegrationCompletionsReadConfig(t *testing.T) {
	bin := buildClau(t)
	run := func(cfg string) (string, string) {
		t.Helper()
		cmd, _ := shortcutCmd(t, bin, "clau", cfg, "completions", "fish")
		// Only the fakes are installed, whatever this machine has.
		cmd.Env = append(cmd.Env, "PATH="+fakeClaudeDir)
		var stdout, stderr strings.Builder
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("completions: %v\n%s", err, stderr.String())
		}
		return stdout.String(), stderr.String()
	}
	out, _ := run(toolsConfig)
	for _, want := range []string{"complete -c p ", "--tool pi"} {
		if !strings.Contains(out, want) {
			t.Errorf("script lacks %q:\n%s", want, out)
		}
	}
	out, errOut := run("nonsense = 1\n")
	if !strings.Contains(errOut, "completions use the built-in tools") {
		t.Errorf("stderr = %q, want the fallback warning", errOut)
	}
	if !strings.Contains(out, "--tool claude") {
		t.Errorf("fallback script lacks claude:\n%s", out)
	}
}

// TestIntegrationCompletionsTools: a disabled tool, and a tool whose
// command is missing with no link, get no completions; a tool whose
// command isn't on PATH yet but whose bare prefix clau has linked keeps
// them, since shells often generate the script before PATH is complete.
func TestIntegrationCompletionsTools(t *testing.T) {
	bin := buildClau(t)
	self, err := filepath.EvalSymlinks(bin)
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	linkDir := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(linkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// claude's bare prefix is linked; so is codex's, but codex is disabled.
	for _, name := range []string{"c", "x"} {
		if err := writeLink(runtime.GOOS, linkDir, name, self); err != nil {
			t.Fatal(err)
		}
	}
	cfg := `
[tools.claude]
command = "claude-not-installed"
[tools.codex]
enabled = false
[tools.pi]
command = "pi-not-installed"
prefix = "p"
model_flag = "--model"
`
	cmd, _ := shortcutCmd(t, bin, "clau", cfg, "completions", "fish")
	// Only the fakes are installed, whatever this machine has, and the
	// default link dir is the temp home's.
	cmd.Env = append(cmd.Env, "PATH="+fakeClaudeDir, "HOME="+home, "USERPROFILE="+home)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("completions: %v\n%s", err, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{"--tool claude", "--tool agy"} {
		if !strings.Contains(out, want) {
			t.Errorf("script lacks %q:\n%s", want, out)
		}
	}
	for _, absent := range []string{"--tool codex", "--tool pi"} {
		if strings.Contains(out, absent) {
			t.Errorf("script has %q:\n%s", absent, out)
		}
	}
}

// TestIntegrationCompletionsKeepClaude: c completes whenever Claude Code
// is enabled, as in v0.5, even if the script is generated before claude is
// on PATH and c isn't linked in the default directory.
func TestIntegrationCompletionsKeepClaude(t *testing.T) {
	bin := buildClau(t)
	home := t.TempDir()
	for cfg, want := range map[string]bool{
		"":                                  true,
		"[tools.claude]\nenabled = false\n": false,
	} {
		cmd, _ := shortcutCmd(t, bin, "clau", cfg, "completions", "fish")
		cmd.Env = append(cmd.Env, "PATH="+home, "HOME="+home, "USERPROFILE="+home)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("completions: %v", err)
		}
		if got := strings.Contains(string(out), "--tool claude"); got != want {
			t.Errorf("config %q: claude registered = %v, want %v:\n%s", cfg, got, want, out)
		}
		if strings.Contains(string(out), "--tool codex") {
			t.Errorf("config %q: codex is neither installed nor linked:\n%s", cfg, out)
		}
	}
}

// TestIntegrationProjectDisabledTool: `clau link` reads the global config
// only, so it can't be the advice when the project turned the tool off.
func TestIntegrationProjectDisabledTool(t *testing.T) {
	bin := buildClau(t)
	off := "[tools.codex]\nenabled = false\n"
	for _, c := range []struct{ name, global, want string }{
		{"project only", projectGlobal, "codex is disabled by the project's .clau.toml ([tools.codex] enabled = false); CLAU_NO_PROJECT=1 skips it"},
		{"global too", projectGlobal + off, "codex is disabled ([tools.codex] enabled = false); run `clau link` to remove its commands"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, proj := writeProject(t, off)
			state := t.TempDir()
			seedTrust(t, state, proj)
			out, err, rec := runInProject(t, bin, dir, c.global, state, nil, "x4")
			if err == nil || rec.bin != "" {
				t.Fatalf("x4 launched %q, want an error", rec.bin)
			}
			if !strings.Contains(out, c.want) {
				t.Errorf("output must contain %q, got:\n%s", c.want, out)
			}
		})
	}
}

// TestIntegrationInitUsesConfiguredCodex: init asks the Codex the config
// names, as doctor does; a config that doesn't load can't name one.
func TestIntegrationInitUsesConfiguredCodex(t *testing.T) {
	exe := ""
	if runtime.GOOS == "windows" {
		exe = ".exe"
	}
	codex := filepath.Join(fakeClaudeDir, "fakeagent"+exe)
	for _, c := range []struct {
		name, cfg string
		seeded    bool
	}{
		{"configured", fmt.Sprintf("[tools.codex]\ncommand = %q\n", codex), true},
		{"broken config", "nonsense = 1\n", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			cmd, _ := shortcutCmd(t, buildClau(t), "clau", c.cfg, "init", "--print")
			cmd.Env = append(cmd.Env, "PATH="+t.TempDir(), "CLAU_FAKE_STDOUT="+codexCatalogFixture)
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("init --print: %v", err)
			}
			if got := strings.Contains(string(out), "# From "+codex+" debug models:\n#a = \"gpt-6.3-astra\"\n"); got != c.seeded {
				t.Errorf("seeded = %v, want %v:\n%s", got, c.seeded, out)
			}
		})
	}
}
