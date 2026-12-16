package protectedset

import "regexp"

type Region struct {
	Start, End int
	Name       string
}

var (
	sentinelStartRe = regexp.MustCompile(`(?m)^\[edikt:(?:start|([a-z][a-z0-9-]*):start)\]:\s*#(?:\s.*)?$`)
	sentinelEndRe   = regexp.MustCompile(`(?m)^\[edikt:(?:end|([a-z][a-z0-9-]*):end)\]:\s*#(?:\s.*)?$`)
)

func Regions(text string) []Region {
	type marker struct {
		pos  int
		name string
	}
	var starts, ends []marker
	for _, m := range sentinelStartRe.FindAllStringSubmatchIndex(text, -1) {
		starts = append(starts, marker{pos: m[0], name: groupOrEmpty(text, m)})
	}
	for _, m := range sentinelEndRe.FindAllStringSubmatchIndex(text, -1) {
		ends = append(ends, marker{pos: m[1], name: groupOrEmpty(text, m)})
	}
	used := make(map[int]bool)
	var out []Region
	for _, s := range starts {
		for i, e := range ends {
			if used[i] || e.pos <= s.pos || e.name != s.name {
				continue
			}
			used[i] = true
			out = append(out, Region{Start: s.pos, End: e.pos, Name: s.name})
			break
		}
	}
	return out
}

func groupOrEmpty(text string, m []int) string {
	if len(m) >= 4 && m[2] >= 0 {
		return text[m[2]:m[3]]
	}
	return ""
}
