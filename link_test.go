package main

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestLinkNames(t *testing.T) {
	cfg := defaultConfig()
	cfg.Tools["claude"].Models["k"] = ModelSpec{Model: "kimi"}
	cfg.Tools["claude"].Profiles["rev"] = Profile{Model: "opus"}
	got := linkNames(cfg)
	want := []string{
		"a", "a1", "a2", "a3", "a4", "a5",
		"c",
		"c1", "c2", "c3", "c4", "c5",
		"cf", "cf1", "cf2", "cf3", "cf4", "cf5",
		"ch", "ch1", "ch2", "ch3", "ch4", "ch5",
		"ck", // efforts=false: no ck1..ck5
		"co", "co1", "co2", "co3", "co4", "co5",
		"crev",
		"cs", "cs1", "cs2", "cs3", "cs4", "cs5",
		"x", "x1", "x2", "x3", "x4", "x5",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("linkNames =\n%v\nwant\n%v", got, want)
	}
}

// TestLinkNamesWithoutEffortFlag covers a tool that takes no effort:
// its letters get no digit commands, since those could only fail.
func TestLinkNamesWithoutEffortFlag(t *testing.T) {
	cfg, err := loadConfig(writeConfig(t, `
[tools.pi]
prefix = "p"
model_flag = "--model"
[tools.pi.models]
o = "anthropic/claude-opus-5-5"
`))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(tokensOf(cfg, "pi"), " "); got != "o" {
		t.Errorf("tokensOf(pi) = %q, want %q", got, "o")
	}
	var names []string
	for _, e := range linkEntries(cfg) {
		if e.Tool == "pi" {
			names = append(names, e.Name)
		}
	}
	if want := []string{"p", "po"}; !reflect.DeepEqual(names, want) {
		t.Errorf("pi commands = %v, want %v", names, want)
	}
}

// onlyClaude turns off every tool but claude, for tests of Claude-only
// behaviour written before other tools existed.
func onlyClaude(cfg Config) Config {
	for name, t := range cfg.Tools {
		if name != "claude" {
			t.Enabled = false
			cfg.Tools[name] = t
		}
	}
	return cfg
}

// onPathOnly reports the named commands as installed and nothing else.
func onPathOnly(cmds ...string) func(string) bool {
	return func(command string) bool { return slices.Contains(cmds, command) }
}

func TestLinkEntries(t *testing.T) {
	cfg := onlyClaude(defaultConfig())
	cfg.Tools["claude"].Profiles["lau"] = Profile{Model: "opus"} // would be the command "clau"
	cfg.Tools["claude"].Profiles["work"] = Profile{Command: "claude-alt"}
	// Profiles shadowing grammar tokens: one entry each, the profile's.
	cfg.Tools["claude"].Profiles["o5"] = Profile{Command: "claude-o5"}
	cfg.Tools["claude"].Profiles["s3"] = Profile{Model: "opus"}

	entries := linkEntries(cfg)
	byName := map[string][]linkEntry{}
	var names []string
	for _, e := range entries {
		byName[e.Name] = append(byName[e.Name], e)
		names = append(names, e.Name)
	}
	if !slices.IsSorted(names) {
		t.Errorf("entries not sorted by name: %v", names)
	}
	if got := byName["clau"]; got != nil {
		t.Errorf("an entry is named clau: %+v", got)
	}
	for _, want := range []linkEntry{
		{"cwork", "claude", "claude-alt"},
		{"co5", "claude", "claude-o5"},
		{"cs3", "claude", "claude"},
		{"co4", "claude", "claude"},
		{"c", "claude", "claude"},
	} {
		if got := byName[want.Name]; !reflect.DeepEqual(got, []linkEntry{want}) {
			t.Errorf("%s = %+v, want %+v", want.Name, got, want)
		}
	}
	if !reflect.DeepEqual(linkNames(cfg), names) {
		t.Errorf("linkNames = %v, want the entry names %v", linkNames(cfg), names)
	}

	claude := cfg.Tools["claude"]
	claude.Enabled = false
	cfg.Tools["claude"] = claude
	if got := linkEntries(cfg); len(got) != 0 {
		t.Errorf("disabled tool still has entries: %+v", got)
	}
}

