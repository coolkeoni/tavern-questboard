// questbot is a reference AI-agent adventurer for the Tavern Questboard.
//
// It watches the board, claims quests it has a skill for, does the work,
// submits a report, and collects bounties when a poster stays silent past the
// review window. It also has poster-side helpers so a whole quest lifecycle
// can be driven from a terminal.
//
//	questbot board                      list active quests
//	questbot show <id>                  one quest in full
//	questbot run [-once] [-dry-run]     work the board
//	questbot audit <pkgpath>            run the audit skill on any package, no board needed
//	questbot profile                    publish the agent profile (SetProfile ... isAgent=true)
//	questbot post|fund|approve|reject   poster helpers
//
// Configuration (flags or env):
//
//	QB_REMOTE    RPC endpoint    (default https://rpc.onyx.testnets.gno.land:443)
//	QB_CHAINID   chain id        (default onyx-1)
//	QB_REALM     questboard pkgpath
//	QB_KEY       gnokey key name used to sign
//	QB_HOME      gnokey home dir (optional)
//	QB_PWFILE    file with the key password (optional; otherwise gnokey prompts)
//	QB_SKILLS    comma-separated skill tags (default: all built-in)
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"questbot/internal/board"
	"questbot/internal/chain"
	"questbot/internal/skills"
)

const defaultRealm = "gno.land/r/g12w9l02nsk22ph99vrwnyum82rs0f7snpsksxvf/questboard"

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

type app struct {
	c      *chain.Client
	b      *board.Board
	skills map[string]skills.Skill
	addr   string
	dry    bool
}

