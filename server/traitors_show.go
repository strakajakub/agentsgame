package main

import (
	"math/rand/v2"
	"net/http"
	"sort"
)

// Showing identity: a player lets another one scan a short-lived QR code and so proves who he is
// in the app (real name + agent name, never the side). A faithful player seen by enough of the
// living is officially announced as faithful. The price: a faithful who showed himself to a
// traitor can be murdered at night on top of the regular victim.

const (
	trShowPercent     = 50 // share of the other living players that must have seen a faithful
	trShowCodeSeconds = 60 // how long a displayed identity code can be scanned (by one viewer only)
	trShowsPerRound   = 2  // to how many players one may show his identity in a round
)

func (a *App) showPercent(eventID int64) int {
	pct := 0
	_ = a.db.QueryRow("SELECT show_percent FROM tr_state WHERE event_id = ?", eventID).Scan(&pct)
	if pct <= 0 || pct > 100 {
		return trShowPercent
	}
	return pct
}

// showNeeded is how many living players must have seen somebody for the official confirmation.
func (a *App) showNeeded(eventID int64) int {
	others := len(a.living(eventID, "")) - 1
	return max(1, (others*a.showPercent(eventID)+99)/100)
}

// seenBy counts the living players who have seen the identity of a player.
func (a *App) seenBy(playerID int64) int {
	var n int
	_ = a.db.QueryRow(`SELECT COUNT(*) FROM tr_shows s JOIN players v ON v.id = s.viewer_id
		WHERE s.shower_id = ? AND v.dead_at IS NULL`, playerID).Scan(&n)
	return n
}

func (a *App) verified(playerID int64) bool {
	var at int64
	_ = a.db.QueryRow("SELECT COALESCE(verified_at, 0) FROM players WHERE id = ?", playerID).Scan(&at)
	return at > 0
}

// exposed lists the living faithful who have shown their identity to a traitor.
func (a *App) exposed(eventID int64) []int64 {
	rows, err := a.db.Query(`SELECT DISTINCT s.shower_id FROM tr_shows s
		JOIN players p ON p.id = s.shower_id JOIN players v ON v.id = s.viewer_id
		WHERE s.event_id = ? AND p.side = ? AND p.dead_at IS NULL AND v.side = ? ORDER BY s.shower_id`,
		eventID, SideFaithful, SideTraitor)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			out = append(out, id)
		}
	}
	return out
}

// verifyAtDawn announces one faithful player seen by enough of the living: the most seen one,
// ties by lot. Only one a round and only after the night, so that showing identity to everybody
// at once does not sort the whole room in a minute. Caller holds a.mu.
func (a *App) verifyAtDawn(ev *Event) {
	need := a.showNeeded(ev.ID)
	var best *Player
	top := 0
	pool := a.living(ev.ID, SideFaithful)
	rand.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
	for _, p := range pool {
		if n := a.seenBy(p.ID); !a.verified(p.ID) && n >= need && n > top {
			best, top = p, n
		}
	}
	if best == nil {
		return
	}
	_, _ = a.db.Exec("UPDATE players SET verified_at = ? WHERE id = ?", now(), best.ID)
	a.say(ev, "verified", best.RealName)
}

// showsLeft is how many more players somebody may show his identity to in this round.
func (a *App) showsLeft(p *Player) int {
	var n int
	_ = a.db.QueryRow("SELECT COUNT(*) FROM tr_shows WHERE shower_id = ? AND round = ?", p.ID, a.trState(p.EventID).Round).Scan(&n)
	return max(0, trShowsPerRound-n)
}

// poseOf returns the living agent a traitor currently poses as, nil for the truth. valid is false
// when a pose is set but that agent is out of the game: the caller must refuse to act instead of
// silently signing with the traitor's real agent name.
func (a *App) poseOf(p *Player) (pose *Player, valid bool) {
	if p.Side != SideTraitor {
		return nil, true
	}
	var poseID int64
	_ = a.db.QueryRow("SELECT pose_id FROM players WHERE id = ?", p.ID).Scan(&poseID)
	if poseID == 0 || poseID == p.ID {
		return nil, true
	}
	if other, err := loadPlayer(a.db, "id = ?", poseID); err == nil && other.Alive() {
		return other, true
	}
	return nil, false
}

