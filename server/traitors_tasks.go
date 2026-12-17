package main

import (
	"math/rand/v2"
	"net/http"
)

// ---- Tasks -------------------------------------------------------------------------------------

func (a *App) codeKind(eventID int64, code string) string {
	var kind string
	_ = a.db.QueryRow("SELECT kind FROM tr_codes WHERE event_id = ? AND code = ?", eventID, code).Scan(&kind)
	return kind
}

// scanTraitorCode handles a scan of a chain poster or a finished puzzle. The answer never says
// whether a chain is going well: only the traitors and the organizer can see that.
func (a *App) scanTraitorCode(w http.ResponseWriter, p *Player, code string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.scanShowCode(w, p, code) {
		return
	}
	st := a.trState(p.EventID)
	kind := a.codeKind(p.EventID, code)
	if kind == "" {
		writeJSON(w, http.StatusOK, map[string]any{"kind": "unknown"})
		return
	}
	if st.Phase != PhaseTask {
		writeErr(w, http.StatusConflict, "task_inactive")
		return
	}
	switch kind {
	case "chain1", "chain2":
		// Either poster counts in any Chain round: the organizer may use one or move between two.
		if taskKind(st.Round) != "chain" {
			writeErr(w, http.StatusConflict, "task_inactive")
			return
		}
		if a.chainRescanAt(st, p) != 0 {
			writeErr(w, http.StatusConflict, "already_scanned")
			return
		}
		if _, err := a.db.Exec("INSERT INTO tr_chain_scans(event_id, round, player_id, at) VALUES(?, ?, ?, ?)", p.EventID, st.Round, p.ID, now()); err != nil {
			writeErr(w, http.StatusInternalServerError, "db")
			return
		}
		if c := a.chainStatus(st); c.Streak >= st.Need && st.Need > 0 {
			a.setTrResult(p.EventID, st.Round, "chain", "ok")
		}
		a.hub.publish(p.EventID, "tr", nil)
		writeJSON(w, http.StatusOK, map[string]any{"kind": "chain", "accepted": true})
	case "puzzleA", "puzzleB":
		if taskKind(st.Round) != "puzzle" {
			writeErr(w, http.StatusConflict, "task_inactive")
			return
		}
		if a.trResult(p.EventID, st.Round, kind) != "ok" {
			a.setTrResult(p.EventID, st.Round, kind, "ok")
			if ev, err := loadEvent(a.db, p.EventID); err == nil {
				a.say(ev, "puzzle", kind[len(kind)-1:])
			}
			a.hub.publish(p.EventID, "tr", nil)
		}
		writeJSON(w, http.StatusOK, map[string]any{"kind": "puzzle", "which": kind[len(kind)-1:], "accepted": true})
	}
}

// chainRescanAt says when a player may scan the chain of this round (again): 0 = now, -1 = never.
// The faithful scan once a round; a traitor may come back after a pause and break the row again.
func (a *App) chainRescanAt(st *trStateRow, p *Player) int64 {
	var last int64
	_ = a.db.QueryRow("SELECT COALESCE(MAX(at), 0) FROM tr_chain_scans WHERE event_id = ? AND round = ? AND player_id = ?",
		st.EventID, st.Round, p.ID).Scan(&last)
	switch {
	case last == 0:
		return 0
	case p.Side != SideTraitor:
		return -1
	case now() >= last+trChainRescanSeconds:
		return 0
	}
	return last + trChainRescanSeconds
}

type chainView struct {
	Need   int  `json:"need"`
	Streak int  `json:"streak"` // faithful scans in a row at the end of the sequence
	Scans  int  `json:"scans"`
	OK     bool `json:"ok"`
}

func (a *App) chainStatus(st *trStateRow) chainView {
	c := chainView{Need: st.Need, OK: a.trResult(st.EventID, st.Round, "chain") == "ok"}
	rows, err := a.db.Query(`SELECT p.side FROM tr_chain_scans s JOIN players p ON p.id = s.player_id
		WHERE s.event_id = ? AND s.round = ? ORDER BY s.id`, st.EventID, st.Round)
	if err != nil {
		return c
	}
	defer rows.Close()
	for rows.Next() {
		var side string
		if rows.Scan(&side) != nil {
			continue
		}
		c.Scans++
		if side == SideFaithful {
			c.Streak++
		} else {
			c.Streak = 0
		}
	}
	return c
}