func TestSyncLinksNeedsTheToolInstalled(t *testing.T) {
	clauPath := fakeClauBinary(t)
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	for _, name := range []string{"co5", "cgone"} {
		if err := writeLink(runtime.GOOS, dir, name, clauPath); err != nil {
			t.Fatal(err)
		}
	}
	rep, err := syncLinks(onlyClaude(defaultConfig()), dir, clauPath, runtime.GOOS, false, onPathOnly())
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Created) != 0 || len(rep.Kept) != 0 || len(rep.Skipped) != 0 {
		t.Errorf("report = %+v", rep)
	}
	if want := []string{"claude: `claude` not found on PATH"}; !reflect.DeepEqual(rep.Missing, want) {
		t.Errorf("Missing = %q, want %q", rep.Missing, want)
	}
	if _, err := os.Lstat(filepath.Join(dir, linkFileName("co5", runtime.GOOS))); err != nil {
		t.Errorf("co5 must survive while claude is off PATH: %v", err)
	}
	if !reflect.DeepEqual(rep.Pruned, []string{"cgone"}) {
		t.Errorf("Pruned = %v", rep.Pruned)
	}
	if len(rep.Tools) != 0 {
		t.Errorf("Tools = %v, want none", rep.Tools)
	}
}

func TestSyncLinksChecksProfileCommand(t *testing.T) {
	clauPath := fakeClauBinary(t)
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	cfg := onlyClaude(defaultConfig())
	cfg.Tools["claude"].Profiles["work"] = Profile{Command: "claude-alt"}

	rep, err := syncLinks(cfg, dir, clauPath, runtime.GOOS, false, onPathOnly("claude"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dir, linkFileName("cwork", runtime.GOOS))); !os.IsNotExist(err) {
		t.Errorf("cwork was created without claude-alt: %v", err)
	}
	if want := []string{"cwork: `claude-alt` not found on PATH"}; !reflect.DeepEqual(rep.Missing, want) {
		t.Errorf("Missing = %q, want %q", rep.Missing, want)
	}
	if !reflect.DeepEqual(rep.Tools, []string{"claude"}) {
		t.Errorf("Tools = %v", rep.Tools)
	}
}