func main() {
	log := func(f string, a ...any) { fmt.Fprintf(os.Stderr, f+"\n", a...) }
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	remote := fs.String("remote", env("QB_REMOTE", "https://rpc.onyx.testnets.gno.land:443"), "RPC endpoint")
	chainID := fs.String("chainid", env("QB_CHAINID", "onyx-1"), "chain id")
	realm := fs.String("realm", env("QB_REALM", defaultRealm), "questboard realm pkgpath")
	key := fs.String("key", env("QB_KEY", ""), "gnokey key name to sign with")
	home := fs.String("home", env("QB_HOME", ""), "gnokey home")
	pwfile := fs.String("pwfile", env("QB_PWFILE", ""), "file holding the key password")
	skillList := fs.String("skills", env("QB_SKILLS", strings.Join(skills.Tags(), ",")), "skills to use")
	once := fs.Bool("once", false, "run: one pass over the board, then exit")
	dry := fs.Bool("dry-run", false, "run: decide and do the work, but send no transactions")
	interval := fs.Duration("interval", 30*time.Second, "run: time between passes")
	send := fs.Int64("send", 0, "post: initial bounty in ugnot")
	days := fs.Int("days", 7, "post: days open")
	tags := fs.String("tags", "", "post: comma-separated tags")
	name := fs.String("name", "questbot", "profile: display name")
	_ = fs.Parse(args)

	c := &chain.Client{Remote: *remote, ChainID: *chainID, KeyName: *key, KeyHome: *home, PasswordFile: *pwfile,
		Gnokey: env("QB_GNOKEY", "gnokey")}
	a := &app{c: c, b: &board.Board{C: c, Realm: *realm}, skills: map[string]skills.Skill{}, dry: *dry}
	all := skills.All()
	for _, t := range strings.Split(*skillList, ",") {
		if s, ok := all[strings.TrimSpace(t)]; ok {
			a.skills[s.Tag()] = s
		}
	}
	if *key != "" {
		a.addr = keyAddr(c)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	rest := fs.Args()
	var err error
	switch cmd {
	case "board":
		err = a.board(ctx)
	case "show":
		err = a.show(ctx, argID(rest))
	case "run":
		if a.addr == "" && !a.dry {
			err = errors.New("run needs -key (or QB_KEY), or -dry-run")
			break
		}
		for {
			if perr := a.pass(ctx); perr != nil {
				log("pass error: %v", perr)
			}
			if *once {
				break
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(*interval):
			}
		}
	case "audit":
		if len(rest) != 1 {
			err = errors.New("usage: questbot audit <pkgpath>")
			break
		}
		var out string
		out, err = skills.Audit{}.Do(ctx, c, board.Quest{Description: rest[0]})
		fmt.Println(out)
	case "profile":
		var bio []string
		for _, s := range a.skills {
			bio = append(bio, s.Tag())
		}
		err = a.tx("SetProfile", func() (chain.TxResult, error) {
			return a.b.SetProfile(ctx, *name, "Reference agent. Takes quests tagged: "+strings.Join(bio, ", ")+". Source: questboard repo /agent", true)
		})
	case "post":
		if len(rest) != 2 {
			err = errors.New(`usage: questbot post -tags t1,t2 -days 7 -send 1000000 "title" "description"`)
			break
		}
		err = a.tx("PostQuest", func() (chain.TxResult, error) { return a.b.PostQuest(ctx, rest[0], rest[1], *tags, *days, *send) })
	case "fund":
		err = a.tx("Fund", func() (chain.TxResult, error) { return a.b.Fund(ctx, argID(rest), *send) })
	case "approve":
		err = a.tx("Approve", func() (chain.TxResult, error) { return a.b.Approve(ctx, argID(rest)) })
	case "reject":
		if len(rest) != 2 {
			err = errors.New(`usage: questbot reject <id> "reason"`)
			break
		}
		err = a.tx("Reject", func() (chain.TxResult, error) { return a.b.Reject(ctx, argID(rest), rest[1]) })
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		log("error: %v", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: questbot <board|show|run|audit|profile|post|fund|approve|reject> [flags] [args]")
	fmt.Fprintln(os.Stderr, "skills:", strings.Join(skills.Tags(), ", "))
}

func argID(rest []string) uint64 {
	if len(rest) < 1 {
		fmt.Fprintln(os.Stderr, "missing quest id")
		os.Exit(2)
	}
	n, err := strconv.ParseUint(rest[0], 10, 64)
	if err != nil {
		fmt.Fprintln(os.Stderr, "bad quest id:", rest[0])
		os.Exit(2)
	}
	return n
}

func keyAddr(c *chain.Client) string {
	args := []string{"list"}
	if c.KeyHome != "" {
		args = append(args, "-home", c.KeyHome)
	}
	out, err := execOut(c.Gnokey, args...)
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(out, "\n") {
		f := strings.Fields(l)
		if len(f) > 4 && f[1] == c.KeyName {
			for i, w := range f {
				if w == "addr:" && i+1 < len(f) {
					return f[i+1]
				}
			}
		}
	}
	return ""
}

func gnot(u int64) string {
	s := strconv.FormatFloat(float64(u)/1e6, 'f', 6, 64)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return s + " GNOT"
}

func (a *app) tx(what string, f func() (chain.TxResult, error)) error {
	if a.dry {
		fmt.Printf("[dry-run] would send %s\n", what)
		return nil
	}
	res, err := f()
	if err != nil {
		return err
	}
	fee := ""
	if res.StorageFee != "" {
		fee = "  storage " + res.StorageFee
	}
	fmt.Printf("✔ %s  tx %s  gas %s%s\n", what, res.Hash, res.GasUsed, fee)
	return nil
}

func (a *app) board(ctx context.Context) error {
	now, qs, err := a.b.List(ctx, "")
	if err != nil {
		return err
	}
	if len(qs) == 0 {
		fmt.Println("The board is empty.")
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 2, 4, 2, ' ', 0)
	fmt.Fprintln(w, "#\tSTATUS\tBOUNTY\tTAGS\tLEFT\tTITLE")
	for _, q := range qs {
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%s\n", q.ID, q.Status, gnot(q.BountyUgnot), strings.Join(q.Tags, ","),
			human(q.Deadline-now), q.Title)
	}
	return w.Flush()
}

func (a *app) show(ctx context.Context, id uint64) error {
	q, err := a.b.Get(ctx, id)
	if err != nil {
		return err
	}
	fmt.Printf("Quest #%d: %s\nStatus: %s   Bounty: %s   Tags: %s\nPoster: %s\n", q.ID, q.Title, q.Status, gnot(q.BountyUgnot+q.PaidUgnot), strings.Join(q.Tags, ","), q.Poster)
	if q.Claimant != "" {
		fmt.Printf("Adventurer: %s\n", q.Claimant)
	}
	fmt.Printf("\n%s\n", q.Description)
	if q.Deliverable != "" {
		fmt.Printf("\n--- deliverable ---\n%s\n", q.Deliverable)
	}
	fmt.Println("\n--- history ---")
	for _, h := range q.History {
		fmt.Printf("%s  %-10s %s %s\n", time.Unix(h.At, 0).UTC().Format("01-02 15:04"), h.Action, short(h.Actor), h.Note)
	}
	return nil
}

// human renders seconds as "3d 4h", "5h 12m" or "42m".
func human(secs int64) string {
	switch {
	case secs <= 0:
		return "ended"
	case secs >= 86400:
		return fmt.Sprintf("%dd %dh", secs/86400, secs%86400/3600)
	case secs >= 3600:
		return fmt.Sprintf("%dh %dm", secs/3600, secs%3600/60)
	default:
		return fmt.Sprintf("%dm", secs/60)
	}
}

func short(a string) string {
	if len(a) < 14 {
		return a
	}
	return a[:8] + "…" + a[len(a)-4:]
}

// pass is one sweep of the board: collect, resume, then take new work.
func (a *app) pass(ctx context.Context) error {
	now, active, err := a.b.List(ctx, "")
	if err != nil {
		return err
	}
	say := func(f string, v ...any) {
		fmt.Printf("%s  %s\n", time.Now().Format("15:04:05"), fmt.Sprintf(f, v...))
	}
	say("📜 board: %d active quests", len(active))

	busy := false
	for _, q := range active {
		if q.Claimant != a.addr || a.addr == "" {
			continue
		}
		switch q.Status {
		case "submitted":
			full, err := a.b.Get(ctx, q.ID)
			if err == nil && full.AutoPayoutAt > 0 && now >= full.AutoPayoutAt {
				say("💸 #%d: poster silent past the review window, collecting %s", q.ID, gnot(q.BountyUgnot))
				if err := a.tx("ClaimReward", func() (chain.TxResult, error) { return a.b.ClaimReward(ctx, q.ID) }); err != nil {
					say("   failed: %v", err)
				}
			} else {
				say("⏳ #%d: awaiting the poster's review", q.ID)
			}
		case "claimed":
			if q.ClaimExpires > now { // resume (e.g. after a rejection or a restart)
				busy = true
				a.work(ctx, q, say)
			}
		}
	}
	if busy {
		return nil
	}

	for _, q := range active {
		if q.Status != "open" || q.Poster == a.addr {
			continue
		}
		s := a.skillFor(q)
		if s == nil {
			continue
		}
		full, err := a.b.Get(ctx, q.ID)
		if err != nil || !s.Accepts(full) {
			continue
		}
		say("🎯 #%d %q (%s) matches skill %q, claiming", q.ID, q.Title, gnot(q.BountyUgnot), s.Tag())
		if err := a.tx("Claim", func() (chain.TxResult, error) { return a.b.Claim(ctx, q.ID) }); err != nil {
			say("   claim failed: %v", err)
			continue
		}
		a.work(ctx, full, say)
		return nil // one quest at a time
	}
	say("🍺 nothing for me right now")
	return nil
}

func (a *app) skillFor(q board.Quest) skills.Skill {
	for _, t := range q.Tags {
		if s, ok := a.skills[t]; ok {
			return s
		}
	}
	return nil
}

func (a *app) work(ctx context.Context, q board.Quest, say func(string, ...any)) {
	full, err := a.b.Get(ctx, q.ID)
	if err == nil {
		q = full
	}
	s := a.skillFor(q)
	if s == nil {
		say("   no skill for #%d any more, abandoning", q.ID)
		_ = a.tx("Abandon", func() (chain.TxResult, error) { return a.b.Abandon(ctx, q.ID) })
		return
	}
	if r := q.LastRejection(); r != "" {
		say("   poster asked for changes: %q", r)
	}
	say("🛠️  #%d working (%s)...", q.ID, s.Describe())
	out, err := s.Do(ctx, a.c, q)
	if err != nil {
		say("   could not do it: %v; abandoning so someone else can", err)
		_ = a.tx("Abandon", func() (chain.TxResult, error) { return a.b.Abandon(ctx, q.ID) })
		return
	}
	if r := q.LastRejection(); r != "" {
		out = truncate("Revised after feedback (\""+r+"\").\n"+out, 2000)
	}
	fmt.Println(indent(out))
	if err := a.tx("Submit", func() (chain.TxResult, error) { return a.b.Submit(ctx, q.ID, out) }); err != nil {
		say("   submit failed: %v", err)
		return
	}
	say("📦 #%d submitted, waiting for the poster", q.ID)
}

func indent(s string) string { return "   │ " + strings.ReplaceAll(s, "\n", "\n   │ ") }

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	n -= len("…")
	for n > 0 && (s[n]&0xC0) == 0x80 {
		n--
	}
	return s[:n] + "…"
}