// handleShowCode issues the code a player displays as a QR to prove his identity.
func (a *App) handleShowCode(w http.ResponseWriter, r *http.Request, p *Player) {
	if !a.isTraitors(p.EventID) {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	if !a.gameActionAllowed(w, p) {
		return
	}
	// A traitor may pose as another living agent; the faithful always show the truth.
	// The body is read before the lock: a slow client must not hold up the whole game.
	var body struct {
		AK string `json:"ak"`
	}
	_ = readJSON(r, &body)
	a.mu.Lock() // one code per player at a time, also against parallel requests
	defer a.mu.Unlock()
	if a.showsLeft(p) == 0 {
		writeErr(w, http.StatusConflict, "show_limit")
		return
	}
	claim := p.ID
	if body.AK == "" {
		// The pose a traitor set in secret.
		pose, valid := a.poseOf(p)
		if !valid {
			writeErr(w, http.StatusConflict, "pose_invalid")
			return
		}
		if pose != nil {
			claim = pose.ID
		}
	}
	if body.AK != "" && body.AK != p.AgentCode {
		other, err := loadPlayer(a.db, "event_id = ? AND agent_code = ?", p.EventID, body.AK)
		if err != nil || !other.Alive() || p.Side != SideTraitor {
			writeErr(w, http.StatusBadRequest, "bad_request")
			return
		}
		claim = other.ID
	}
	_, _ = a.db.Exec("DELETE FROM tr_show_codes WHERE player_id = ? OR expires_at < ?", p.ID, now())
	code := "TI" + randCode(8)
	exp := now() + trShowCodeSeconds
	if _, err := a.db.Exec("INSERT INTO tr_show_codes(code, event_id, player_id, expires_at, claim_id) VALUES(?, ?, ?, ?, ?)", code, p.EventID, p.ID, exp, claim); err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": code, "expiresAt": exp, "now": now()})
}

// handlePose stores the agent a traitor poses as when he shows his identity ("" = the truth).
// It is set on the traitors' secret board, so the screen used for showing looks the same for all.
func (a *App) handlePose(w http.ResponseWriter, r *http.Request, p *Player) {
	var body struct {
		AK string `json:"ak"`
	}
	if readJSON(r, &body) != nil || p.Side != SideTraitor {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	var pose int64
	if body.AK != "" && body.AK != p.AgentCode {
		other, err := loadPlayer(a.db, "event_id = ? AND agent_code = ?", p.EventID, body.AK)
		if err != nil || !other.Alive() {
			writeErr(w, http.StatusBadRequest, "bad_request")
			return
		}
		pose = other.ID
	}
	_, _ = a.db.Exec("UPDATE players SET pose_id = ? WHERE id = ?", pose, p.ID)
	a.hub.publishTo(p.EventID, "tr", p.ID)
	ok(w)
}

// handleShowRevoke cancels the code a player has on display.
func (a *App) handleShowRevoke(w http.ResponseWriter, r *http.Request, p *Player) {
	_, _ = a.db.Exec("DELETE FROM tr_show_codes WHERE player_id = ?", p.ID)
	ok(w)
}

// scanShowCode handles a scan of somebody's identity code. It reports false when the code is not
// an identity code at all. Caller holds a.mu.
func (a *App) scanShowCode(w http.ResponseWriter, viewer *Player, code string) bool {
	var showerID, exp, claimID int64
	if a.db.QueryRow("SELECT player_id, expires_at, claim_id FROM tr_show_codes WHERE event_id = ? AND code = ?", viewer.EventID, code).Scan(&showerID, &exp, &claimID) != nil {
		return false
	}
	shower, err := loadPlayer(a.db, "id = ?", showerID)
	if err != nil || exp < now() || !shower.Alive() {
		writeJSON(w, http.StatusOK, map[string]any{"kind": "unknown"})
		return true
	}
	if shower.ID == viewer.ID {
		writeErr(w, http.StatusBadRequest, "not_self")
		return true
	}
	// The limit of shows a round is enforced here, where a show is consumed (a repeated show to
	// the same viewer in the same round is free).
	var again int
	_ = a.db.QueryRow("SELECT COUNT(*) FROM tr_shows WHERE shower_id = ? AND viewer_id = ? AND round = ?",
		shower.ID, viewer.ID, a.trState(viewer.EventID).Round).Scan(&again)
	if again == 0 && a.showsLeft(shower) == 0 {
		_, _ = a.db.Exec("DELETE FROM tr_show_codes WHERE player_id = ?", shower.ID)
		writeJSON(w, http.StatusOK, map[string]any{"kind": "unknown"})
		return true
	}
	// One code, one viewer: a photographed or forwarded code is worthless after the first scan.
	res, err := a.db.Exec("DELETE FROM tr_show_codes WHERE code = ?", code)
	if n, _ := res.RowsAffected(); err != nil || n != 1 {
		writeJSON(w, http.StatusOK, map[string]any{"kind": "unknown"})
		return true
	}
	// The agent name on display: the shower's own, or the one a traitor chose to pose as.
	agentName := shower.AgentName
	if claimed, err := loadPlayer(a.db, "id = ?", claimID); err == nil && claimID != shower.ID {
		agentName = claimed.AgentName
	} else {
		claimID = shower.ID
	}
	_, _ = a.db.Exec(`INSERT INTO tr_shows(event_id, shower_id, viewer_id, at, claim_id, round) VALUES(?, ?, ?, ?, ?, ?)
		ON CONFLICT(shower_id, viewer_id) DO UPDATE SET claim_id = excluded.claim_id, at = excluded.at, round = excluded.round`,
		viewer.EventID, shower.ID, viewer.ID, now(), claimID, a.trState(viewer.EventID).Round)
	a.trPublish(viewer.EventID)
	writeJSON(w, http.StatusOK, map[string]any{"kind": "identity", "realName": shower.RealName, "agentName": agentName})
	return true
}

// identityView is a player's own record: whose identity he has seen and how far he is himself
// from the official confirmation.
func (a *App) identityView(p *Player) map[string]any {
	seen := []map[string]any{}
	rows, err := a.db.Query(`SELECT s.real_name, c.agent_name, s.dead_at IS NULL FROM tr_shows x
		JOIN players s ON s.id = x.shower_id JOIN players c ON c.id = CASE WHEN x.claim_id > 0 THEN x.claim_id ELSE x.shower_id END
		WHERE x.viewer_id = ?`, p.ID)
	if err == nil {
		for rows.Next() {
			var rn, an string
			var alive bool
			if rows.Scan(&rn, &an, &alive) == nil {
				seen = append(seen, map[string]any{"realName": rn, "agentName": an, "alive": alive})
			}
		}
		rows.Close()
	}
	sort.Slice(seen, func(i, j int) bool { return seen[i]["realName"].(string) < seen[j]["realName"].(string) })
	var active int
	_ = a.db.QueryRow("SELECT COUNT(*) FROM tr_show_codes WHERE player_id = ? AND expires_at >= ?", p.ID, now()).Scan(&active)
	v := map[string]any{}
	if p.Side == SideTraitor {
		var pose string
		_ = a.db.QueryRow(`SELECT COALESCE((SELECT o.agent_code FROM players o WHERE o.id = me.pose_id AND o.dead_at IS NULL), '')
			FROM players me WHERE me.id = ?`, p.ID).Scan(&pose)
		v["pose"] = pose
		_, valid := a.poseOf(p)
		v["poseGone"] = !valid
	}
	for k, x := range map[string]any{
		"showsLeft": a.showsLeft(p), "showsPerRound": trShowsPerRound,
		"codeActive": active > 0,
		"seen":       seen, "seenBy": a.seenBy(p.ID), "needed": a.showNeeded(p.EventID),
		"percent": a.showPercent(p.EventID), "verified": a.verified(p.ID),
	} {
		v[k] = x
	}
	return v
}

// knownView is a player's private "who is who": every link between a real person and an agent
// name that he has learned, with the way he learned it. Entries are claims, not facts: what a
// player showed (a traitor may pose as somebody else) and what HQ declassified after a
// sabotaged chain can be false.
//
//	self    – himself
//	fellow  – a fellow traitor (traitors know each other from the start)
//	shown   – the player showed him his identity code
//	seduced – he seduced the player
//	reveal  – HQ declassified it after a task (round given)
//	dead    – the player is out, his identity is public
func (a *App) knownView(p *Player) []map[string]any {
	out := []map[string]any{}
	add := func(id int64, real, agent, how string, round int, alive bool) {
		e := map[string]any{"id": id, "realName": real, "agentName": agent, "how": how, "alive": alive}
		if round > 0 {
			e["round"] = round
		}
		out = append(out, e)
	}
	players, _ := loadPlayers(a.db, p.EventID)
	for _, pl := range players {
		switch {
		case pl.ID == p.ID:
			add(pl.ID, pl.RealName, pl.AgentName, "self", 0, pl.Alive())
		case !pl.Alive():
			add(pl.ID, pl.RealName, pl.AgentName, "dead", 0, false)
		case p.Side == SideTraitor && pl.Side == SideTraitor:
			add(pl.ID, pl.RealName, pl.AgentName, "fellow", 0, true)
		}
	}
	query := func(how, q string, args ...any) {
		rows, err := a.db.Query(q, args...)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var real, agent string
			var round int
			var alive bool
			if rows.Scan(&id, &real, &agent, &round, &alive) == nil && alive {
				add(id, real, agent, how, round, alive)
			}
		}
	}
	query("shown", `SELECT s.id, s.real_name, c.agent_name, 0, s.dead_at IS NULL FROM tr_shows x
		JOIN players s ON s.id = x.shower_id JOIN players c ON c.id = CASE WHEN x.claim_id > 0 THEN x.claim_id ELSE x.shower_id END
		WHERE x.viewer_id = ?`, p.ID)
	query("seduced", `SELECT v.id, v.real_name, v.agent_name, 0, v.dead_at IS NULL FROM seductions s JOIN players v ON v.id = s.victim_id
		WHERE s.seducer_id = ? AND s.matched_at IS NOT NULL`, p.ID)
	query("reveal", `SELECT n.id, n.real_name, g.agent_name, r.round, n.dead_at IS NULL FROM tr_reveals r
		JOIN players n ON n.id = r.named_id JOIN players g ON g.id = r.agent_id WHERE r.event_id = ? AND n.id != ?`, p.EventID, p.ID)
	sort.SliceStable(out, func(i, j int) bool { return out[i]["realName"].(string) < out[j]["realName"].(string) })
	return out
}
