package main

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

type ModelSpec struct {
	Model   string
	Efforts bool
}

type Profile struct {
	Model   string
	Effort  string
	Flags   []string
	Env     map[string]string
	Command string // binary this profile execs; "" = the tool's
	// Extends records the [bases] name this profile was flattened
	// against — display provenance only; resolution never reads it.
	Extends string
}

type Config struct {
	Efforts map[string]string // the shared digit ladder
	Bases   map[string]Profile
	Tools   map[string]Tool
}

func defaultConfig() Config {
	return Config{
		Efforts: map[string]string{
			"1": "low", "2": "medium", "3": "high", "4": "xhigh", "5": "max",
		},
		Bases: map[string]Profile{},
		Tools: map[string]Tool{
			"claude": {
				Name: "claude", Kind: kindClaude,
				Prefix: "c", Command: "claude", Enabled: true,
				Models: map[string]ModelSpec{
					"o": {Model: "opus", Efforts: true},
					"s": {Model: "sonnet", Efforts: true},
					"f": {Model: "fable", Efforts: true},
					"h": {Model: "haiku", Efforts: true},
				},
				Profiles: map[string]Profile{},
			},
			"codex": {
				Name: "codex", Kind: kindCodex,
				Prefix: "x", Command: "codex", Enabled: true,
				Models: map[string]ModelSpec{}, Profiles: map[string]Profile{},
			},
			"agy": {
				Name: "agy", Kind: kindFlag,
				Prefix: "a", Command: "agy", Enabled: true,
				Models: map[string]ModelSpec{}, Profiles: map[string]Profile{},
				ModelFlag: []string{"--model"}, EffortFlag: []string{"--effort"},
			},
		},
	}
}

func configPath() string {
	if p := os.Getenv("CLAU_CONFIG"); p != "" {
		return p
	}
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = "."
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "clau", "config.toml")
}

var (
	modelKeyRe    = regexp.MustCompile(`^[a-z]+$`)
	effortKeyRe   = regexp.MustCompile(`^[1-9]$`)
	profileNameRe = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	prefixRe      = regexp.MustCompile(`^[a-z]$`)
)

type rawModel struct {
	Model   string `toml:"model"`
	Efforts *bool  `toml:"efforts"`
}

// rawProfile is a top-level [profiles.*] table, where claude is an alias
// of command.
type rawProfile struct {
	Model   string            `toml:"model"`
	Effort  string            `toml:"effort"`
	Flags   []string          `toml:"flags"`
	Env     map[string]string `toml:"env"`
	Command string            `toml:"command"`
	Claude  string            `toml:"claude"`
	Extends *string           `toml:"extends"`
}

// rawBase is rawProfile without extends: bases cannot chain, and the
// missing field makes `extends` inside [bases.*] an unknown-key error.
type rawBase struct {
	Model   string            `toml:"model"`
	Effort  string            `toml:"effort"`
	Flags   []string          `toml:"flags"`
	Env     map[string]string `toml:"env"`
	Command string            `toml:"command"`
	Claude  string            `toml:"claude"`
}

// rawToolProfile is rawProfile without the claude alias.
type rawToolProfile struct {
	Model   string            `toml:"model"`
	Effort  string            `toml:"effort"`
	Flags   []string          `toml:"flags"`
	Env     map[string]string `toml:"env"`
	Command string            `toml:"command"`
	Extends *string           `toml:"extends"`
}

// rawTool is one [tools.<name>] table. A nil field is an unset key.
type rawTool struct {
	Command      *string                   `toml:"command"`
	Prefix       *string                   `toml:"prefix"`
	DefaultModel *string                   `toml:"default_model"`
	Enabled      *bool                     `toml:"enabled"`
	Models       map[string]toml.Primitive `toml:"models"`
	Efforts      map[string]string         `toml:"efforts"`
	Profiles     map[string]rawToolProfile `toml:"profiles"`
	ModelFlag    any                       `toml:"model_flag"` // a string or an array of strings
	EffortFlag   any                       `toml:"effort_flag"`
	Args         []string                  `toml:"args"` // set or not: md.IsDefined
}

