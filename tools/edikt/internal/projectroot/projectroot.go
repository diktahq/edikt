// Package projectroot is the one place that decides where an edikt project
// begins: the nearest directory, walking up from a starting point, that holds
// .edikt/config.yaml, excluding the global config directory ($EDIKT_HOME,
// otherwise $HOME/.edikt), including symlink aliases. Callers include
// compaction recovery, `doctor --contract-state`, `phasea plan` and
// `gov reextract`. It is NOT the only finder in the binary: cmd/verify.go keeps
// its own, used by `verify`, `sidecar approve` and `dev hookcorpus`; those
// commands do not go through this package.
package projectroot

import (
	"os"
	"path/filepath"
)

// Find walks up from dir looking for .edikt/config.yaml and returns the
// directory that holds .edikt/. found is false when no ancestor (dir included)
// has a project config distinct from the global config; callers decide what
// "no project" means for them.
func Find(dir string) (root string, found bool) {
	globalDir := os.Getenv("EDIKT_HOME")
	if globalDir == "" {
		globalDir = filepath.Join(os.Getenv("HOME"), ".edikt")
	}
	globalDir = resolvedOrClean(globalDir)
	for {
		configDir := filepath.Join(dir, ".edikt")
		if resolvedOrClean(configDir) != globalDir {
			if _, err := os.Stat(filepath.Join(configDir, "config.yaml")); err == nil {
				return dir, true
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

func resolvedOrClean(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return filepath.Clean(path)
}

// FindFromCwd is Find starting at the working directory. err is non-nil only
// when the working directory cannot be read.
func FindFromCwd() (root string, found bool, err error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", false, err
	}
	root, found = Find(cwd)
	return root, found, nil
}
