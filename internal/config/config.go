// Package config manages ~/.englessias configuration, atomic file I/O, and locks.
package config

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// SourceSpec describes a configured JSONL transcript glob source (string or object).
type SourceSpec struct {
	Name    string `json:"name,omitempty"`
	Glob    string `json:"glob,omitempty"`
	Pattern string `json:"pattern,omitempty"`
	asStr   bool
}

// EffectivePattern returns the non-empty glob pattern for this source.
func (s SourceSpec) EffectivePattern() string {
	return cmp.Or(strings.TrimSpace(s.Glob), strings.TrimSpace(s.Pattern))
}

// MarshalJSON preserves compact string representation when unnamed.
func (s SourceSpec) MarshalJSON() ([]byte, error) {
	if s.asStr || (s.Name == "" && s.Pattern == "" && s.Glob != "") {
		return json.Marshal(s.EffectivePattern())
	}
	type alias SourceSpec
	return json.Marshal(alias(s))
}

// UnmarshalJSON accepts either a string glob or an object with glob/pattern and optional name.
func (s *SourceSpec) UnmarshalJSON(data []byte) error {
	var str string
	if json.Unmarshal(data, &str) == nil {
		s.Glob, s.asStr = strings.TrimSpace(str), true
		return nil
	}
	type alias SourceSpec
	var obj alias
	if err := json.Unmarshal(data, &obj); err != nil {
		return err
	}
	*s = SourceSpec{Name: strings.TrimSpace(obj.Name), Glob: strings.TrimSpace(obj.Glob), Pattern: strings.TrimSpace(obj.Pattern)}
	return nil
}

// Config holds englessias user configuration stored at ~/.englessias/config.json.
type Config struct {
	Version               int          `json:"version"`
	Languages             []string     `json:"languages"`
	MaxHintsPerPrompt     int          `json:"max_hints_per_prompt"`
	MaxHintChars          int          `json:"max_hint_chars"`
	AllowInlineMemory     bool         `json:"allow_inline_memory"`
	SkipPrefixes          []string     `json:"skip_prefixes,omitempty"` // openings of robot prompts that get no hints
	HistorySources        []SourceSpec `json:"history_sources"`
	HistorySourcesInvalid bool         `json:"-"`
}

// DefaultConfig returns clean default settings.
func DefaultConfig() Config {
	return Config{Version: 1, Languages: []string{"ru", "en"}, MaxHintsPerPrompt: 3, MaxHintChars: 650, HistorySources: []SourceSpec{}}
}

var envVarRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`\$\{([^}]+)\}|\$([A-Za-z_][A-Za-z0-9_]*)|%([A-Za-z_][A-Za-z0-9_]*)%`)
})

// expandEnvVars expands $VAR, ${VAR}, and Windows %VAR% references when present in the environment.
func expandEnvVars(s string) string {
	if !strings.ContainsAny(s, "$%") {
		return s
	}
	return envVarRe().ReplaceAllStringFunc(s, func(m string) string {
		name := m[1:]
		if m[0] == '%' {
			name = m[1 : len(m)-1]
		} else if m[1] == '{' {
			name = m[2 : len(m)-1]
		}
		if val, ok := os.LookupEnv(name); ok {
			return val
		}
		return m
	})
}

// ExpandHome expands environment variables ($VAR, ${VAR}, %VAR%) and a leading "~" or "~/".
func ExpandHome(path string) string {
	path = expandEnvVars(path)
	if path == "" || path[0] != '~' {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}
	if path == "~" {
		return home
	}
	if len(path) >= 2 && (path[1] == '/' || path[1] == '\\') {
		return filepath.Join(home, path[2:])
	}
	return path
}

// DataDir returns ~/.englessias or $ENGLESSIAS_HOME when set.
func DataDir() string {
	if override := strings.TrimSpace(os.Getenv("ENGLESSIAS_HOME")); override != "" {
		return ExpandHome(override)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".englessias")
	}
	return ".englessias"
}

// ResolveBase returns base if non-empty, otherwise DataDir().
func ResolveBase(base string) string {
	if strings.TrimSpace(base) != "" {
		return ExpandHome(base)
	}
	return DataDir()
}