type rawConfig struct {
	Claude   string                    `toml:"claude"`
	Models   map[string]toml.Primitive `toml:"models"`
	Efforts  map[string]string         `toml:"efforts"`
	Bases    map[string]rawBase        `toml:"bases"`
	Profiles map[string]rawProfile     `toml:"profiles"`
	Tools    map[string]rawTool        `toml:"tools"`
}

func loadConfig(path string) (Config, error) {
	return applyConfigFile(defaultConfig(), path, false)
}

// modelsTable is the table a config file spells tool's model letters in.
func modelsTable(tool string) string {
	if tool == "claude" {
		return "[models]"
	}
	return "[tools." + tool + ".models]"
}

func cloneMap[V any](m map[string]V) map[string]V {
	out := make(map[string]V, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// flattenProfile fills child fields from base where the child leaves
// them unset: scalars fill in, flags concatenate base-first, env merges
// key-wise with the child winning. The result shares no slice or map
// storage with base, so later layers cannot mutate stored bases.
func flattenProfile(base, child Profile) Profile {
	out := child
	if out.Model == "" {
		out.Model = base.Model
	}
	if out.Effort == "" {
		out.Effort = base.Effort
	}
	if out.Command == "" {
		out.Command = base.Command
	}
	if len(base.Flags) > 0 {
		out.Flags = append(append([]string{}, base.Flags...), child.Flags...)
	}
	if len(base.Env) > 0 {
		env := cloneMap(base.Env)
		for k, v := range child.Env {
			env[k] = v
		}
		out.Env = env
	}
	return out
}

// applyConfigFile reads path and delegates to applyConfigData. A missing
// file returns cfg unchanged, nil error.
func applyConfigFile(cfg Config, path string, project bool) (Config, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return applyConfigData(cfg, path, data, project)
}

// applyConfigData decodes data and merges it over cfg, one tool at a
// time: models per key, profiles per name (wholesale) — each profile's
// extends flattened against the bases accumulated so far, then
// discarded — a non-empty efforts table replaces that ladder, and set
// scalars override. Bases replace per name. The top-level claude,
// [models] and [profiles] are the claude tool's. project marks a
// .clau.toml layer, which can't move a prefix the config below it has
// already handed out. path is used only to name errors, so a caller that
// must hash and apply the exact same bytes can read the file once and
// pass the bytes to both. The maps of the cfg argument are never mutated.
func applyConfigData(cfg Config, path string, data []byte, project bool) (Config, error) {
	var raw rawConfig
	md, err := toml.Decode(string(data), &raw)
	if err != nil {
		var pe toml.ParseError
		if errors.As(err, &pe) {
			return Config{}, fmt.Errorf("%s: %s", path, pe.ErrorWithPosition())
		}
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	layered, err := mergeLayer(cfg, md, raw, project)
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return layered, nil
}

// mergeLayer is applyConfigData after decoding.
func mergeLayer(cfg Config, md toml.MetaData, raw rawConfig, project bool) (Config, error) {
	if err := checkOneSpelling(md, raw); err != nil {
		return Config{}, err
	}
	below := cfg
	cfg.Bases = cloneMap(cfg.Bases)
	cfg.Tools = cloneMap(cfg.Tools)
	if len(raw.Efforts) > 0 {
		ladder, err := parseEfforts("", raw.Efforts)
		if err != nil {
			return Config{}, err
		}
		cfg.Efforts = ladder
	}
	for name, rb := range raw.Bases {
		if !profileNameRe.MatchString(name) {
			return Config{}, fmt.Errorf("invalid base name %q (want ^[a-z][a-z0-9-]*$)", name)
		}
		cfg.Bases[name] = Profile{
			Model: rb.Model, Effort: rb.Effort, Flags: rb.Flags,
			Env: rb.Env, Command: cmp.Or(rb.Command, rb.Claude),
		}
	}
	tools := claudeAliases(raw)
	var added []string
	for _, name := range sortedKeys(tools) {
		t, err := mergeTool(below, cfg.Bases, md, name, tools[name], project)
		if err != nil {
			return Config{}, err
		}
		if _, ok := below.Tools[name]; !ok {
			added = append(added, name)
		}
		cfg.Tools[name] = t
	}
	if undec := md.Undecoded(); len(undec) > 0 {
		keys := make([]string, len(undec))
		for i, k := range undec {
			keys[i] = k.String()
		}
		sort.Strings(keys)
		return Config{}, fmt.Errorf("unknown key(s): %v", keys)
	}
	for _, name := range added {
		if cfg.Tools[name].Prefix == "" {
			return Config{}, fmt.Errorf("[tools.%s]: user tools need a prefix", name)
		}
		if len(cfg.Tools[name].ModelFlag) == 0 {
			return Config{}, fmt.Errorf("[tools.%s]: user tools need a model_flag", name)
		}
	}
	if err := checkEfforts(cfg); err != nil {
		return Config{}, err
	}
	return cfg, checkPrefixes(cfg)
}

// checkEfforts rejects an effort set for a tool that takes none: the
// launch would drop it without a word. It runs on each merged layer, so
// a project file adding such a profile is caught too.
func checkEfforts(cfg Config) error {
	for _, name := range cfg.toolNames() {
		t := cfg.Tools[name]
		if t.takesEffort() {
			continue
		}
		why := fmt.Sprintf("tool %q takes no effort (no effort_flag)", name)
		if len(t.Efforts) > 0 {
			return fmt.Errorf("%s; remove [tools.%s.efforts]", why, name)
		}
		for _, pname := range sortedKeys(t.Profiles) {
			// Effort is already flattened, so a base's counts too.
			if effort := t.Profiles[pname].Effort; effort != "" {
				return fmt.Errorf("%s; profile %q sets effort %q", why, pname, effort)
			}
		}
	}
	return nil
}

// checkOneSpelling rejects a file that sets one claude setting under both
// its names. Presence counts, so an empty value still clashes.
func checkOneSpelling(md toml.MetaData, raw rawConfig) error {
	for _, alias := range []struct {
		top, tool, what string
	}{
		{"claude", "command", "claude and [tools.claude] command"},
		{"models", "models", "[models] and [tools.claude.models]"},
		{"profiles", "profiles", "[profiles] and [tools.claude.profiles]"},
	} {
		if md.IsDefined(alias.top) && md.IsDefined("tools", "claude", alias.tool) {
			return fmt.Errorf("%s are two names for one setting; keep one", alias.what)
		}
	}
	for _, kind := range []struct {
		table string
		names []string
	}{
		{"bases", sortedKeys(raw.Bases)},
		{"profiles", sortedKeys(raw.Profiles)},
	} {
		for _, name := range kind.names {
			if md.IsDefined(kind.table, name, "claude") && md.IsDefined(kind.table, name, "command") {
				return fmt.Errorf("[%s.%s] sets both claude and command, two names for its binary; keep one", kind.table, name)
			}
		}
	}
	return nil
}

// claudeAliases returns the file's [tools.*] tables with the top-level
// claude, [models] and [profiles] folded into the claude tool's.
// checkOneSpelling has ruled out a clash. An empty top-level claude
// stays a no-op.
func claudeAliases(raw rawConfig) map[string]rawTool {
	tools := cloneMap(raw.Tools)
	if raw.Claude == "" && raw.Models == nil && raw.Profiles == nil {
		return tools
	}
	ct := tools["claude"]
	if raw.Claude != "" {
		ct.Command = &raw.Claude
	}
	if raw.Models != nil {
		ct.Models = raw.Models
	}
	if raw.Profiles != nil {
		ct.Profiles = make(map[string]rawToolProfile, len(raw.Profiles))
		for name, rp := range raw.Profiles {
			ct.Profiles[name] = rawToolProfile{
				Model: rp.Model, Effort: rp.Effort, Flags: rp.Flags, Env: rp.Env,
				Command: cmp.Or(rp.Command, rp.Claude), Extends: rp.Extends,
			}
		}
	}
	tools["claude"] = ct
	return tools
}

// mergeTool applies one [tools.<name>] table over below's tool of that
// name; a name below lacks is a new user tool. Profiles extend bases.
func mergeTool(below Config, bases map[string]Profile, md toml.MetaData, name string, rt rawTool, project bool) (Tool, error) {
	if !profileNameRe.MatchString(name) {
		return Tool{}, fmt.Errorf("invalid tool name %q (want ^[a-z][a-z0-9-]*$)", name)
	}
	table := "[tools." + name + "]"
	t, exists := below.Tools[name]
	if exists {
		t = cloneTool(t)
	} else {
		t = Tool{
			Name: name, Kind: kindFlag, Command: name, Enabled: true,
			Models: map[string]ModelSpec{}, Profiles: map[string]Profile{},
		}
	}
	if t.Kind != kindFlag {
		for _, key := range []string{"model_flag", "effort_flag", "args"} {
			if md.IsDefined("tools", name, key) {
				return Tool{}, fmt.Errorf("%s %s: %s is built in; its flags aren't configurable", table, key, name)
			}
		}
	}
	if rt.Command != nil {
		if *rt.Command == "" {
			return Tool{}, fmt.Errorf("%s: empty command", table)
		}
		t.Command = *rt.Command
	}
	if rt.DefaultModel != nil {
		if *rt.DefaultModel == "" {
			return Tool{}, fmt.Errorf("%s: empty default_model", table)
		}
		t.DefaultModel = *rt.DefaultModel
	}
	if rt.Enabled != nil {
		t.OffInProject = project && t.Enabled && !*rt.Enabled
		t.Enabled = *rt.Enabled
	}
	if rt.Prefix != nil {
		prefix := *rt.Prefix
		if !prefixRe.MatchString(prefix) {
			return Tool{}, fmt.Errorf("%s prefix %q must be one lowercase letter", table, prefix)
		}
		// Links and dispatch follow the global prefixes, so a project
		// file can't move one or take one, even a disabled tool's.
		if project && exists {
			return Tool{}, fmt.Errorf("%s prefix can't be set in a project file; set it in the global config", table)
		}
		if project {
			for _, other := range below.toolNames() {
				if below.Tools[other].Prefix == prefix {
					return Tool{}, fmt.Errorf("%s prefix %q: the global config gives it to %s", table, prefix, other)
				}
			}
		}
		t.Prefix = prefix
	}
	var err error
	if rt.ModelFlag != nil {
		if t.ModelFlag, err = flagSpellings(table+" model_flag", rt.ModelFlag); err != nil {
			return Tool{}, err
		}
	}
	if rt.EffortFlag != nil {
		if t.EffortFlag, err = flagSpellings(table+" effort_flag", rt.EffortFlag); err != nil {
			return Tool{}, err
		}
	}
	if md.IsDefined("tools", name, "args") {
		t.Args = rt.Args
	}
	who := toolLabel(name)
	if err := parseModels(md, who, rt.Models, t.Models); err != nil {
		return Tool{}, err
	}
	if len(rt.Efforts) > 0 {
		if t.Efforts, err = parseEfforts(who, rt.Efforts); err != nil {
			return Tool{}, err
		}
	}
	if err := parseProfiles(who, bases, rt.Profiles, t.Profiles); err != nil {
		return Tool{}, err
	}
	return t, nil
}

// toolLabel names tool in its models, efforts and profiles errors. The
// claude tool's errors read as they did before tools existed.
func toolLabel(tool string) string {
	if tool == "claude" {
		return ""
	}
	return tool + " "
}

// flagSpellings reads a model_flag or effort_flag value: one flag
// spelling, or an array of them. what names the key in errors.
func flagSpellings(what string, value any) ([]string, error) {
	var spellings []string
	switch v := value.(type) {
	case string:
		if v == "" {
			return nil, fmt.Errorf("%s is empty", what)
		}
		spellings = []string{v}
	case []any:
		if len(v) == 0 {
			return nil, fmt.Errorf("%s is empty", what)
		}
		for _, entry := range v {
			s, ok := entry.(string)
			if !ok {
				return nil, fmt.Errorf("%s: want a string or an array of strings", what)
			}
			spellings = append(spellings, s)
		}
	default:
		return nil, fmt.Errorf("%s: want a string or an array of strings", what)
	}
	for _, s := range spellings {
		if s == "" {
			return nil, fmt.Errorf("%s has an empty entry", what)
		}
		if !strings.HasPrefix(s, "-") {
			return nil, fmt.Errorf("%s %q must start with \"-\"", what, s)
		}
	}
	return spellings, nil
}

// parseModels reads a models table into into, per key. who labels the
// errors (see toolLabel).
func parseModels(md toml.MetaData, who string, raw map[string]toml.Primitive, into map[string]ModelSpec) error {
	for key, prim := range raw {
		if !modelKeyRe.MatchString(key) {
			return fmt.Errorf("invalid %smodel key %q (lowercase letters only)", who, key)
		}
		var name string
		if err := md.PrimitiveDecode(prim, &name); err == nil {
			if name == "" {
				return fmt.Errorf("%smodel %q: empty model name", who, key)
			}
			into[key] = ModelSpec{Model: name, Efforts: true}
			continue
		}
		var rm rawModel
		if err := md.PrimitiveDecode(prim, &rm); err != nil {
			return fmt.Errorf("%smodel %q: %w", who, key, err)
		}
		if rm.Model == "" {
			return fmt.Errorf("%smodel %q: missing model name", who, key)
		}
		spec := ModelSpec{Model: rm.Model, Efforts: true}
		if rm.Efforts != nil {
			spec.Efforts = *rm.Efforts
		}
		into[key] = spec
	}
	return nil
}

// parseEfforts reads an efforts table into a new ladder. who labels the
// errors (see toolLabel).
func parseEfforts(who string, raw map[string]string) (map[string]string, error) {
	ladder := make(map[string]string, len(raw))
	for key, level := range raw {
		if !effortKeyRe.MatchString(key) {
			return nil, fmt.Errorf("invalid %seffort key %q (single digit 1-9)", who, key)
		}
		if level == "" {
			return nil, fmt.Errorf("%seffort %q: empty level", who, key)
		}
		ladder[key] = level
	}
	return ladder, nil
}

// parseProfiles reads a profiles table into into, each profile replacing
// its namesake wholesale. extends flattens against bases; naming another
// profile, in this file or in into, gets its own error. who labels the
// errors (see toolLabel).
func parseProfiles(who string, bases map[string]Profile, raw map[string]rawToolProfile, into map[string]Profile) error {
	for name, rp := range raw {
		if !profileNameRe.MatchString(name) {
			return fmt.Errorf("invalid %sprofile name %q (want ^[a-z][a-z0-9-]*$)", who, name)
		}
		p := Profile{
			Model: rp.Model, Effort: rp.Effort, Flags: rp.Flags,
			Env: rp.Env, Command: rp.Command,
		}
		if rp.Extends != nil {
			parent := *rp.Extends
			if parent == "" {
				return fmt.Errorf("%sprofile %q: empty extends", who, name)
			}
			base, ok := bases[parent]
			if !ok {
				_, inFile := raw[parent]
				_, inCfg := into[parent]
				if inFile || inCfg {
					return fmt.Errorf("%sprofile %q: extends %q, which is a profile; extends references [bases]", who, name, parent)
				}
				return fmt.Errorf("%sprofile %q: extends unknown base %q", who, name, parent)
			}
			p = flattenProfile(base, p)
			p.Extends = parent
		}
		into[name] = p
	}
	return nil
}

// checkPrefixes reports two enabled tools sharing a prefix.
func checkPrefixes(cfg Config) error {
	owner := map[string]string{}
	for _, name := range cfg.toolNames() {
		t := cfg.Tools[name]
		if !t.Enabled {
			continue
		}
		if first, ok := owner[t.Prefix]; ok {
			return fmt.Errorf("prefix %q is used by both %s and %s", t.Prefix, first, name)
		}
		owner[t.Prefix] = name
	}
	return nil
}