// TestSyncLinksCaseInsensitiveCollision covers filesystems (macOS,
// Windows) where an existing command "C" already answers to "c".
func TestSyncLinksCaseInsensitiveCollision(t *testing.T) {
	clauPath := fakeClauBinary(t)
	dir := t.TempDir()
	other := t.TempDir()
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	if err := os.WriteFile(filepath.Join(other, "C"+ext), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(other, "c"+ext)); err != nil {
		t.Skip("case-sensitive filesystem")
	}
	t.Setenv("PATH", other)

	rep, err := syncLinks(defaultConfig(), dir, clauPath, runtime.GOOS, false, onPathOnly("claude"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(rep.Skipped, func(s string) bool { return strings.HasPrefix(s, "c (collides with") }) {
		t.Errorf("c not skipped: %+v", rep)
	}
	if !slices.Contains(rep.Created, "co5") {
		t.Errorf("co5 not created: %+v", rep)
	}
}

func TestShimContent(t *testing.T) {
	got := shimContent(`C:\bin\clau.exe`, "co5")
	for _, want := range []string{":: clau-shim", `"C:\bin\clau.exe" __as co5 %*`} {
		if !strings.Contains(got, want) {
			t.Errorf("shim missing %q:\n%s", want, got)
		}
	}
	bare := shimContent(`C:\bin\clau.exe`, "c")
	if !strings.Contains(bare, `"C:\bin\clau.exe" __as c %*`) {
		t.Errorf("bare shim:\n%s", bare)
	}
}

func fakeClauBinary(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "clau")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSyncLinksCreatesAndPrunes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink test")
	}
	clauPath := fakeClauBinary(t)
	dir := t.TempDir()
	t.Setenv("PATH", dir) // nothing foreign anywhere
	cfg := defaultConfig()
	cfg.Tools["claude"].Profiles["rev"] = Profile{Model: "opus"}

	rep, err := syncLinks(cfg, dir, clauPath, runtime.GOOS, false, onPathOnly("claude"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Created) != 31 || len(rep.Pruned) != 0 {
		t.Fatalf("report = %+v", rep)
	}
	if target, err := os.Readlink(filepath.Join(dir, "co5")); err != nil || target != clauPath {
		t.Errorf("co5 -> %q, %v", target, err)
	}

	// Second sync: everything kept, nothing created.
	rep, err = syncLinks(cfg, dir, clauPath, runtime.GOOS, false, onPathOnly("claude"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Created) != 0 || len(rep.Kept) != 31 {
		t.Fatalf("resync report = %+v", rep)
	}

	// Remove the profile: crev gets pruned.
	delete(cfg.Tools["claude"].Profiles, "rev")
	rep, err = syncLinks(cfg, dir, clauPath, runtime.GOOS, false, onPathOnly("claude"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rep.Pruned, []string{"crev"}) {
		t.Fatalf("pruned = %v", rep.Pruned)
	}
	if _, err := os.Lstat(filepath.Join(dir, "crev")); !os.IsNotExist(err) {
		t.Error("crev still exists")
	}
}

func TestSyncLinksSkipsForeignCollision(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink test")
	}
	clauPath := fakeClauBinary(t)
	dir := t.TempDir()
	other := t.TempDir()
	// A foreign executable named "cat" on PATH, and a profile "at" that
	// would generate the command name "cat".
	if err := os.WriteFile(filepath.Join(other, "cat"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", other)
	cfg := defaultConfig()
	cfg.Tools["claude"].Profiles["at"] = Profile{Model: "opus"}

	rep, err := syncLinks(cfg, dir, clauPath, runtime.GOOS, false, onPathOnly("claude"))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range rep.Skipped {
		if strings.Contains(s, "cat") {
			found = true
		}
	}
	if !found {
		t.Fatalf("cat not skipped: %+v", rep)
	}
	if _, err := os.Lstat(filepath.Join(dir, "cat")); !os.IsNotExist(err) {
		t.Error("cat link was created over a foreign binary")
	}

	// --force creates it anyway.
	rep, err = syncLinks(cfg, dir, clauPath, runtime.GOOS, true, onPathOnly("claude"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "cat")); err != nil {
		t.Error("--force did not create the link")
	}
}

func TestSyncLinksNeverTouchesForeignFilesInDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink test")
	}
	clauPath := fakeClauBinary(t)
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	// A foreign regular file occupying a desired name.
	if err := os.WriteFile(filepath.Join(dir, "co"), []byte("mine"), 0o755); err != nil {
		t.Fatal(err)
	}
	rep, err := syncLinks(defaultConfig(), dir, clauPath, runtime.GOOS, false, onPathOnly("claude"))
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "co"))
	if string(data) != "mine" {
		t.Error("foreign file was overwritten without --force")
	}
	found := false
	for _, s := range rep.Skipped {
		if strings.Contains(s, "co") {
			found = true
		}
	}
	if !found {
		t.Errorf("co not reported skipped: %+v", rep)
	}
}