// toastStatus returns the confirmed toasts of every living player and the share of those who are done.
func (a *App) toastStatus(eventID int64) (confirmed map[int64][]int64, percent int) {
	confirmed = map[int64][]int64{}
	rows, err := a.db.Query(`SELECT t.a_id, t.b_id FROM tr_toasts t
		JOIN tr_toasts u ON u.event_id = t.event_id AND u.a_id = t.b_id AND u.b_id = t.a_id WHERE t.event_id = ?`, eventID)
	if err == nil {
		for rows.Next() {
			var x, y int64
			if rows.Scan(&x, &y) == nil {
				confirmed[x] = append(confirmed[x], y)
			}
		}
		rows.Close()
	}
	alive := a.living(eventID, "")
	done := 0
	for _, p := range alive {
		if len(confirmed[p.ID]) >= trToastsNeeded {
			done++
		}
	}
	if len(alive) > 0 {
		percent = done * 100 / len(alive)
	}
	return confirmed, percent
}

func (a *App) handleTrToast(w http.ResponseWriter, r *http.Request, p *Player) {
	targetID, okT := readTarget(w, r)
	if !okT || !a.gameActionAllowed(w, p) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.trState(p.EventID)
	if st.Phase != PhaseTask || taskKind(st.Round) != "toasts" {
		writeErr(w, http.StatusConflict, "task_inactive")
		return
	}
	target, err := loadPlayer(a.db, "id = ? AND event_id = ?", targetID, p.EventID)
	if err != nil || target.ID == p.ID || !target.Alive() {
		writeErr(w, http.StatusBadRequest, "unknown_player")
		return
	}
	_, _ = a.db.Exec("INSERT OR IGNORE INTO tr_toasts(event_id, a_id, b_id) VALUES(?, ?, ?)", p.EventID, p.ID, target.ID)
	var back int
	_ = a.db.QueryRow("SELECT COUNT(*) FROM tr_toasts WHERE event_id = ? AND a_id = ? AND b_id = ?", p.EventID, target.ID, p.ID).Scan(&back)
	a.hub.publish(p.EventID, "tr", nil)
	writeJSON(w, http.StatusOK, map[string]any{"confirmed": back > 0})
}

// taskView is the task of the current round as one player may see it.
func (a *App) taskView(st *trStateRow, p *Player) map[string]any {
	v := map[string]any{"kind": "none", "active": st.Phase == PhaseTask}
	switch taskKind(st.Round) {
	case "chain":
		v["kind"] = "chain"
		at := a.chainRescanAt(st, p)
		v["scanned"] = at != 0
		if p.Side == SideTraitor {
			v["chain"] = a.chainStatus(st)
			v["rescanAt"] = max(at, 0)
			v["rescanSeconds"] = trChainRescanSeconds
		}
	case "puzzle":
		v["kind"] = "puzzle"
		v["a"] = a.trResult(st.EventID, st.Round, "puzzleA") == "ok"
		v["b"] = a.trResult(st.EventID, st.Round, "puzzleB") == "ok"
	case "toasts":
		v["kind"] = "toasts"
		confirmed, percent := a.toastStatus(st.EventID)
		mine := confirmed[p.ID]
		if mine == nil {
			mine = []int64{}
		}
		pending := []int64{}
		rows, err := a.db.Query("SELECT b_id FROM tr_toasts WHERE event_id = ? AND a_id = ?", st.EventID, p.ID)
		if err == nil {
			for rows.Next() {
				var id int64
				if rows.Scan(&id) == nil {
					done := false
					for _, c := range mine {
						done = done || c == id
					}
					if !done {
						pending = append(pending, id)
					}
				}
			}
			rows.Close()
		}
		v["mine"], v["needed"], v["percent"], v["quorum"] = len(mine), trToastsNeeded, percent, trToastsQuorum
		v["confirmed"], v["pending"] = mine, pending
	}
	return v
}

func (a *App) adminTask(st *trStateRow) map[string]any {
	v := map[string]any{"kind": "none"}
	switch taskKind(st.Round) {
	case "chain":
		v["kind"] = "chain"
		v["chain"] = a.chainStatus(st)
		scans := []map[string]any{}
		rows, err := a.db.Query(`SELECT p.real_name, p.side FROM tr_chain_scans s JOIN players p ON p.id = s.player_id
			WHERE s.event_id = ? AND s.round = ? ORDER BY s.id`, st.EventID, st.Round)
		if err == nil {
			for rows.Next() {
				var name, side string
				if rows.Scan(&name, &side) == nil {
					scans = append(scans, map[string]any{"realName": name, "side": side})
				}
			}
			rows.Close()
		}
		v["scans"] = scans
	case "puzzle":
		v["kind"] = "puzzle"
		v["a"] = a.trResult(st.EventID, st.Round, "puzzleA") == "ok"
		v["b"] = a.trResult(st.EventID, st.Round, "puzzleB") == "ok"
	case "toasts":
		v["kind"] = "toasts"
		_, v["percent"] = a.toastStatus(st.EventID)
		v["quorum"] = trToastsQuorum
	}
	return v
}

