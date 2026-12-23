package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// linkEntry is one command `clau link` manages.
type linkEntry struct {
	Name    string // command name, e.g. "co5"
	Tool    string
	Command string // what it execs: the profile's own Command, else the tool's
}

// linkEntries lists the commands of the enabled tools, sorted by name.
// None is named "clau": that name is the binary itself.
func linkEntries(cfg Config) []linkEntry {
	var entries []linkEntry
	for _, tool := range cfg.toolNames() {
		t := cfg.Tools[tool]
		if !t.Enabled {
			continue
		}
		// "" is the bare prefix. tokensOf lists a profile that shadows a
		// grammar token once, and the profile's Command wins, as it does
		// when the token resolves.
		for _, token := range append([]string{""}, tokensOf(cfg, tool)...) {
			e := linkEntry{Name: t.Prefix + token, Tool: tool, Command: t.Command}
			if p, ok := t.Profiles[token]; ok && p.Command != "" {
				e.Command = p.Command
			}
			if e.Name != "clau" {
				entries = append(entries, e)
			}
		}
	}
	slices.SortFunc(entries, func(a, b linkEntry) int { return strings.Compare(a.Name, b.Name) })
	return entries
}

func linkNames(cfg Config) []string {
	var names []string
	for _, e := range linkEntries(cfg) {
		names = append(names, e.Name)
	}
	return names
}

// onPath reports whether command can be run: a name found on PATH, or a
// path to an executable.
func onPath(command string) bool {
	_, err := exec.LookPath(command)
	return err == nil
}

func defaultLinkDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".", ".local", "bin")
	}
	return filepath.Join(home, ".local", "bin")
}

func clauExecutable() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return resolved, nil
	}
	return p, nil
}

const shimMarker = ":: clau-shim"

// shimContent is a Windows .cmd shim that runs clau as the command name,
// as a symlink named name does elsewhere.
func shimContent(clauPath, name string) string {
	return "@echo off\r\n" + shimMarker + "\r\n\"" + clauPath + "\" __as " + name + " %*\r\n"
}

// isOwned reports whether path is a link or shim created by clau.
func isOwned(path, clauPath string) bool {
	fi, err := os.Lstat(path)
	if err != nil {
		return false
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(path)
		if err != nil {
			return false
		}
		if target == clauPath {
			return true
		}
		if strings.TrimSuffix(filepath.Base(target), ".exe") != "clau" {
			return false
		}
		// Basename fallback only for dangling targets: a brew upgrade
		// removed the old binary. A live target that isn't ours is foreign.
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path), target)
		}
		_, statErr := os.Stat(target)
		return os.IsNotExist(statErr)
	}
	if strings.HasSuffix(path, ".cmd") {
		data, err := os.ReadFile(path)
		return err == nil && strings.Contains(string(data), shimMarker)
	}
	return false
}

// defaultWindowsExecExts is used when $PATHEXT is unset or empty.
var defaultWindowsExecExts = []string{".com", ".exe", ".bat", ".cmd"}

// windowsExecExts returns the candidate executable extensions for Windows,
// lowercased: $PATHEXT split on ";" if set and non-empty, else the
// built-in default list.
func windowsExecExts() []string {
	if v := os.Getenv("PATHEXT"); v != "" {
		var exts []string
		for _, e := range strings.Split(v, ";") {
			if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
				exts = append(exts, e)
			}
		}
		if len(exts) > 0 {
			return exts
		}
	}
	return defaultWindowsExecExts
}

func hasExecExt(name string, exts []string) bool {
	lower := strings.ToLower(name)
	for _, ext := range exts {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

// candidateNames returns the filenames foreignInPath should stat for a
// given token name, in order. On Windows that's name+ext for every
// candidate extension, plus the bare name itself if it already ends in one
// of those extensions (so a caller asking about "tool.exe" doesn't only
// get "tool.exe.exe" checked). On every other goos it's just name, matched
// via the exec permission bit rather than an extension.
func candidateNames(name, goos string) []string {
	if goos != "windows" {
		return []string{name}
	}
	exts := windowsExecExts()
	names := make([]string, 0, len(exts)+1)
	for _, ext := range exts {
		names = append(names, name+ext)
	}
	if hasExecExt(name, exts) {
		names = append(names, name)
	}
	return names
}

// foreignInPath returns the path of an executable `name` reachable via PATH
// that clau does not own, or "" if none. linkDir itself is excluded.
//
// goos selects how "executable" is decided: on Windows, regular files have
// no meaningful permission bits, so a candidate counts if it exists under
// one of the recognized executable extensions; elsewhere, the file must
// exist (extensionless) and carry an exec permission bit.
func foreignInPath(name, linkDir, clauPath, goos string) string {
	names := candidateNames(name, goos)
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		if d == "" || filepath.Clean(d) == filepath.Clean(linkDir) {
			continue
		}
		for _, n := range names {
			p := filepath.Join(d, n)
			fi, err := os.Stat(p)
			if err != nil || fi.IsDir() {
				continue
			}
			if goos != "windows" && fi.Mode()&0o111 == 0 {
				continue
			}
			if isOwned(p, clauPath) {
				continue
			}
			return p
		}
	}
	return ""
}

// dirOnPath reports whether some PATH entry names dir. Entries match by
// file identity, so a symlinked spelling (/home → /var/home) or a
// Windows path in another letter case still counts. When either side
// can't be stat'ed (the link dir before the first clau link), the
// cleaned paths are compared instead.
func dirOnPath(dir string) bool {
	di, derr := os.Stat(dir)
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		if d == "" {
			continue
		}
		if fi, err := os.Stat(d); err == nil && derr == nil {
			if os.SameFile(di, fi) {
				return true
			}
		} else if filepath.Clean(d) == filepath.Clean(dir) {
			return true
		}
	}
	return false
}

