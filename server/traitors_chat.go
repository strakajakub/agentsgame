package main

import (
	"net/http"
	"strings"
)

// ---- Private messages between agents -----------------------------------------------------------
// Agents are addressed by their agent code; the real person behind stays unknown.

func (a *App) agentByKey(eventID int64, key string) *Player {
	p, err := loadPlayer(a.db, "event_id = ? AND agent_code = ?", eventID, strings.ToUpper(strings.TrimSpace(key)))
	if err != nil {
		return nil
	}
	return p
}

func (a *App) handleDMThreads(w http.ResponseWriter, r *http.Request, p *Player) {
	// The other side of an incoming message is the agent it was signed as (a traitor may pose as
	// somebody else); the real owner of that name never sees such a message.
	rows, err := a.db.Query(`SELECT o.agent_code, o.agent_name, o.dead_at IS NULL, m.body, m.created_at, m.from_id = ?
		FROM dm_messages m JOIN players o ON o.id = CASE WHEN m.from_id = ? THEN m.to_id WHEN m.as_id > 0 THEN m.as_id ELSE m.from_id END
		WHERE m.id IN (SELECT MAX(id) FROM dm_messages WHERE event_id = ? AND (from_id = ? OR to_id = ?)
			GROUP BY CASE WHEN from_id = ? THEN to_id WHEN as_id > 0 THEN as_id ELSE from_id END)
		ORDER BY m.id DESC`, p.ID, p.ID, p.EventID, p.ID, p.ID, p.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var key, name, body string
		var alive, mine bool
		var at int64
		if rows.Scan(&key, &name, &alive, &body, &at, &mine) == nil {
			out = append(out, map[string]any{"ak": key, "agentName": name, "alive": alive, "last": body, "at": at, "mine": mine})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"threads": out})
}

func (a *App) handleDMGet(w http.ResponseWriter, r *http.Request, p *Player) {
	other := a.agentByKey(p.EventID, r.PathValue("ak"))
	if other == nil || other.ID == p.ID {
		writeErr(w, http.StatusNotFound, "unknown_agent")
		return
	}
	rows, err := a.db.Query(`SELECT m.body, m.created_at, m.from_id = ?, COALESCE(s.agent_name, '') FROM dm_messages m
		LEFT JOIN players s ON s.id = m.as_id AND m.from_id = ?
		WHERE m.event_id = ? AND ((m.from_id = ? AND m.to_id = ?)
			OR (m.to_id = ? AND CASE WHEN m.as_id > 0 THEN m.as_id ELSE m.from_id END = ?)) ORDER BY m.id DESC LIMIT 200`,
		p.ID, p.ID, p.EventID, p.ID, other.ID, p.ID, other.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var body, as string
		var at int64
		var mine bool
		if rows.Scan(&body, &at, &mine, &as) == nil {
			m := map[string]any{"body": body, "at": at, "mine": mine}
			if as != "" { // only the forger sees under whose name his message went
				m["as"] = as
			}
			out = append(out, m)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"agentName": other.AgentName, "alive": other.Alive(), "messages": out})
}