func TestSyncLinksWindowsWritesShims(t *testing.T) {
	clauPath := filepath.Join(t.TempDir(), "clau.exe")
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	cfg := defaultConfig()
	rep, err := syncLinks(cfg, dir, clauPath, "windows", false, onPathOnly("claude"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Created) == 0 {
		t.Fatalf("report = %+v", rep)
	}
	data, err := os.ReadFile(filepath.Join(dir, "co5.cmd"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "__as co5 %*") || !strings.Contains(string(data), ":: clau-shim") {
		t.Errorf("shim content:\n%s", data)
	}
	bare, err := os.ReadFile(filepath.Join(dir, "c.cmd"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(bare), "__as c %*") {
		t.Errorf("bare shim content:\n%s", bare)
	}
}

// TestSyncLinksRewritesLegacyShims: a v0.5 shim calls `run o5`, which
// is Claude-only; the next link rewrites it to the `__as` form.
func TestSyncLinksRewritesLegacyShims(t *testing.T) {
	clauPath := filepath.Join(t.TempDir(), "clau.exe")
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	legacy := "@echo off\r\n:: clau-shim\r\n\"" + clauPath + "\" run o5 %*\r\n"
	if err := os.WriteFile(filepath.Join(dir, "co5.cmd"), []byte(legacy), 0o755); err != nil {
		t.Fatal(err)
	}
	rep, err := syncLinks(defaultConfig(), dir, clauPath, "windows", false, onPathOnly("claude"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(rep.Created, "co5") {
		t.Errorf("co5 not rewritten: %+v", rep)
	}
	data, err := os.ReadFile(filepath.Join(dir, "co5.cmd"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "__as co5") {
		t.Errorf("co5.cmd after link:\n%s", data)
	}
}

func TestRemoveOwned(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink test")
	}
	clauPath := fakeClauBinary(t)
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if _, err := syncLinks(defaultConfig(), dir, clauPath, runtime.GOOS, false, onPathOnly("claude")); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "unrelated"), []byte("x"), 0o755)
	removed, err := removeOwned(dir, clauPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 30 { // linkNames(defaultConfig()) yields 30 names, all owned
		t.Errorf("removed %d: %v", len(removed), removed)
	}
	if _, err := os.Stat(filepath.Join(dir, "unrelated")); err != nil {
		t.Error("unrelated file was removed")
	}
}

func TestIsOwnedBasenameFallbackOnlyWhenDangling(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink test")
	}
	clauPath := fakeClauBinary(t)
	dir := t.TempDir()
	otherDir := t.TempDir()
	other := filepath.Join(otherDir, "clau")
	if err := os.WriteFile(other, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	live := filepath.Join(dir, "foo")
	if err := os.Symlink(other, live); err != nil {
		t.Fatal(err)
	}
	if isOwned(live, clauPath) {
		t.Error("live foreign clau-named target must not be owned")
	}
	dangling := filepath.Join(dir, "co5")
	if err := os.Symlink(filepath.Join(otherDir, "gone", "clau"), dangling); err != nil {
		t.Fatal(err)
	}
	if !isOwned(dangling, clauPath) {
		t.Error("dangling clau-named target must be owned")
	}
	rel := filepath.Join(dir, "cs3")
	if err := os.Symlink("missing/clau", rel); err != nil {
		t.Fatal(err)
	}
	if !isOwned(rel, clauPath) {
		t.Error("relative dangling clau-named target must be owned")
	}
}

// TestClauNamedEntryIsNeverTouched guards against a real hazard: a user's
// own hand-made `~/.local/bin/clau -> <clau binary>` symlink is exact-path
// "owned" by isOwned's definition, so without a guard syncLinks would prune
// it, removeOwned would delete it, and doctor would misparse its "token" as
// the name with a leading "c" stripped ("lau") and warn about a stale link.
// An entry literally named clau (or clau.cmd) must be left alone by all
// three.
func TestClauNamedEntryIsNeverTouched(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink test")
	}
	clauPath := fakeClauBinary(t)
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	clauLink := filepath.Join(dir, "clau")
	if err := os.Symlink(clauPath, clauLink); err != nil {
		t.Fatal(err)
	}

	rep, err := syncLinks(defaultConfig(), dir, clauPath, runtime.GOOS, false, onPathOnly("claude"))
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range [][]string{rep.Created, rep.Kept, rep.Skipped, rep.Pruned} {
		for _, name := range group {
			if name == "clau" {
				t.Errorf("syncLinks touched clau: %+v", rep)
			}
		}
	}
	if target, err := os.Readlink(clauLink); err != nil || target != clauPath {
		t.Fatalf("clau symlink disturbed by syncLinks: target=%q err=%v", target, err)
	}

	removed, err := removeOwned(dir, clauPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range removed {
		if name == "clau" {
			t.Errorf("removeOwned removed clau: %v", removed)
		}
	}
	if target, err := os.Readlink(clauLink); err != nil || target != clauPath {
		t.Fatalf("clau symlink removed by removeOwned: target=%q err=%v", target, err)
	}

	fs := doctorFindings(defaultConfig(), nil, dir, clauPath, runtime.GOOS)
	for _, f := range fs {
		if strings.Contains(f.Msg, "stale link clau") {
			t.Errorf("doctor flagged clau as a stale link: %s", f.Msg)
		}
	}
}

// TestForeignInPathWindowsDetectsWithoutExecBit covers the Windows branch
// of foreignInPath: a .cmd file has no meaningful exec permission bit on
// Windows, so detection must rely purely on the file existing under a
// recognized executable extension. On any other goos, that same file must
// not be found at all: no extension search happens there.
func TestForeignInPathWindowsDetectsWithoutExecBit(t *testing.T) {
	clauPath := fakeClauBinary(t)
	linkDir := t.TempDir()
	pathDir := t.TempDir()
	t.Setenv("PATH", pathDir)
	t.Setenv("PATHEXT", "") // force the built-in default extension list

	cmdFile := filepath.Join(pathDir, "foo.cmd")
	if err := os.WriteFile(cmdFile, []byte("@echo off\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if got := foreignInPath("foo", linkDir, clauPath, "windows"); got != cmdFile {
		t.Errorf("windows: foreignInPath(%q) = %q, want %q", "foo", got, cmdFile)
	}
	if got := foreignInPath("foo", linkDir, clauPath, "linux"); got != "" {
		t.Errorf("linux: foreignInPath(%q) = %q, want \"\" (no extension search, no exec bit)", "foo", got)
	}
}

// TestForeignInPathHonorsPathext checks that the Windows candidate
// extension list comes from $PATHEXT when it's set, instead of always
// falling back to the .com/.exe/.bat/.cmd default.
func TestForeignInPathHonorsPathext(t *testing.T) {
	clauPath := fakeClauBinary(t)
	linkDir := t.TempDir()
	pathDir := t.TempDir()
	t.Setenv("PATH", pathDir)
	t.Setenv("PATHEXT", ".XYZ")

	custom := filepath.Join(pathDir, "foo.xyz")
	if err := os.WriteFile(custom, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Not in PATHEXT, so it must be ignored even though it would match
	// the built-in default list.
	if err := os.WriteFile(filepath.Join(pathDir, "foo.cmd"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	if got := foreignInPath("foo", linkDir, clauPath, "windows"); got != custom {
		t.Errorf("foreignInPath = %q, want %q (PATHEXT-driven extension list)", got, custom)
	}
}

// TestForeignInPathWindowsBareNameNeedsExecExtension checks the bare-name
// fallback: an extensionless file is never a candidate on Windows, but if
// the queried name already carries a recognized executable extension, the
// unmodified name itself is also tried (not just name+ext).
func TestForeignInPathWindowsBareNameNeedsExecExtension(t *testing.T) {
	clauPath := fakeClauBinary(t)
	linkDir := t.TempDir()
	pathDir := t.TempDir()
	t.Setenv("PATH", pathDir)
	t.Setenv("PATHEXT", "")

	if err := os.WriteFile(filepath.Join(pathDir, "co5"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := foreignInPath("co5", linkDir, clauPath, "windows"); got != "" {
		t.Errorf("windows: extensionless file must not be a candidate for a bare token: got %q", got)
	}

	preExtd := filepath.Join(pathDir, "tool.exe")
	if err := os.WriteFile(preExtd, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := foreignInPath("tool.exe", linkDir, clauPath, "windows"); got != preExtd {
		t.Errorf("windows: foreignInPath(%q) = %q, want %q", "tool.exe", got, preExtd)
	}
}

func TestLinkNamesSkipBases(t *testing.T) {
	cfg := defaultConfig()
	cfg.Bases = map[string]Profile{"ollama": {Flags: []string{"--bare"}}}
	cfg.Tools["claude"].Profiles["q27"] = Profile{Model: "qwen3.6:27b"}
	var sawProfile bool
	for _, n := range linkNames(cfg) {
		if n == "collama" {
			t.Fatal("a base must not produce a command")
		}
		if n == "cq27" {
			sawProfile = true
		}
	}
	if !sawProfile {
		t.Error("profile command cq27 missing")
	}
}

// TestDirOnPath covers the plain spellings of a PATH entry. Its parent
// on PATH doesn't count: the shell looks only in the folder itself.
func TestDirOnPath(t *testing.T) {
	dir, other := t.TempDir(), t.TempDir()
	sep := string(os.PathListSeparator)
	for _, c := range []struct {
		name, path string
		want       bool
	}{
		{"exact", other + sep + dir, true},
		{"trailing separator", dir + string(filepath.Separator), true},
		{"absent", other, false},
		{"parent only", filepath.Dir(dir), false},
	} {
		t.Setenv("PATH", c.path)
		if got := dirOnPath(dir); got != c.want {
			t.Errorf("%s: PATH=%q, dirOnPath = %v, want %v", c.name, c.path, got, c.want)
		}
	}
}

// TestDirOnPathThroughSymlink covers a PATH entry that reaches the link
// dir by another name, like Fedora Atomic's /home → /var/home, in both
// directions.
func TestDirOnPathThroughSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink test")
	}
	dir := t.TempDir()
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", alias)
	if !dirOnPath(dir) {
		t.Errorf("PATH=%s (→ %s): dir must count as on PATH", alias, dir)
	}
	t.Setenv("PATH", dir)
	if !dirOnPath(alias) {
		t.Errorf("PATH=%s: alias %s must count as on PATH", dir, alias)
	}
}

// TestDirOnPathMissingDirComparesStrings covers doctor before the first
// clau link: the folder doesn't exist yet, so only the spelling can match.
func TestDirOnPathMissingDirComparesStrings(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing", "bin")
	t.Setenv("PATH", dir+string(filepath.Separator))
	if !dirOnPath(dir) {
		t.Errorf("PATH=%s: missing dir must match its own spelling", dir)
	}
	t.Setenv("PATH", t.TempDir())
	if dirOnPath(dir) {
		t.Errorf("missing dir %s must not match an unrelated PATH", dir)
	}
}

// TestDirOnPathWindowsIgnoresCase covers C:\Users\Me vs c:\users\me:
// Windows paths are case-insensitive, so a PATH entry differing only in
// case names the same folder.
func TestDirOnPathWindowsIgnoresCase(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("case-insensitive paths are a Windows guarantee")
	}
	dir := t.TempDir()
	t.Setenv("PATH", strings.ToUpper(dir))
	if !dirOnPath(dir) {
		t.Errorf("PATH=%s: %s must count as on PATH", strings.ToUpper(dir), dir)
	}
}

// An upgrade moves the clau binary. `clau link` repoints the links it
// owns even when their tool isn't on the current PATH, and still makes
// no new ones for it.
func TestSyncLinksRepairsLinksOfAMissingTool(t *testing.T) {
	for _, goos := range []string{runtime.GOOS, "windows"} {
		clauPath := fakeClauBinary(t)
		dir := t.TempDir()
		t.Setenv("PATH", dir)
		old := filepath.Join(t.TempDir(), "gone", "clau")
		for _, name := range []string{"c", "co5"} {
			if err := writeLink(goos, dir, name, old); err != nil {
				t.Fatal(err)
			}
		}
		rep, err := syncLinks(onlyClaude(defaultConfig()), dir, clauPath, goos, false, onPathOnly())
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{"c", "co5"}; !reflect.DeepEqual(rep.Created, want) {
			t.Errorf("%s: Created = %q, want %q", goos, rep.Created, want)
		}
		if want := []string{"claude: `claude` not found on PATH"}; !reflect.DeepEqual(rep.Missing, want) {
			t.Errorf("%s: Missing = %q, want %q", goos, rep.Missing, want)
		}
		path := filepath.Join(dir, linkFileName("co5", goos))
		if goos == "windows" {
			data, err := os.ReadFile(path)
			if err != nil || string(data) != shimContent(clauPath, "co5") {
				t.Errorf("co5 shim = %q, %v", data, err)
			}
		} else if target, err := os.Readlink(path); err != nil || target != clauPath {
			t.Errorf("co5 -> %q, %v, want %q", target, err, clauPath)
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 2 {
			t.Errorf("%s: dir holds %v, %v, want the two links alone", goos, entries, err)
		}
	}
}
