package codexhooks

import (
	"errors"
	"strings"

	"github.com/diktahq/edikt/tools/edikt/internal/protectedset"
)

var errMalformedPatch = errors.New("malformed patch envelope")

// ExtractPatchTargets inspects patch metadata only. It never parses a shell
// command, and added/deleted/context content cannot supply metadata lines.
func ExtractPatchTargets(command string) (targets []string, envelope bool, err error) {
	text := strings.ReplaceAll(command, "\r\n", "\n")
	lines := strings.Split(strings.TrimSpace(text), "\n")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "*** Begin Patch") || strings.HasPrefix(trimmed, "*** End Patch") {
			envelope = true
		}
	}
	if !envelope {
		return nil, false, nil
	}
	bad := func() ([]string, bool, error) { return nil, true, errMalformedPatch }
	if len(lines) < 3 || lines[0] != "*** Begin Patch" || lines[len(lines)-1] != "*** End Patch" {
		return bad()
	}
	operation := ""
	moved, body := false, false
	for _, line := range lines[1 : len(lines)-1] {
		if strings.HasPrefix(line, "*** ") {
			if line == "*** End of File" && operation == "Update" {
				body = true
				continue
			}
			found := false
			for _, op := range []string{"Add File", "Update File", "Delete File", "Move to"} {
				prefix := "*** " + op + ": "
				if !strings.HasPrefix(line, prefix) {
					continue
				}
				path := strings.TrimPrefix(line, prefix)
				if !protectedset.ValidPath(path) || strings.TrimSpace(path) == "" {
					return bad()
				}
				if op == "Move to" {
					if operation != "Update" || moved || body {
						return bad()
					}
					moved = true
				} else {
					operation = strings.TrimSuffix(op, " File")
					moved, body = false, false
				}
				targets = append(targets, path)
				found = true
				break
			}
			if !found {
				return bad()
			}
			continue
		}
		if operation == "" {
			return bad()
		}
		if line == "" {
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(line), "***") {
			return bad()
		}
		if operation == "Delete" {
			return bad()
		}
		if operation == "Add" && !strings.HasPrefix(line, "+") {
			return bad()
		}
		if operation == "Update" && !strings.ContainsRune(" +-@", rune(line[0])) {
			return bad()
		}
		body = true
	}
	if len(targets) == 0 {
		return bad()
	}
	return targets, true, nil
}