// finishTask settles the task when the organizer leaves the task phase.
func (a *App) finishTask(ev *Event, st *trStateRow) {
	switch taskKind(st.Round) {
	case "chain":
		if a.trResult(ev.ID, st.Round, "chain") != "ok" {
			a.setTrResult(ev.ID, st.Round, "chain", "fail")
		}
	case "toasts":
		if _, percent := a.toastStatus(ev.ID); percent >= trToastsQuorum {
			a.setTrResult(ev.ID, st.Round, "toasts", "ok")
			a.say(ev, "toasts_ok")
		} else {
			a.setTrResult(ev.ID, st.Round, "toasts", "fail")
			a.say(ev, "toasts_fail", percent)
		}
	}
}

// ---- Rewards and the oracle --------------------------------------------------------------------

func (a *App) resolveReward(ev *Event, st *trStateRow) {
	if p := a.openPollOf(ev.ID, PollReveal); p != nil {
		agent := a.pick(p)
		named := agent
		if a.trResult(ev.ID, st.Round, "chain") != "ok" {
			// Sabotaged: the traitors' choice is published instead (never the true owner).
			named = nil
			if fp := a.openPollOf(ev.ID, PollFake); fp != nil {
				ranked, _ := a.tally(fp)
				a.closePoll(fp, 0)
				if len(ranked) > 0 && agent != nil && ranked[0] != agent.ID {
					named, _ = loadPlayer(a.db, "id = ?", ranked[0])
				}
			}
			if named == nil && agent != nil {
				var pool []*Player
				for _, pl := range a.living(ev.ID, "") {
					if pl.ID != agent.ID {
						pool = append(pool, pl)
					}
				}
				if len(pool) > 0 {
					named = pool[rand.IntN(len(pool))]
				}
			}
		}
		if agent != nil && named != nil {
			a.say(ev, "reveal", agent.AgentName, named.RealName)
			a.setTrResult(ev.ID, st.Round, "reveal", agent.AgentName+" → "+named.RealName)
			_, _ = a.db.Exec("INSERT INTO tr_reveals(event_id, round, agent_id, named_id) VALUES(?, ?, ?, ?)", ev.ID, st.Round, agent.ID, named.ID)
		}
	}
	if p := a.openPollOf(ev.ID, PollFake); p != nil {
		a.closePoll(p, 0)
	}
	if p := a.openPollOf(ev.ID, PollRevealTrue); p != nil {
		if agent := a.pick(p); agent != nil {
			a.say(ev, "reveal", agent.AgentName, agent.RealName)
			a.setTrResult(ev.ID, st.Round, "reveal", agent.AgentName+" → "+agent.RealName)
			_, _ = a.db.Exec("INSERT INTO tr_reveals(event_id, round, agent_id, named_id) VALUES(?, ?, ?, ?)", ev.ID, st.Round, agent.ID, agent.ID)
		}
	}
	if p := a.openPollOf(ev.ID, PollImmunity); p != nil {
		if agent := a.pick(p); agent != nil {
			_, _ = a.db.Exec("INSERT OR IGNORE INTO tr_immunity(event_id, round, player_id, source) VALUES(?, ?, ?, 'puzzle')", ev.ID, st.Round, agent.ID)
			a.say(ev, "immunity", agent.AgentName)
		}
	}
}

func (a *App) resolveOracle(ev *Event, st *trStateRow) {
	p := a.openPollOf(ev.ID, PollOracle)
	if p == nil {
		return
	}
	ranked, _ := a.tally(p)
	want := max(1, a.oracleAnswers(st))
	// Fewer agents voted for than answers due: the oracle picks the rest itself.
	pool := a.candidates(p)
	rand.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
	for _, c := range pool {
		if len(ranked) >= want {
			break
		}
		seen := false
		for _, id := range ranked {
			seen = seen || id == c.ID
		}
		if !seen {
			ranked = append(ranked, c.ID)
		}
	}
	var first int64
	for i, id := range ranked {
		if i >= want {
			break
		}
		if i == 0 {
			first = id
		}
		if pl, err := loadPlayer(a.db, "id = ?", id); err == nil {
			a.say(ev, "oracle", pl.AgentName, sideWord(ev.Lang, pl.Side, true))
		}
	}
	a.closePoll(p, first)
}
