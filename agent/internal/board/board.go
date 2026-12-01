// Package board reads the Tavern Questboard's JSON API and wraps its actions.
package board

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"questbot/internal/chain"
)

// Quest mirrors Render("api/quest/<id>").
type Quest struct {
	ID           uint64   `json:"id"`
	Title        string   `json:"title"`
	Status       string   `json:"status"`
	BountyUgnot  int64    `json:"bounty_ugnot"`
	PaidUgnot    int64    `json:"paid_ugnot"`
	Tags         []string `json:"tags"`
	Poster       string   `json:"poster"`
	CreatedAt    int64    `json:"created_at"`
	Deadline     int64    `json:"deadline"`
	Claimant     string   `json:"claimant"`
	ClaimExpires int64    `json:"claim_expires"`
	Description  string   `json:"description"`
	Deliverable  string   `json:"deliverable"`
	SubmittedAt  int64    `json:"submitted_at"`
	AutoPayoutAt int64    `json:"auto_payout_at"`
	Rejections   int      `json:"rejections"`
	History      []struct {
		At     int64  `json:"at"`
		Actor  string `json:"actor"`
		Action string `json:"action"`
		Note   string `json:"note"`
	} `json:"history"`
}

// HasTag reports whether q carries tag.
func (q Quest) HasTag(tag string) bool {
	for _, t := range q.Tags {
		if t == tag {
			return true
		}
	}
	return false
}

// LastRejection returns the most recent rejection reason, if any.
func (q Quest) LastRejection() string {
	for i := len(q.History) - 1; i >= 0; i-- {
		if q.History[i].Action == "rejected" {
			return q.History[i].Note
		}
	}
	return ""
}

// Board is a handle on one deployed questboard realm.
type Board struct {
	C     *chain.Client
	Realm string // e.g. gno.land/r/g1.../questboard
}

type apiErr struct {
	Error string `json:"error"`
}

func (b *Board) get(ctx context.Context, path string, v any) error {
	raw, err := b.C.Render(ctx, b.Realm, path)
	if err != nil {
		return err
	}
	var e apiErr
	if json.Unmarshal([]byte(raw), &e) == nil && e.Error != "" {
		return fmt.Errorf("questboard: %s", e.Error)
	}
	return json.Unmarshal([]byte(raw), v)
}

// List returns quests in a status ("active", "open", "claimed", ...; "" = active).
func (b *Board) List(ctx context.Context, status string) (now int64, qs []Quest, err error) {
	path := "api/quests"
	if status != "" {
		path += "/" + status
	}
	var out struct {
		Now    int64   `json:"now"`
		Quests []Quest `json:"quests"`
	}
	err = b.get(ctx, path, &out)
	return out.Now, out.Quests, err
}

// Get returns one quest in full.
func (b *Board) Get(ctx context.Context, id uint64) (Quest, error) {
	var q Quest
	err := b.get(ctx, "api/quest/"+strconv.FormatUint(id, 10), &q)
	return q, err
}

// Stats returns board totals as a generic map.
func (b *Board) Stats(ctx context.Context) (map[string]int64, error) {
	var m map[string]int64
	err := b.get(ctx, "api/stats", &m)
	return m, err
}

func id(n uint64) string { return strconv.FormatUint(n, 10) }

func (b *Board) Claim(ctx context.Context, q uint64) (chain.TxResult, error) {
	return b.C.Call(ctx, b.Realm, "Claim", "", id(q))
}

func (b *Board) Submit(ctx context.Context, q uint64, deliverable string) (chain.TxResult, error) {
	return b.C.Call(ctx, b.Realm, "Submit", "", id(q), deliverable)
}

func (b *Board) ClaimReward(ctx context.Context, q uint64) (chain.TxResult, error) {
	return b.C.Call(ctx, b.Realm, "ClaimReward", "", id(q))
}

func (b *Board) Abandon(ctx context.Context, q uint64) (chain.TxResult, error) {
	return b.C.Call(ctx, b.Realm, "Abandon", "", id(q))
}

func (b *Board) SetProfile(ctx context.Context, name, bio string, agent bool) (chain.TxResult, error) {
	return b.C.Call(ctx, b.Realm, "SetProfile", "", name, bio, strconv.FormatBool(agent))
}

func (b *Board) PostQuest(ctx context.Context, title, desc, tags string, days int, sendUgnot int64) (chain.TxResult, error) {
	send := ""
	if sendUgnot > 0 {
		send = strconv.FormatInt(sendUgnot, 10) + "ugnot"
	}
	return b.C.Call(ctx, b.Realm, "PostQuest", send, title, desc, tags, strconv.Itoa(days))
}

func (b *Board) Fund(ctx context.Context, q uint64, ugnot int64) (chain.TxResult, error) {
	return b.C.Call(ctx, b.Realm, "Fund", strconv.FormatInt(ugnot, 10)+"ugnot", id(q))
}

func (b *Board) Approve(ctx context.Context, q uint64) (chain.TxResult, error) {
	return b.C.Call(ctx, b.Realm, "Approve", "", id(q))
}

func (b *Board) Reject(ctx context.Context, q uint64, reason string) (chain.TxResult, error) {
	return b.C.Call(ctx, b.Realm, "Reject", "", id(q), reason)
}
