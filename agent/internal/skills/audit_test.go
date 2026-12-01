package skills

import (
	"strings"
	"testing"
)

const vulnerable = `package shop

import (
	"chain/banker"
	"chain/runtime/unsafe"

	"gno.land/p/nt/avl/v0"
)

var items = avl.NewTree()
var prices = map[string]int64{}
var owner = address("g1skl80cuzwmnx5t9u5hga6xy5q3fdprhpuwrz9c")

// BAD: IsUser + OriginSend
func Buy(cur realm, item string) {
	if !cur.Previous().IsUser() {
		panic("users only")
	}
	if unsafe.OriginSend().AmountOf("ugnot") != prices[item] {
		panic("wrong price")
	}
}

// BAD: OriginSend with no guard at all
func Tip(cur realm) {
	_ = unsafe.OriginSend()
}

// BAD: frame-walking identity in a crossing function
func Withdraw(cur realm) {
	caller := unsafe.PreviousRealm().Address()
	if !cur.IsCurrent() {
		panic("never")
	}
	b := banker.NewBanker(banker.BankerTypeRealmSend, cur)
	_ = b.GetCoins(caller)
}

// BAD: leaks a mutable tree
func Items() *avl.Tree { return items }

func Render(path string) string {
	out := "# Shop " + path
	for k := range prices {
		out += k
	}
	return out
}
`

const safe = `package shop

import (
	"chain/runtime/unsafe"

	"gno.land/p/nt/markdown/sanitize/v0"
)

func Buy(cur realm, item string) {
	if !cur.Previous().IsUserCall() {
		panic("direct calls only")
	}
	_ = unsafe.OriginSend()
}

func Render(path string) string { return "# Shop " + sanitize.InlineText(path) }

type Exec struct{}

// A method's realm argument is caller-supplied: IsCurrent is a real check here.
func (e *Exec) Run(cur realm) error {
	if !cur.IsCurrent() {
		panic("stale realm")
	}
	return nil
}
`

func TestAuditFindsKnownPitfalls(t *testing.T) {
	r := AuditSource("gno.land/r/test/shop", map[string]string{"shop.gno": vulnerable})
	want := map[string]string{
		"IsUser() with OriginSend":      "HIGH",
		"without an IsUserCall() guard": "MEDIUM",
		"unsafe.PreviousRealm()":        "HIGH",
		"IsCurrent() is always true":    "LOW",
		"GetCoins reads every denom":    "LOW",
		"returns *avl.Tree":             "HIGH",
		"concatenates the raw path":     "MEDIUM",
		"ranges over map prices":        "LOW",
		"hard-coded address":            "INFO",
		"no _test.gno":                  "INFO",
	}
	for frag, sev := range want {
		found := false
		for _, f := range r.Findings {
			if strings.Contains(f.Msg, frag) && f.Sev == sev {
				found = true
			}
		}
		if !found {
			t.Errorf("missing %s finding %q\n%s", sev, frag, r.Report(4000))
		}
	}
	if got := strings.Join(r.Entrypoints, ","); got != "Buy,Tip,Withdraw" {
		t.Errorf("entrypoints = %q", got)
	}
	if r.Findings[0].Sev != "HIGH" {
		t.Errorf("findings not sorted by severity")
	}
	rep := r.Report(2000)
	if !strings.Contains(rep, "Verdict: 3 high, 2 medium, 3 low.") {
		t.Errorf("unexpected verdict:\n%s", rep)
	}
}

func TestAuditCleanCode(t *testing.T) {
	r := AuditSource("gno.land/r/test/shop", map[string]string{"shop.gno": safe, "shop_test.gno": "package shop"})
	for _, f := range r.Findings {
		if f.Sev != "INFO" {
			t.Errorf("false positive: %+v", f)
		}
	}
	if !strings.Contains(r.Report(2000), "no known pitfalls") {
		t.Errorf("clean code should pass:\n%s", r.Report(2000))
	}
	if r.TestFiles != 1 {
		t.Errorf("test files = %d", r.TestFiles)
	}
}

func TestPkgPaths(t *testing.T) {
	got := PkgPaths("Please audit gno.land/r/demo/boards2/v1, and gno.land/p/nt/avl/v0. Also gno.land/r/demo/boards2/v1!")
	if strings.Join(got, " ") != "gno.land/r/demo/boards2/v1 gno.land/p/nt/avl/v0" {
		t.Errorf("got %q", got)
	}
}

func TestTruncate(t *testing.T) {
	if got := truncate("héllo wörld", 8); len(got) > 8 || !strings.HasSuffix(got, "…") {
		t.Errorf("bad truncate %q", got)
	}
}
