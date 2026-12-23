// Command fakeclaude stands in for the real `claude` binary, and for the
// other agents clau launches, in clau's integration tests. It records the
// name it ran as, its argv and its ANTHROPIC_* and CLAU_FAKE_* env vars to
// the file named by $CLAU_TEST_OUT, using a fixed tab-separated wire format
// that is identical on every OS (unlike a shell script, which would need a
// POSIX sh version and a separate space-separated .cmd version on Windows).
//
// Wire format, one line each:
//
//	BIN\t<name>                  (os.Args[0]'s basename, .exe trimmed)
//	ARGV\t<arg0>\t<arg1>\t...    (bare "ARGV" when launched with no args)
//	ENV\t<name>=<value>           (one line per ANTHROPIC_* or CLAU_FAKE_* env var)
//
// It prints $CLAU_FAKE_STDOUT, for the tools clau reads a model list from.
package main

import (
	"os"
	"path/filepath"
	"strings"
)

func main() {
	var b strings.Builder
	b.WriteString("BIN\t")
	b.WriteString(strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe"))
	b.WriteString("\n")
	b.WriteString("ARGV")
	if len(os.Args) > 1 {
		b.WriteString("\t")
		b.WriteString(strings.Join(os.Args[1:], "\t"))
	}
	b.WriteString("\n")
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "ANTHROPIC_") || strings.HasPrefix(kv, "CLAU_FAKE_") {
			b.WriteString("ENV\t")
			b.WriteString(kv)
			b.WriteString("\n")
		}
	}
	if err := os.WriteFile(os.Getenv("CLAU_TEST_OUT"), []byte(b.String()), 0o644); err != nil {
		panic(err)
	}
	os.Stdout.WriteString(os.Getenv("CLAU_FAKE_STDOUT"))
}
