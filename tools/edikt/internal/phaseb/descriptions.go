package phaseb

import (
	"fmt"
	"os"
	"strings"

	"github.com/diktahq/edikt/tools/edikt/internal/parse"
	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
)

// topicDescription uses approved text verbatim, otherwise labels the topic
// with its sorted active record ids and the first record's title. Pending
// proposals are deliberately outside this function's inputs.
func topicDescription(g *topicGroup, pairs []sidecar.Pair, approved string) (string, error) {
	if approved != "" {
		return approved, nil
	}
	first := g.Sources[0] // groupByTopic sorts sources and creates no empty group.
	title := ""
	for _, p := range pairs {
		if p.Sidecar == nil || p.Sidecar.Topic != g.Name || p.ArtifactID != first {
			continue
		}
		// In-memory callers may supply only sidecars, without source paths.
		if p.ParentPath == "" {
			break
		}
		data, err := os.ReadFile(p.ParentPath)
		if err != nil {
			return "", fmt.Errorf("topic %s title: read %s: %w", g.Name, p.ParentPath, err)
		}
		// Malformed frontmatter leaves the optional title to the heading fallback.
		if doc, err := parse.LoadDocumentBytes(p.ParentPath, data); err == nil {
			title = doc.Frontmatter.Title
		}
		if title == "" {
			for _, line := range strings.Split(parse.StripFrontmatter(string(data)), "\n") {
				if strings.HasPrefix(line, "# ") {
					title = strings.TrimSpace(strings.TrimPrefix(line, "# "))
					break
				}
			}
		}
		break
	}
	return fmt.Sprintf("Rules from %s: %s", strings.Join(g.Sources, ", "), title), nil
}
