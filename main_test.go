package main

import (
	"reflect"
	"testing"
)

func TestVersionString(t *testing.T) {
	old := version
	defer func() { version = old }()
	version = "1.2.3"
	if got := versionString(); got != "1.2.3" {
		t.Errorf("stamped: %q, want 1.2.3", got)
	}
	version = "dev"
	// Test binaries carry no module version ("" or "(devel)"), so the
	// fallback must yield "dev" here; go-install builds get Main.Version.
	if got := versionString(); got != "dev" {
		t.Errorf("unstamped: %q, want dev", got)
	}
}

func TestInvocationName(t *testing.T) {
	cases := map[string]string{
		"/usr/local/bin/clau": "clau",
		`C:\bin\clau.exe`:     "clau",
		"co5.cmd":             "co5",
		"./c":                 "c",
		"crev":                "crev",
	}
	for in, want := range cases {
		if got := invocationName(in); got != want {
			t.Errorf("invocationName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDispatch(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want action
	}{
		{"clau", []string{"link", "--force"}, action{kind: "management", verb: "link", args: []string{"--force"}}},
		{"clau", []string{"run", "o5", "hi"}, action{kind: "management", verb: "run", args: []string{"o5", "hi"}}},
		{"clau", []string{"__launch", "hi"}, action{kind: "management", verb: "__launch", args: []string{"hi"}}},
		{"clau", []string{"o5", "hi"}, action{kind: "launch", args: []string{"o5", "hi"}}},
		{"clau", []string{}, action{kind: "launch", args: []string{}}},
		{"clau", []string{"--help"}, action{kind: "management", verb: "help", args: []string{}}},
		{"clau", []string{"--version"}, action{kind: "management", verb: "version", args: []string{}}},
		{"clau", []string{"trust", "--show"}, action{kind: "management", verb: "trust", args: []string{"--show"}}},
		{"clau", []string{"untrust"}, action{kind: "management", verb: "untrust", args: []string{}}},
		{"clau", []string{"show", "o5"}, action{kind: "management", verb: "show", args: []string{"o5"}}},
		{"clau", []string{"__as", "xs4", "hi"}, action{kind: "management", verb: "__as", args: []string{"xs4", "hi"}}},
		{"c", []string{"-c"}, action{kind: "command", name: "c", args: []string{"-c"}}},
		{"c", []string{}, action{kind: "command", name: "c", args: []string{}}},
		{"co5", []string{"x"}, action{kind: "command", name: "co5", args: []string{"x"}}},
		{"crev", []string{}, action{kind: "command", name: "crev", args: []string{}}},
		{"weird", []string{}, action{kind: "command", name: "weird"}},
	}
	for _, c := range cases {
		t.Run(c.name+"/"+joinArgs(c.args), func(t *testing.T) {
			got := dispatch(c.name, c.args)
			if got.kind != c.want.kind || got.verb != c.want.verb || got.name != c.want.name {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
			if c.want.args != nil && !reflect.DeepEqual(got.args, c.want.args) {
				t.Errorf("args = %v, want %v", got.args, c.want.args)
			}
		})
	}
}

func joinArgs(a []string) string {
	out := ""
	for _, s := range a {
		out += s + ","
	}
	return out
}

func TestToolForCommand(t *testing.T) {
	cfg := defaultConfig()
	cfg.Tools["pi"] = Tool{Name: "pi", Kind: kindFlag, Prefix: "p", Command: "pi", Enabled: true}
	for _, c := range []struct {
		name, tool, token string
		ok                bool
	}{
		{"c", "claude", "", true},
		{"co5", "claude", "o5", true},
		{"xs4", "codex", "s4", true},
		{"a", "agy", "", true},
		{"pq", "pi", "q", true},
		{"zq", "", "", false},
		{"", "", "", false},
	} {
		got, token, ok := toolForCommand(cfg, c.name)
		if ok != c.ok || got.Name != c.tool || token != c.token {
			t.Errorf("toolForCommand(%q) = %s, %q, %v; want %s, %q, %v", c.name, got.Name, token, ok, c.tool, c.token, c.ok)
		}
	}

	codex := cfg.Tools["codex"]
	codex.Enabled = false
	cfg.Tools["codex"] = codex
	if got, token, ok := toolForCommand(cfg, "x4"); !ok || got.Name != "codex" || got.Enabled || token != "4" {
		t.Errorf("codex disabled alone: x4 = %s (enabled %v), %q, %v; want the disabled codex", got.Name, got.Enabled, token, ok)
	}
	cfg.Tools["grok"] = Tool{Name: "grok", Kind: kindFlag, Prefix: "x", Command: "grok", Enabled: true}
	if got, token, ok := toolForCommand(cfg, "x4"); !ok || got.Name != "grok" || token != "4" {
		t.Errorf("codex disabled, grok on x: x4 = %s, %q, %v; want grok", got.Name, token, ok)
	}
}

func TestResolveArg(t *testing.T) {
	cfg := defaultConfig()
	cfg.Tools["codex"].Models["s"] = ModelSpec{Model: "gpt-6.2-sol", Efforts: true}
	for _, c := range []struct {
		arg, tool string // tool "" = not found
	}{
		{"o5", "claude"},
		{"co5", "claude"},
		{"xs4", "codex"},
		{"x4", "codex"},
		{"4", "claude"},
		{"fix it", ""},
		{"x marks it", ""},
	} {
		res, found, err := resolveArg(cfg, c.arg)
		if err != nil {
			t.Errorf("resolveArg(%q): %v", c.arg, err)
			continue
		}
		if found != (c.tool != "") || res.Tool != c.tool {
			t.Errorf("resolveArg(%q) = %q, found %v; want %q", c.arg, res.Tool, found, c.tool)
		}
	}
	got, _, _ := resolveArg(cfg, "xs4")
	if want := []string{"-m", "gpt-6.2-sol", "-c", "model_reasoning_effort=xhigh"}; !reflect.DeepEqual(argvOf(cfg, got), want) {
		t.Errorf("xs4 argv = %q, want %q", argvOf(cfg, got), want)
	}

	// The Claude reading wins when both match.
	cfg.Tools["claude"].Models["x"] = ModelSpec{Model: "xmodel", Efforts: true}
	if res, found, err := resolveArg(cfg, "x4"); err != nil || !found || res.Tool != "claude" || res.Model != "xmodel" {
		t.Errorf("claude letter x: x4 = %+v, found %v, err %v; want claude xmodel", res, found, err)
	}
}

func TestDisabledErr(t *testing.T) {
	want := "codex is disabled ([tools.codex] enabled = false); run `clau link` to remove its commands"
	if got := disabledErr(defaultConfig().Tools["codex"]).Error(); got != want {
		t.Errorf("disabledErr = %q, want %q", got, want)
	}
}