func (a *App) handleDMPost(w http.ResponseWriter, r *http.Request, p *Player) {
	var body struct {
		Body string `json:"body"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	if !a.gameActionAllowed(w, p) {
		return
	}
	other := a.agentByKey(p.EventID, r.PathValue("ak"))
	if other == nil || other.ID == p.ID || !other.Alive() {
		writeErr(w, http.StatusNotFound, "unknown_agent")
		return
	}
	text, valid := cleanBody(body.Body, 500)
	if !valid {
		writeErr(w, http.StatusBadRequest, "bad_body")
		return
	}
	// A traitor's message is signed by the agent he poses as (not when he writes to that very agent).
	var as int64
	pose, valid := a.poseOf(p)
	switch {
	case !valid:
		writeErr(w, http.StatusConflict, "pose_invalid")
		return
	case pose != nil && pose.ID == other.ID:
		writeErr(w, http.StatusConflict, "pose_target")
		return
	case pose != nil:
		as = pose.ID
	}
	if _, err := a.db.Exec("INSERT INTO dm_messages(event_id, from_id, to_id, body, created_at, as_id) VALUES(?, ?, ?, ?, ?, ?)",
		p.EventID, p.ID, other.ID, text, now(), as); err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	a.hub.publishTo(p.EventID, "dm", p.ID, other.ID)
	a.push.notify([]int64{other.ID}, "notify.dm")
	ok(w)
}

// ---- The traitors' board -----------------------------------------------------------------------

func (a *App) traitorIDs(eventID int64) map[int64]bool {
	out := map[int64]bool{}
	for _, t := range a.allTraitors(eventID) {
		out[t.ID] = true
	}
	return out
}

// traitorNote posts a system line to the traitors' board.
func (a *App) traitorNote(ev *Event, text string) {
	t := now()
	_, _ = a.db.Exec(`INSERT INTO messages(event_id, channel, signature, body, created_at, deliver_at, delivered)
		VALUES(?, 'traitors', 'hq', ?, ?, ?, 1)`, ev.ID, strings.TrimSpace(text), t, t)
	a.hub.publish(ev.ID, "traitors", a.traitorIDs(ev.ID))
}

func (a *App) handleTraitorBoard(w http.ResponseWriter, r *http.Request, p *Player) {
	if p.Side != SideTraitor {
		writeErr(w, http.StatusForbidden, "forbidden")
		return
	}
	rows, err := a.db.Query(`SELECT m.signature, COALESCE(pl.agent_name, ''), COALESCE(pl.real_name, ''), m.body, m.created_at, COALESCE(m.author_player_id, 0) = ?
		FROM messages m LEFT JOIN players pl ON pl.id = m.author_player_id
		WHERE m.event_id = ? AND m.channel = 'traitors' ORDER BY m.id DESC LIMIT 200`, p.ID, p.EventID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var sig, agent, real, body string
		var at int64
		var mine bool
		if rows.Scan(&sig, &agent, &real, &body, &at, &mine) == nil {
			out = append(out, map[string]any{"system": sig == "hq", "agentName": agent, "realName": real, "body": body, "at": at, "mine": mine})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": out})
}

func (a *App) handleTraitorBoardPost(w http.ResponseWriter, r *http.Request, p *Player) {
	var body struct {
		Body string `json:"body"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	if p.Side != SideTraitor {
		writeErr(w, http.StatusForbidden, "forbidden")
		return
	}
	if !a.gameActionAllowed(w, p) {
		return
	}
	text, valid := cleanBody(body.Body, 500)
	if !valid {
		writeErr(w, http.StatusBadRequest, "bad_body")
		return
	}
	t := now()
	if _, err := a.db.Exec(`INSERT INTO messages(event_id, channel, author_player_id, signature, body, created_at, deliver_at, delivered)
		VALUES(?, 'traitors', ?, 'agent', ?, ?, ?, 1)`, p.EventID, p.ID, text, t, t); err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	ids := a.traitorIDs(p.EventID)
	a.hub.publish(p.EventID, "traitors", ids)
	delete(ids, p.ID)
	var others []int64
	for id := range ids {
		others = append(others, id)
	}
	a.push.notify(others, "notify.traitors")
	ok(w)
}

// ---- Medic's shield ----------------------------------------------------------------------------

// handleShield lets a medic protect one player from tonight's murder, once per game.
func (a *App) handleShield(w http.ResponseWriter, r *http.Request, p *Player) {
	targetID, okT := readTarget(w, r)
	if !okT || !a.abilityAllowed(w, p, RoleMedic) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.trState(p.EventID)
	if st.Phase == "" || st.Phase == PhaseNight || st.Phase == PhaseEnded {
		writeErr(w, http.StatusConflict, "wrong_phase")
		return
	}
	target, err := loadPlayer(a.db, "id = ? AND event_id = ?", targetID, p.EventID)
	if err != nil || !target.Alive() {
		writeErr(w, http.StatusBadRequest, "unknown_player")
		return
	}
	if target.ID == p.ID {
		writeErr(w, http.StatusBadRequest, "not_self")
		return
	}
	res, _ := a.db.Exec("UPDATE players SET medic_shield_used = 1 WHERE id = ? AND medic_shield_used = 0", p.ID)
	if n, _ := res.RowsAffected(); n == 0 {
		writeErr(w, http.StatusConflict, "already_used")
		return
	}
	_, _ = a.db.Exec("INSERT OR IGNORE INTO tr_immunity(event_id, round, player_id, source) VALUES(?, ?, ?, 'medic')", p.EventID, st.Round, target.ID)
	a.logUse(p.EventID, p.ID, RoleMedic, target.ID, "shield")
	ok(w)
}
