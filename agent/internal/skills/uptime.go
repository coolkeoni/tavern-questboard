package skills

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"questbot/internal/board"
	"questbot/internal/chain"
)

// Uptime checks that the realms a quest names are deployed and render, and
// reports size, title and response time for each page.
type Uptime struct{}

func (Uptime) Tag() string      { return "uptime" }
func (Uptime) Describe() string { return "checks that named realms are live and render cleanly" }
func (Uptime) Accepts(q board.Quest) bool {
	return len(PkgPaths(q.Description+" "+q.Title)) > 0
}

func (Uptime) Do(ctx context.Context, c *chain.Client, q board.Quest) (string, error) {
	targets := PkgPaths(q.Description + " " + q.Title)
	if len(targets) == 0 {
		return "", errors.New("quest names no gno.land package")
	}
	if len(targets) > 8 {
		targets = targets[:8]
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Uptime check at %s on %s:\n", time.Now().UTC().Format("2006-01-02 15:04 UTC"), c.ChainID)
	up := 0
	for _, p := range targets {
		start := time.Now()
		out, err := c.Render(ctx, p, "")
		ms := time.Since(start).Milliseconds()
		if err != nil {
			files, ferr := c.Files(ctx, p)
			if ferr == nil && len(files) > 0 {
				fmt.Fprintf(&b, "- DEPLOYED, NO RENDER %s (%d files): %s\n", p, len(files), truncate(err.Error(), 120))
				continue
			}
			fmt.Fprintf(&b, "- DOWN %s: %s\n", p, truncate(err.Error(), 120))
			continue
		}
		up++
		fmt.Fprintf(&b, "- UP %s · %d bytes · %d links · %dms · title: %q\n", p, len(out), strings.Count(out, "]("), ms, title(out))
	}
	fmt.Fprintf(&b, "Result: %d/%d up.", up, len(targets))
	return truncate(b.String(), 2000), nil
}

func title(md string) string {
	for _, l := range strings.Split(md, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "#") {
			return truncate(strings.TrimSpace(strings.TrimLeft(l, "#")), 60)
		}
	}
	return ""
}
