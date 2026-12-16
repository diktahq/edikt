package cmd

// doctor_route_health.go checks whether compiled directives reach their
// intended files and whether path globs load a topic too broadly.
//
// DEAD GLOB. A sidecar `paths:` glob that matches no file in the project
// scopes nothing. The delivery map carries it, the topic file's scope comment
// lists it, compile exits zero — and the directive never loads when the files
// the author meant are edited. A wrong path used to skip delivery silently.
//
// NO ROUTE. An active record with directives that no surface carries: not the
// ambient core, not a topic file, not a skill package. It is compiled and
// counted and read by nobody.
//
// These are silent failures, so the check also refuses the opposite mistake: it
// says "not run" — never a clean line — when there is no compiled governance
// to judge, or when what it needs cannot be read.
//
// THE MATCHER IS THE DELIVERY MAP'S. globmatch.Match is what MatchGoverning
// and verify-diff use; a second glob implementation here would let this check
// call a glob live that delivery calls dead, or the reverse.

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/diktahq/edikt/tools/edikt/internal/globmatch"
	"github.com/diktahq/edikt/tools/edikt/internal/govrun"
	"github.com/diktahq/edikt/tools/edikt/internal/hookmatch"
	"github.com/diktahq/edikt/tools/edikt/internal/pathsproposal"
	"github.com/diktahq/edikt/tools/edikt/internal/phaseb"
	"github.com/diktahq/edikt/tools/edikt/internal/sidecar"
	"github.com/diktahq/edikt/tools/edikt/internal/surfaces"
)

// routeHealthShown is how many findings are printed before "and N more". It is
// the cap the neighbouring delivery checks use (doctor_output_gaps.go,
// doctor_surface_budget.go), not a new number.
const routeHealthShown = 8

