package main

import (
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

// checkVerified announces every faithful player who has just been seen by enough of the living.
// Caller holds a.mu.
func (a *App) checkVerified(ev *Event) {
	need := a.showNeeded(ev.ID)
	for _, p := range a.living(ev.ID, SideFaithful) {
		if a.verified(p.ID) || a.seenBy(p.ID) < need {
			continue
		}
		_, _ = a.db.Exec("UPDATE players SET verified_at = ? WHERE id = ?", now(), p.ID)
		a.say(ev, "verified", p.RealName)
	}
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
	_, _ = a.db.Exec("DELETE FROM tr_show_codes WHERE player_id = ? OR expires_at < ?", p.ID, now())
	code := "TI" + randCode(8)
	exp := now() + trShowCodeSeconds
	if _, err := a.db.Exec("INSERT INTO tr_show_codes(code, event_id, player_id, expires_at) VALUES(?, ?, ?, ?)", code, p.EventID, p.ID, exp); err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": code, "expiresAt": exp, "now": now()})
}

// handleShowRevoke cancels the code a player has on display.
func (a *App) handleShowRevoke(w http.ResponseWriter, r *http.Request, p *Player) {
	_, _ = a.db.Exec("DELETE FROM tr_show_codes WHERE player_id = ?", p.ID)
	ok(w)
}

// scanShowCode handles a scan of somebody's identity code. It reports false when the code is not
// an identity code at all. Caller holds a.mu.
func (a *App) scanShowCode(w http.ResponseWriter, viewer *Player, code string) bool {
	var showerID, exp int64
	if a.db.QueryRow("SELECT player_id, expires_at FROM tr_show_codes WHERE event_id = ? AND code = ?", viewer.EventID, code).Scan(&showerID, &exp) != nil {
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
	// One code, one viewer: a photographed or forwarded code is worthless after the first scan.
	res, err := a.db.Exec("DELETE FROM tr_show_codes WHERE code = ?", code)
	if n, _ := res.RowsAffected(); err != nil || n != 1 {
		writeJSON(w, http.StatusOK, map[string]any{"kind": "unknown"})
		return true
	}
	_, _ = a.db.Exec("INSERT OR IGNORE INTO tr_shows(event_id, shower_id, viewer_id, at) VALUES(?, ?, ?, ?)", viewer.EventID, shower.ID, viewer.ID, now())
	if ev, err := loadEvent(a.db, viewer.EventID); err == nil {
		a.checkVerified(ev)
	}
	a.trPublish(viewer.EventID)
	writeJSON(w, http.StatusOK, map[string]any{"kind": "identity", "realName": shower.RealName, "agentName": shower.AgentName})
	return true
}

// identityView is a player's own record: whose identity he has seen and how far he is himself
// from the official confirmation.
func (a *App) identityView(p *Player) map[string]any {
	seen := []map[string]any{}
	rows, err := a.db.Query(`SELECT s.real_name, s.agent_name, s.dead_at IS NULL FROM tr_shows x JOIN players s ON s.id = x.shower_id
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
	return map[string]any{
		"codeActive": active > 0,
		"seen":       seen, "seenBy": a.seenBy(p.ID), "needed": a.showNeeded(p.EventID),
		"percent": a.showPercent(p.EventID), "verified": a.verified(p.ID),
	}
}
