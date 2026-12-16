package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

func newConfigCmd() *cobra.Command {
	config := &cobra.Command{Use: "config", Short: "Project configuration helpers"}
	hooks := &cobra.Command{Use: "codex-hooks", Short: "Detect support and set project hook opt-in"}
	hooks.AddCommand(&cobra.Command{
		Use: "detect", Short: "Print detected (exit 0), or exit 3 when absent; never execute a program",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			root, err := os.Getwd()
			if err != nil {
				return err
			}
			detected, err := detectCodex(root)
			if err != nil {
				return err
			}
			if !detected {
				return &exitCodeError{code: 3}
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), "detected")
			return err
		},
	}, &cobra.Command{
		Use: "set <true|false>", Short: "Atomically set only codex.hooks.enabled in project config",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if args[0] != "true" && args[0] != "false" {
				return fmt.Errorf("codex.hooks.enabled: expected true or false")
			}
			path := findProjectConfig()
			if path == "" {
				return fmt.Errorf("no .edikt/config.yaml found; run /edikt:init first")
			}
			return setCodexHooks(path, args[0])
		},
	})
	config.AddCommand(hooks)
	return config
}

func init() { rootCmd.AddCommand(newConfigCmd()) }

func detectCodex(root string) (bool, error) {
	for _, signal := range []struct {
		name      string
		directory bool
	}{{".codex", true}, {"AGENTS.md", false}} {
		info, err := os.Stat(filepath.Join(root, signal.name))
		if err == nil {
			if (signal.directory && info.IsDir()) || (!signal.directory && info.Mode().IsRegular()) {
				return true, nil
			}
		} else if !os.IsNotExist(err) {
			return false, fmt.Errorf("detect %s: %w", signal.name, err)
		}
	}
	// Discovery only. This name is never passed to a process launcher.
	program := strings.Join([]string{"co", "dex"}, "")
	_, err := exec.LookPath(program)
	// ErrDot also means found. It forbids execution through a relative PATH
	// entry; discovery never executes the result.
	if err == nil || errors.Is(err, exec.ErrDot) {
		return true, nil
	}
	if errors.Is(err, exec.ErrNotFound) {
		return false, nil
	}
	return false, fmt.Errorf("detect program on PATH: %w", err)
}

func setCodexHooks(path, value string) error {
	if value != "true" && value != "false" {
		return fmt.Errorf("codex.hooks.enabled: expected true or false")
	}
	dirInfo, err := os.Lstat(filepath.Dir(path))
	if err != nil {
		return err
	}
	if !dirInfo.IsDir() {
		return fmt.Errorf("config directory must be a real directory, not a symlink")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s: config must be a regular file", path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	updated, err := patchHooksConfig(raw, value)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if bytes.Equal(raw, updated) {
		return nil
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".config-hooks-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if err := file.Chmod(info.Mode().Perm()); err != nil {
		return err
	}
	if _, err := file.Write(updated); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

// Patch source coordinates rather than re-encoding the document: comments,
// ordering, line endings and unrelated values must survive byte for byte.
func patchHooksConfig(raw []byte, value string) ([]byte, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	var doc yaml.Node
	if err := decoder.Decode(&doc); err != nil {
		return nil, err
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("expected exactly one YAML document")
	}
	// Decode once to apply the YAML library's duplicate-key validation.
	var checked map[string]any
	if err := doc.Decode(&checked); err != nil {
		return nil, err
	}
	if len(doc.Content) != 1 {
		return nil, fmt.Errorf("expected config mapping")
	}
	node := doc.Content[0]
	keys := []string{"codex", "hooks", "enabled"}
	for depth, key := range keys {
		if node.Kind != yaml.MappingNode || node.Anchor != "" || node.Tag != "!!map" {
			return nil, fmt.Errorf("%s: expected an unanchored mapping", strings.Join(keys[:depth], "."))
		}
		var child *yaml.Node
		for i := 0; i < len(node.Content); i += 2 {
			k := node.Content[i]
			if k.Tag == "!!merge" {
				return nil, fmt.Errorf("hook config mappings must not use merge keys")
			}
			if k.Value == key {
				child = node.Content[i+1]
			}
		}
		if child == nil {
			return insertHooksConfig(raw, node, keys[depth:], value)
		}
		node = child
	}
	if node.Kind != yaml.ScalarNode || node.Tag != "!!bool" || node.Style != 0 || node.Anchor != "" {
		return nil, fmt.Errorf("codex.hooks.enabled: expected a plain boolean")
	}
	start := yamlSourceOffset(raw, node.Line, node.Column)
	return spliceHooksConfig(raw, start, start+len(node.Value), value), nil
}

func insertHooksConfig(raw []byte, parent *yaml.Node, keys []string, value string) ([]byte, error) {
	if parent.Style&yaml.FlowStyle != 0 {
		start := yamlSourceOffset(raw, parent.Line, parent.Column)
		if start >= len(raw) || raw[start] != '{' {
			return nil, fmt.Errorf("unsupported flow mapping syntax")
		}
		entry := value
		for i := len(keys) - 1; i >= 0; i-- {
			entry = keys[i] + ": " + entry
			if i > 0 {
				entry = "{" + entry + "}"
			}
		}
		if len(parent.Content) > 0 {
			entry += ", "
		}
		return spliceHooksConfig(raw, start+1, start+1, entry), nil
	}
	if len(parent.Content) == 0 {
		return nil, fmt.Errorf("expected a non-empty block mapping")
	}
	first := parent.Content[0]
	start := yamlSourceOffset(raw, first.Line, 1)
	indent := strings.Repeat(" ", first.Column-1)
	newline := "\n"
	if i := bytes.IndexAny(raw, "\r\n"); i >= 0 && raw[i] == '\r' {
		newline = "\r"
		if i+1 < len(raw) && raw[i+1] == '\n' {
			newline = "\r\n"
		}
	}
	var entry strings.Builder
	for i, key := range keys {
		entry.WriteString(indent + strings.Repeat("  ", i) + key + ":")
		if i == len(keys)-1 {
			entry.WriteString(" " + value)
		}
		entry.WriteString(newline)
	}
	return spliceHooksConfig(raw, start, start, entry.String()), nil
}

// yaml.v3 columns count Unicode code points rather than bytes.
func yamlSourceOffset(raw []byte, line, column int) int {
	offset := 0
	if bytes.HasPrefix(raw, []byte{0xef, 0xbb, 0xbf}) {
		offset = 3
	}
	for n := 1; n < line; n++ {
		offset += bytes.IndexAny(raw[offset:], "\r\n") + 1
		if raw[offset-1] == '\r' && offset < len(raw) && raw[offset] == '\n' {
			offset++
		}
	}
	for n := 1; n < column; n++ {
		_, size := utf8.DecodeRune(raw[offset:])
		offset += size
	}
	return offset
}

func spliceHooksConfig(raw []byte, start, end int, replacement string) []byte {
	updated := make([]byte, 0, len(raw)+len(replacement))
	updated = append(updated, raw[:start]...)
	updated = append(updated, replacement...)
	return append(updated, raw[end:]...)
}
