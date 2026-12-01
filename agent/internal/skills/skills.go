// Package skills holds what questbot can actually do. A skill takes a quest
// and returns a deliverable; the board only ever sees the deliverable text.
package skills

import (
	"context"
	"regexp"
	"sort"

	"questbot/internal/board"
	"questbot/internal/chain"
)

// Skill completes one kind of quest.
type Skill interface {
	Tag() string                // the quest tag this skill answers to
	Describe() string           // one line for --help and the profile bio
	Accepts(q board.Quest) bool // cheap pre-check before claiming
	Do(ctx context.Context, c *chain.Client, q board.Quest) (string, error)
}

// All returns every built-in skill, keyed by tag.
func All() map[string]Skill {
	m := map[string]Skill{}
	for _, s := range []Skill{Audit{}, Uptime{}} {
		m[s.Tag()] = s
	}
	return m
}

// Tags returns the built-in tags, sorted.
func Tags() []string {
	var t []string
	for k := range All() {
		t = append(t, k)
	}
	sort.Strings(t)
	return t
}

var rePkg = regexp.MustCompile(`gno\.land/[pr]/[A-Za-z0-9_][A-Za-z0-9_./-]*[A-Za-z0-9_]`)

// PkgPaths extracts gno.land package paths mentioned in text, deduplicated.
func PkgPaths(text string) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range rePkg.FindAllString(text, -1) {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	n -= len("…")
	for n > 0 && (s[n]&0xC0) == 0x80 { // cut on a rune boundary
		n--
	}
	return s[:n] + "…"
}
