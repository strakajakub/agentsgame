package main

import (
	"math/rand/v2"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

// ---- Polls -------------------------------------------------------------------------------------
// One engine for every vote of the traitors mode. Targets are always stored as player ids;
// towards clients an agent is addressed by its agent code, a person by the player id.

const (
	PollReveal     = "reveal"      // chain reward: which agent gets unmasked (truth or lie)
	PollRevealTrue = "reveal_true" // puzzle A: always truthful
	PollImmunity   = "immunity"    // puzzle B
	PollOracle     = "oracle"
	PollTrial      = "trial"
	PollMurder     = "murder" // traitors only
	PollFake       = "fake"   // traitors only: who gets framed after a sabotaged chain
	PollBonus      = "bonus"  // traitors only: extra murder of a faithful who showed them his identity
)

func pollTargetType(kind string) string {
	switch kind {
	case PollTrial, PollMurder, PollFake, PollBonus:
		return "player"
	}
	return "agent"
}

func pollForTraitors(kind string) bool {
	return kind == PollMurder || kind == PollFake || kind == PollBonus
}

type trPoll struct {
	ID         int64
	EventID    int64
	Round      int
	Kind       string
	Status     string
	Candidates []int64
	Runoff     bool
	ResultID   int64
}

func scanPoll(s scanner) (*trPoll, error) {
	p := &trPoll{}
	var cand string
	if err := s.Scan(&p.ID, &p.EventID, &p.Round, &p.Kind, &p.Status, &cand, &p.Runoff, &p.ResultID); err != nil {
		return nil, err
	}
	for _, x := range strings.Split(cand, ",") {
		if id, err := strconv.ParseInt(x, 10, 64); err == nil {
			p.Candidates = append(p.Candidates, id)
		}
	}
	return p, nil
}

const pollCols = "id, event_id, round, kind, status, candidates, runoff, COALESCE(result_id, 0)"

func (a *App) openPoll(eventID int64, round int, kind string, candidates []int64, runoff bool) int64 {
	var parts []string
	for _, id := range candidates {
		parts = append(parts, strconv.FormatInt(id, 10))
	}
	res, err := a.db.Exec("INSERT INTO tr_polls(event_id, round, kind, candidates, runoff, created_at) VALUES(?, ?, ?, ?, ?, ?)",
		eventID, round, kind, strings.Join(parts, ","), runoff, now())
	if err != nil {
		return 0
	}
	id, _ := res.LastInsertId()
	return id
}

func (a *App) openPollOf(eventID int64, kind string) *trPoll {
	p, err := scanPoll(a.db.QueryRow("SELECT "+pollCols+" FROM tr_polls WHERE event_id = ? AND kind = ? AND status = 'open' ORDER BY id DESC LIMIT 1", eventID, kind))
	if err != nil {
		return nil
	}
	return p
}

func (a *App) openPolls(eventID int64) []*trPoll {
	rows, err := a.db.Query("SELECT "+pollCols+" FROM tr_polls WHERE event_id = ? AND status = 'open' ORDER BY id", eventID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []*trPoll
	for rows.Next() {
		if p, err := scanPoll(rows); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// candidates are the living players a poll may target.
func (a *App) candidates(p *trPoll) []*Player {
	side := ""
	if p.Kind == PollMurder || p.Kind == PollBonus {
		side = SideFaithful
	}
	var out []*Player
	for _, pl := range a.living(p.EventID, side) {
		if len(p.Candidates) > 0 {
			found := false
			for _, id := range p.Candidates {
				found = found || id == pl.ID
			}
			if !found {
				continue
			}
		}
		out = append(out, pl)
	}
	return out
}

func canVote(p *trPoll, pl *Player) bool {
	return pl.Alive() && !pl.Paralyzed() && (!pollForTraitors(p.Kind) || pl.Side == SideTraitor)
}

// tally counts the votes of voters who are still allowed to vote, for targets that are still valid.
// ranked is ordered by votes, ties in random order.
func (a *App) tally(p *trPoll) (ranked []int64, counts map[int64]int) {
	counts = map[int64]int{}
	valid := map[int64]bool{}
	for _, c := range a.candidates(p) {
		valid[c.ID] = true
	}
	rows, err := a.db.Query("SELECT voter_id, target_id FROM tr_votes WHERE poll_id = ?", p.ID)
	if err != nil {
		return nil, counts
	}
	type vt struct{ voter, target int64 }
	var votes []vt
	for rows.Next() {
		var v vt
		if rows.Scan(&v.voter, &v.target) == nil {
			votes = append(votes, v)
		}
	}
	rows.Close()
	for _, v := range votes {
		voter, err := loadPlayer(a.db, "id = ?", v.voter)
		if err != nil || !canVote(p, voter) || !valid[v.target] {
			continue
		}
		counts[v.target]++
	}
	for id := range counts {
		ranked = append(ranked, id)
	}
	rand.Shuffle(len(ranked), func(i, j int) { ranked[i], ranked[j] = ranked[j], ranked[i] })
	sort.SliceStable(ranked, func(i, j int) bool { return counts[ranked[i]] > counts[ranked[j]] })
	return ranked, counts
}

func (a *App) closePoll(p *trPoll, result int64) {
	var r any
	if result != 0 {
		r = result
	}
	_, _ = a.db.Exec("UPDATE tr_polls SET status = 'closed', result_id = ? WHERE id = ? AND status = 'open'", r, p.ID)
}

// pick closes a poll and returns its winner; with no votes a random candidate wins.
func (a *App) pick(p *trPoll) *Player {
	ranked, _ := a.tally(p)
	var id int64
	if len(ranked) > 0 {
		id = ranked[0]
	} else if c := a.candidates(p); len(c) > 0 {
		id = c[rand.IntN(len(c))].ID
	}
	a.closePoll(p, id)
	if id == 0 {
		return nil
	}
	pl, err := loadPlayer(a.db, "id = ?", id)
	if err != nil {
		return nil
	}
	return pl
}

func pollKey(kind string, pl *Player) string {
	if pollTargetType(kind) == "agent" {
		return pl.AgentCode
	}
	return strconv.FormatInt(pl.ID, 10)
}

func pollLabel(kind string, pl *Player) string {
	if pollTargetType(kind) == "agent" {
		return pl.AgentName
	}
	return pl.RealName
}

// ---- Player API --------------------------------------------------------------------------------

func (a *App) handleTrPolls(w http.ResponseWriter, r *http.Request, p *Player) {
	out := []map[string]any{}
	for _, poll := range a.openPolls(p.EventID) {
		if pollForTraitors(poll.Kind) && p.Side != SideTraitor {
			continue
		}
		type cand struct {
			Key   string `json:"key"`
			Label string `json:"label"`
			Votes *int   `json:"votes,omitempty"`
		}
		cs := a.candidates(poll)
		_, counts := a.tally(poll)
		list := []cand{}
		var mine int64
		_ = a.db.QueryRow("SELECT target_id FROM tr_votes WHERE poll_id = ? AND voter_id = ?", poll.ID, p.ID).Scan(&mine)
		myKey := ""
		for _, c := range cs {
			x := cand{Key: pollKey(poll.Kind, c), Label: pollLabel(poll.Kind, c)}
			if pollForTraitors(poll.Kind) { // traitors coordinate openly among themselves
				n := counts[c.ID]
				x.Votes = &n
			}
			if c.ID == mine {
				myKey = x.Key
			}
			list = append(list, x)
		}
		sort.Slice(list, func(i, j int) bool { return list[i].Label < list[j].Label })
		cast, eligible := 0, 0
		for _, n := range counts {
			cast += n
		}
		for _, pl := range a.living(p.EventID, "") {
			if canVote(poll, pl) {
				eligible++
			}
		}
		out = append(out, map[string]any{
			"id": poll.ID, "kind": poll.Kind, "round": poll.Round, "targetType": pollTargetType(poll.Kind), "runoff": poll.Runoff,
			"candidates": list, "myVote": myKey, "votes": cast, "voters": eligible, "canVote": canVote(poll, p),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"polls": out})
}

func (a *App) handleTrVote(w http.ResponseWriter, r *http.Request, p *Player) {
	id, okID := pathID(r, "id")
	var body struct {
		Key string `json:"key"`
	}
	if !okID || readJSON(r, &body) != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	poll, err := scanPoll(a.db.QueryRow("SELECT "+pollCols+" FROM tr_polls WHERE id = ? AND event_id = ?", id, p.EventID))
	// A poll hidden from this player answers exactly like one that does not exist: otherwise
	// guessing ids would tell the faithful whether the traitors have a secret poll open.
	if err != nil || poll.Status != "open" || (pollForTraitors(poll.Kind) && p.Side != SideTraitor) {
		writeErr(w, http.StatusConflict, "poll_closed")
		return
	}
	if !p.Alive() {
		writeErr(w, http.StatusLocked, "dead")
		return
	}
	if p.Paralyzed() {
		writeErr(w, http.StatusLocked, "paralyzed")
		return
	}
	var target *Player
	for _, c := range a.candidates(poll) {
		if pollKey(poll.Kind, c) == strings.TrimSpace(body.Key) {
			target = c
		}
	}
	if target == nil {
		writeErr(w, http.StatusBadRequest, "bad_target")
		return
	}
	if poll.Kind == PollTrial && target.ID == p.ID {
		writeErr(w, http.StatusBadRequest, "not_self")
		return
	}
	if _, err := a.db.Exec(`INSERT INTO tr_votes(poll_id, voter_id, target_id) VALUES(?, ?, ?)
		ON CONFLICT(poll_id, voter_id) DO UPDATE SET target_id = excluded.target_id`, poll.ID, p.ID, target.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	var audience map[int64]bool // nil = everybody
	if pollForTraitors(poll.Kind) {
		audience = a.traitorIDs(p.EventID)
	}
	a.hub.publish(p.EventID, "poll", audience)
	ok(w)
}

// adminPolls shows the organizer every open poll with its running tally.
func (a *App) adminPolls(eventID int64) []map[string]any {
	out := []map[string]any{}
	for _, poll := range a.openPolls(eventID) {
		ranked, counts := a.tally(poll)
		tally := []map[string]any{}
		cast := 0
		for _, id := range ranked {
			if pl, err := loadPlayer(a.db, "id = ?", id); err == nil {
				tally = append(tally, map[string]any{"label": pollLabel(poll.Kind, pl), "realName": pl.RealName, "votes": counts[id]})
			}
			cast += counts[id]
		}
		eligible := 0
		for _, pl := range a.living(eventID, "") {
			if canVote(poll, pl) {
				eligible++
			}
		}
		out = append(out, map[string]any{"id": poll.ID, "kind": poll.Kind, "runoff": poll.Runoff, "tally": tally, "votes": cast, "voters": eligible})
	}
	return out
}