type linkReport struct {
	Created, Kept, Skipped, Pruned []string
	Missing                        []string // binaries not installed, one line each
	Tools                          []string // tools with a command created or kept
}

func linkFileName(name, goos string) string {
	if goos == "windows" {
		return name + ".cmd"
	}
	return name
}

func writeLink(goos, dir, name, clauPath string) error {
	path := filepath.Join(dir, linkFileName(name, goos))
	_ = os.Remove(path)
	if goos == "windows" {
		return os.WriteFile(path, []byte(shimContent(clauPath, name)), 0o755)
	}
	return os.Symlink(clauPath, path)
}

// linkCurrent reports whether the link or shim at path is what writeLink
// would write there for name.
func linkCurrent(goos, path, name, clauPath string) bool {
	if goos == "windows" {
		data, err := os.ReadFile(path)
		return err == nil && string(data) == shimContent(clauPath, name)
	}
	target, err := os.Readlink(path)
	return err == nil && target == clauPath
}

// syncLinks brings dir in line with cfg. A command whose binary installed
// rejects is neither created nor pruned, so a transient PATH can't wipe
// existing links; one clau already made is still repointed at clauPath.
func syncLinks(cfg Config, dir, clauPath, goos string, force bool, installed func(command string) bool) (linkReport, error) {
	var rep linkReport
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return rep, err
	}
	desired := map[string]bool{}
	linked := map[string]bool{}   // tools with a command created or kept
	reported := map[string]bool{} // tools whose missing binary is listed
	for _, e := range linkEntries(cfg) {
		name := e.Name
		desired[name] = true
		path := filepath.Join(dir, linkFileName(name, goos))
		if !installed(e.Command) {
			// The tool's own binary is reported once, under the tool;
			// a profile's binary is reported under the profile's command.
			label, report := name, true
			if e.Command == cfg.Tools[e.Tool].Command {
				label, report = e.Tool, !reported[e.Tool]
				reported[e.Tool] = true
			}
			if report {
				rep.Missing = append(rep.Missing, fmt.Sprintf("%s: `%s` not found on PATH", label, e.Command))
			}
			if !isOwned(path, clauPath) || linkCurrent(goos, path, name, clauPath) {
				continue
			}
		}
		if foreign := foreignInPath(name, dir, clauPath, goos); foreign != "" && !force {
			rep.Skipped = append(rep.Skipped, fmt.Sprintf("%s (collides with %s)", name, foreign))
			continue
		}
		if _, err := os.Lstat(path); err == nil {
			if isOwned(path, clauPath) {
				if linkCurrent(goos, path, name, clauPath) {
					rep.Kept = append(rep.Kept, name)
					linked[e.Tool] = true
					continue
				}
				// Owned but stale target: recreate below.
			} else if !force {
				rep.Skipped = append(rep.Skipped, fmt.Sprintf("%s (existing file at %s)", name, path))
				continue
			}
		}
		if err := writeLink(goos, dir, name, clauPath); err != nil {
			return rep, fmt.Errorf("creating %s: %w", path, err)
		}
		rep.Created = append(rep.Created, name)
		linked[e.Tool] = true
	}
	for _, tool := range cfg.toolNames() {
		if linked[tool] {
			rep.Tools = append(rep.Tools, tool)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return rep, err
	}
	for _, e := range entries {
		name := strings.TrimSuffix(e.Name(), ".cmd")
		path := filepath.Join(dir, e.Name())
		if desired[name] || name == "clau" || !isOwned(path, clauPath) {
			continue
		}
		if err := os.Remove(path); err != nil {
			return rep, err
		}
		rep.Pruned = append(rep.Pruned, name)
	}
	sort.Strings(rep.Pruned)
	return rep, nil
}

func removeOwned(dir, clauPath string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var removed []string
	for _, e := range entries {
		if strings.TrimSuffix(e.Name(), ".cmd") == "clau" {
			continue
		}
		path := filepath.Join(dir, e.Name())
		if !isOwned(path, clauPath) {
			continue
		}
		if err := os.Remove(path); err != nil {
			return removed, err
		}
		removed = append(removed, e.Name())
	}
	sort.Strings(removed)
	return removed, nil
}
