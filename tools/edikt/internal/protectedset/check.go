package protectedset

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/diktahq/edikt/tools/edikt/internal/hook/adapter"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

const HooksPath = ".codex/hooks.json"

var pathPattern = regexp.MustCompile(`^[\pL\pM\pN\pP\pS /]+$`)
var ErrPath = errors.New("invalid or unresolvable target")

// ValidPath excludes controls and invalid UTF-8 before any filesystem lookup.
func ValidPath(path string) bool {
	return len(path) > 0 && len(path) <= 4096 && utf8.ValidString(path) && pathPattern.MatchString(path)
}

// PathKey compares canonical Unicode forms with full Unicode case folding.
func PathKey(path string) string { return norm.NFC.String(cases.Fold().String(norm.NFC.String(path))) }

// Resolve follows links through the deepest existing ancestor. Keep dot-dot
// components until AFTER link resolution: link/../file need not mean ./file.
func Resolve(root, target string) (string, error) {
	if !ValidPath(root) || !filepath.IsAbs(root) || !ValidPath(target) {
		return "", ErrPath
	}
	path := target
	if !filepath.IsAbs(path) {
		path = root + string(filepath.Separator) + path
	}
	var tail []string
	for {
		_, err := os.Lstat(path)
		if err == nil {
			real, err := filepath.EvalSymlinks(path)
			if err != nil {
				return "", ErrPath
			}
			for i := len(tail) - 1; i >= 0; i-- {
				real = filepath.Join(real, tail[i])
			}
			if !ValidPath(real) {
				return "", ErrPath
			}
			return real, nil
		}
		if !os.IsNotExist(err) {
			return "", ErrPath
		}
		cut := strings.LastIndex(path, string(filepath.Separator))
		if cut < 0 || path == string(filepath.Separator) {
			return "", ErrPath
		}
		tail = append(tail, path[cut+1:])
		path = path[:cut]
		if path == "" {
			path = string(filepath.Separator)
		}
	}
}

type Match struct {
	Protected bool
	Path      string // validated repository-relative display path; empty outside it
}

type cachedMatch struct {
	match Match
	err   error
}

// Checker caches only within one invocation. No cache survives a tool call
// that could replace a link or managed file, and no repository scan is needed.
type Checker struct {
	root  string
	cache map[string]cachedMatch
}

func NewChecker(root string) *Checker {
	return &Checker{root: root, cache: make(map[string]cachedMatch)}
}

func (c *Checker) Check(target string) (Match, error) {
	if hit, ok := c.cache[target]; ok {
		return hit.match, hit.err
	}
	match, err := Default.check(c.root, target)
	c.cache[target] = cachedMatch{match, err}
	return match, err
}

func (d *Definition) check(root, target string) (Match, error) {
	real, err := Resolve(root, target)
	if err != nil {
		return Match{}, err
	}
	canonicalRoot, err := Resolve(root, root)
	if err != nil {
		return Match{}, err
	}
	key, rootKey := PathKey(real), PathKey(canonicalRoot)
	var match Match
	rel, err := filepath.Rel(rootKey, key)
	if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		match.Path = filepath.ToSlash(rel)
		// Prefer the filesystem spelling for diagnostics; the comparison key
		// also supports case/Unicode aliases of the repository root.
		if display, err := filepath.Rel(canonicalRoot, real); err == nil && display != ".." && !strings.HasPrefix(display, ".."+string(filepath.Separator)) {
			match.Path = filepath.ToSlash(display)
		}
	}
	if rel == HooksPath {
		match.Protected = true
		return match, nil
	}
	resolveKey := func(path string) string {
		resolved, err := Resolve(root, path)
		if err != nil {
			return ""
		}
		return PathKey(resolved)
	}
	if !inScopeResolved(key, rootKey, resolveKey) {
		return match, nil
	}
	base := filepath.Base(key)
	if d.GeneratedPath(key) || d.WhollyCompiled(key) ||
		base == adapter.SettingsFileKey {
		match.Protected = true
		return match, nil
	}
	// Legacy governance sources are in scope only while they actually carry
	// managed regions. Never turn ordinary source records into generated output.
	info, err := os.Stat(real)
	if os.IsNotExist(err) {
		return match, nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return Match{}, ErrPath
	}
	f, err := os.Open(real)
	if err != nil {
		return Match{}, ErrPath
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 2<<20))
	if err != nil {
		return Match{}, ErrPath
	}
	match.Protected = len(Regions(string(data))) > 0
	return match, nil
}