// runRouteHealthCheck reports dead and over-broad path globs and active records
// that reach no surface. It returns warning classes and whether the check
// ran. When it did not run it has already said so, with the reason.
func runRouteHealthCheck(projectRoot string, out io.Writer) (warnCount int, ran bool) {
	notRun := func(reason string) (int, bool) {
		fmt.Fprintf(out, "  NOTE: route check not run — %s\n", reason)
		return 0, false
	}

	manifestPath := filepath.Join(projectRoot, surfaces.ManifestRelPath)
	if _, err := os.Stat(manifestPath); err != nil {
		if os.IsNotExist(err) {
			return notRun("no compiled governance (no " + surfaces.ManifestRelPath + "); run `edikt gov compile`")
		}
		return notRun(fmt.Sprintf("cannot read %s: %v", surfaces.ManifestRelPath, err))
	}
	manifest, err := surfaces.Load(projectRoot)
	if err != nil {
		return notRun(err.Error())
	}

	dmRaw, err := os.ReadFile(hookmatch.DeliveryMapPath(projectRoot))
	if err != nil {
		return notRun(fmt.Sprintf("cannot read the delivery map: %v", err))
	}
	var dm struct {
		Globs map[string][]struct {
			ID      string `yaml:"id"`
			Topic   string `yaml:"topic"`
			Surface string `yaml:"surface"`
		} `yaml:"globs"`
	}
	if err := yaml.Unmarshal(dmRaw, &dm); err != nil {
		return notRun(fmt.Sprintf("the delivery map does not parse: %v", err))
	}
	type routeEntry struct{ topic, surface string }
	routes := map[string][]routeEntry{}
	for _, entries := range dm.Globs {
		for _, e := range entries {
			if id, ok := artifactIDFrom(e.ID); ok {
				routes[id] = append(routes[id], routeEntry{e.Topic, e.Surface})
			}
		}
	}

	pairs, err := sidecar.Discover(projectRoot, govrun.GovernanceDirs(projectRoot))
	if err != nil {
		return notRun(fmt.Sprintf("cannot read the governance directories: %v", err))
	}
	var active []sidecar.Pair
	for _, p := range pairs {
		if p.Skip {
			continue
		}
		if excluded, _ := sidecar.StatusExcluded(p.Kind, p.ParentPath); excluded {
			continue
		}
		if p.LoadErr != nil {
			return notRun(fmt.Sprintf("cannot read sidecar %s: %v", p.SidecarPath, p.LoadErr))
		}
		if p.Sidecar == nil {
			continue
		}
		active = append(active, p)
	}

	// A. Dead globs, each distinct (glob, record) once.
	type globFinding struct{ glob, id string }
	var dead []globFinding
	seen := map[globFinding]bool{}
	topicGlobs := map[string]map[string]bool{}
	recordTopics := map[string]string{}
	scoped := 0
	var files []string
	filesLoaded := false
	for _, p := range active {
		sc := p.Sidecar
		recordTopics[p.ArtifactID] = sc.Topic
		if topicGlobs[sc.Topic] == nil {
			topicGlobs[sc.Topic] = map[string]bool{}
		}
		globs := append([]string(nil), sc.Paths...)
		for _, d := range sc.Directives {
			globs = append(globs, d.Paths...)
		}
		for _, d := range sc.Prohibitions {
			globs = append(globs, d.Paths...)
		}
		for _, g := range globs {
			topicGlobs[sc.Topic][g] = true
			f := globFinding{g, p.ArtifactID}
			if seen[f] {
				continue
			}
			seen[f] = true
			scoped++
			if !filesLoaded {
				files, err = pathsproposal.EnumerateFiles(projectRoot)
				if err != nil {
					return notRun(fmt.Sprintf("cannot list the project's files: %v", err))
				}
				filesLoaded = true
			}
			live := false
			for _, file := range files {
				if globmatch.Match(g, file) {
					live = true
					break
				}
			}
			if !live {
				dead = append(dead, f)
			}
		}
	}
	sort.Slice(dead, func(i, j int) bool {
		if dead[i].id != dead[j].id {
			return dead[i].id < dead[j].id
		}
		return dead[i].glob < dead[j].glob
	})

	// Over-broad shares use a separate, tracked-only denominator. In particular,
	// an untracked checkout must not dilute a glob's share. The dead-glob walk
	// above still sees the same project files as before.
	type broadFinding struct {
		globFinding
		percent int
	}
	var broad []broadFinding
	c := exec.Command("git", "ls-files", "-z")
	c.Dir = projectRoot
	trackedRaw, gitErr := c.Output()
	switch {
	case gitErr != nil:
		fmt.Fprintf(out, "  NOTE: over-broad glob check not run — cannot list tracked files with git ls-files: %v\n", gitErr)
	case len(trackedRaw) == 0:
		fmt.Fprintln(out, "  NOTE: over-broad glob check not run — no git-tracked files")
	default:
		tracked := strings.Split(strings.TrimSuffix(string(trackedRaw), "\x00"), "\x00")
		for f := range seen {
			if len(topicGlobs[recordTopics[f.id]]) == 1 {
				continue
			}
			matched := 0
			for _, file := range tracked {
				if globmatch.Match(f.glob, file) {
					matched++
				}
			}
			if matched*5 >= len(tracked) {
				broad = append(broad, broadFinding{f, matched * 100 / len(tracked)})
			}
		}
	}
	sort.Slice(broad, func(i, j int) bool {
		if broad[i].id != broad[j].id {
			return broad[i].id < broad[j].id
		}
		return broad[i].glob < broad[j].glob
	})

	// B. Active records with directives that no surface carries.
	_, coreErr := manifest.Resolve(surfaces.KindAmbientCore, "")
	var unrouted []string
	for _, p := range active {
		sc := p.Sidecar
		if len(sc.Directives)+len(sc.Prohibitions) == 0 {
			continue
		}
		reached := strings.HasPrefix(p.ArtifactID, "INV-") && coreErr == nil
		entries := routes[p.ArtifactID]
		for _, e := range entries {
			if reached {
				break
			}
			kind := surfaces.KindTopicFile
			if e.surface == phaseb.SurfaceSkill {
				kind = surfaces.KindSkillPackage
			}
			if e.surface == phaseb.SurfaceUnrouted {
				continue
			}
			if _, err := manifest.Resolve(kind, e.topic); err == nil {
				reached = true
			}
		}
		if !reached && len(entries) == 0 {
			// No glob routes it. Compile retires a topic to its skill
			// package when any non-invariant record is pathless
			// (phaseb/merge.go:580, 617-632), so the skill package is that
			// record's carrier and the topic has no topic file. The
			// topic-file branch below is defensive, for a manifest compile
			// did not write.
			if _, err := manifest.Resolve(surfaces.KindTopicFile, sc.Topic); err == nil {
				reached = true
			} else if !manifestHasTopicFile(manifest, sc.Topic) {
				if _, err := manifest.Resolve(surfaces.KindSkillPackage, sc.Topic); err == nil {
					reached = true
				}
			}
		}
		if !reached {
			unrouted = append(unrouted, p.ArtifactID)
		}
	}
	sort.Strings(unrouted)

	if scoped == 0 {
		fmt.Fprintln(out, "  NOTE: route check: no active record declares paths: — nothing was scoped, so no glob was tested")
	}

	if len(dead) > 0 {
		fmt.Fprintf(out, "  WARN: %d path glob(s) match no file:\n", len(dead))
		for i, f := range dead {
			if i == routeHealthShown {
				fmt.Fprintf(out, "    ... and %d more\n", len(dead)-routeHealthShown)
				break
			}
			fmt.Fprintf(out, "    dead: %q (%s)\n", f.glob, f.id)
		}
		warnCount++
	}
	if len(unrouted) > 0 {
		fmt.Fprintf(out, "  WARN: %d active record(s) reach no surface:\n", len(unrouted))
		for i, id := range unrouted {
			if i == routeHealthShown {
				fmt.Fprintf(out, "    ... and %d more\n", len(unrouted)-routeHealthShown)
				break
			}
			fmt.Fprintf(out, "    unrouted: %s\n", id)
		}
		warnCount++
	}
	if len(broad) > 0 {
		fmt.Fprintf(out, "  WARN: %d over-broad path glob(s):\n", len(broad))
		for i, f := range broad {
			if i == routeHealthShown {
				fmt.Fprintf(out, "    ... and %d more\n", len(broad)-routeHealthShown)
				break
			}
			fmt.Fprintf(out, "    over-broad path glob %q (%s) matches %d%% of tracked files\n", f.glob, f.id, f.percent)
		}
		warnCount++
	}
	return warnCount, true
}

// manifestHasTopicFile reports whether the manifest lists a topic file for the
// topic, whether or not it still resolves on disk.
func manifestHasTopicFile(m *surfaces.Manifest, topic string) bool {
	for _, e := range m.Entries {
		if e.Kind == surfaces.KindTopicFile && e.Topic == topic {
			return true
		}
	}
	return false
}