// EnsureDataDir creates the data directory with 0700 permissions.
func EnsureDataDir(base string) (string, error) {
	root := ResolveBase(base)
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	_ = os.Chmod(root, 0o700)
	return root, nil
}

// AtomicWriteFile writes data atomically via a same-directory temp file with strict permissions.
func AtomicWriteFile(target string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(target)+".*.tmp")
	if err != nil {
		return err
	}
	tmpName, ok := tmp.Name(), false
	defer func() {
		if !ok {
			_ = os.Remove(tmpName)
		}
	}()
	_, werr := tmp.Write(data)
	_ = tmp.Sync()
	if err := cmp.Or(werr, tmp.Close()); err != nil {
		return err
	}
	_ = os.Chmod(tmpName, mode)
	if err := os.Rename(tmpName, target); err != nil {
		return err
	}
	ok = true
	_ = os.Chmod(target, mode)
	return nil
}

// AtomicWriteJSON marshals v with 2-space indent + trailing newline and writes atomically (0600).
func AtomicWriteJSON(target string, v any) error {
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return AtomicWriteFile(target, append(out, '\n'), 0o600)
}

// AppendFile appends data to path, creating parent dirs (0700) and enforcing mode.
func AppendFile(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	_ = os.Chmod(filepath.Dir(path), 0o700)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	err = cmp.Or(werr, f.Close())
	_ = os.Chmod(path, mode)
	return err
}

func decodeField[T any](top map[string]json.RawMessage, key string, valid func(T) bool, dst *T) {
	var val T
	if raw, ok := top[key]; ok && json.Unmarshal(raw, &val) == nil && (valid == nil || valid(val)) {
		*dst = val
	}
}

// Load reads config.json from base (or DataDir). When strict is true, corrupt JSON returns an error.
func Load(base string, strict bool) (Config, error) {
	cfg, cfgPath := DefaultConfig(), filepath.Join(ResolveBase(base), "config.json")
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || !strict {
			return cfg, nil
		}
		return cfg, fmt.Errorf("failed reading config %s: %w", cfgPath, err)
	}
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil || top == nil {
		if strict {
			return cfg, fmt.Errorf("corrupt config file %s: expected JSON object", cfgPath)
		}
		return cfg, nil
	}
	decodeField(top, "version", func(v int) bool { return v > 0 }, &cfg.Version)
	decodeField(top, "languages", func(v []string) bool { return len(v) > 0 }, &cfg.Languages)
	decodeField(top, "max_hints_per_prompt", func(v int) bool { return v > 0 }, &cfg.MaxHintsPerPrompt)
	decodeField(top, "max_hint_chars", func(v int) bool { return v >= 80 }, &cfg.MaxHintChars)
	decodeField(top, "allow_inline_memory", nil, &cfg.AllowInlineMemory)
	decodeField(top, "skip_prefixes", nil, &cfg.SkipPrefixes)
	if v, ok := top["history_sources"]; ok {
		if t := strings.TrimSpace(string(v)); t != "" && t != "null" {
			var list []SourceSpec
			if json.Unmarshal(v, &list) != nil {
				cfg.HistorySourcesInvalid = true
			} else {
				cfg.HistorySources = list
			}
		}
	}
	return cfg, nil
}

// Save writes config.json atomically under an advisory file lock with 0600 permissions.
func Save(cfg Config, base string) (string, error) {
	root, err := EnsureDataDir(base)
	if err != nil {
		return "", err
	}
	def := DefaultConfig()
	if cfg.Version <= 0 {
		cfg.Version = def.Version
	}
	if len(cfg.Languages) == 0 {
		cfg.Languages = def.Languages
	}
	if cfg.MaxHintsPerPrompt <= 0 {
		cfg.MaxHintsPerPrompt = def.MaxHintsPerPrompt
	}
	if cfg.MaxHintChars < 80 {
		cfg.MaxHintChars = def.MaxHintChars
	}
	if cfg.HistorySources == nil {
		cfg.HistorySources = def.HistorySources
	}
	cfgPath := filepath.Join(root, "config.json")
	return cfgPath, WithFileLock(filepath.Join(root, ".config.lock"), func() error {
		return AtomicWriteJSON(cfgPath, cfg)
	})
}
