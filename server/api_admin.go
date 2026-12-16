package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

func (a *App) handleAdminEvents(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Query("SELECT " + eventCols + " FROM events ORDER BY id DESC")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	defer rows.Close()
	out := []*Event{}
	for rows.Next() {
		if e, err := scanEvent(rows); err == nil {
			out = append(out, e)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": out})
}

func (a *App) handleAdminCreateEvent(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name           string          `json:"name"`
		StartsAt       string          `json:"startsAt"`
		Lang           string          `json:"lang"`
		MinFactionSize int             `json:"minFactionSize"`
		Config         json.RawMessage `json:"config"` // optional game configuration (see config.go)
		Mode           string          `json:"mode"`
	}
	if err := readJSONLimit(r, &body, 1<<20); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	cfg, err := readConfig(body.Config)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_config", "detail": err.Error()})
		return
	}
	if cfg == nil {
		cfg = &GameConfig{}
	}
	// The form wins over the file where filled in.
	if n := strings.TrimSpace(body.Name); n != "" {
		cfg.Name = n
	}
	if body.StartsAt != "" {
		cfg.StartsAt = body.StartsAt
	}
	if body.Lang != "" {
		cfg.Lang = body.Lang
	}
	if body.MinFactionSize > 0 {
		cfg.MinFactionSize = body.MinFactionSize
	}
	if body.Mode == ModeTraitors {
		cfg.Mode = ModeTraitors
	}
	if cfg.Name == "" {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	id, err := createEvent(a.db, cfg)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "db", "detail": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"id": id})
}

type adminPlayer struct {
	ID             int64        `json:"id"`
	RealName       string       `json:"realName"`
	Token          string       `json:"token"`
	AgentName      string       `json:"agentName"`
	AgentCode      string       `json:"agentCode"`
	FactionID      int64        `json:"factionId"`
	ShownFactionID int64        `json:"shownFactionId"`
	Chief          bool         `json:"chief"`
	Wallet         int64        `json:"wallet"`
	ParalyzedUntil int64        `json:"paralyzedUntil"`
	Roles          []RoleRow    `json:"roles"`
	Application    *application `json:"application"`
	Voted          bool         `json:"voted"`
}

type adminFaction struct {
	*Faction
	Treasury int64 `json:"treasury"`
}

func (a *App) handleAdminEvent(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	if !okID {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	ev, err := loadEvent(a.db, id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	factions, _ := loadFactions(a.db, id)
	afs := []adminFaction{}
	for _, f := range factions {
		afs = append(afs, adminFaction{Faction: f, Treasury: f.Treasury})
	}
	players, err := loadPlayers(a.db, id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	out := []adminPlayer{}
	for _, p := range players {
		ap := adminPlayer{ID: p.ID, RealName: p.RealName, Token: p.Token, AgentName: p.AgentName, AgentCode: p.AgentCode,
			FactionID: p.FactionID, ShownFactionID: p.ShownFactionID, Chief: p.Chief, Wallet: p.Wallet, ParalyzedUntil: p.ParalyzedUntil}
		ap.Roles, _ = loadRoles(a.db, p.ID)
		var app application
		if a.db.QueryRow("SELECT faction_id, role1, role2 FROM applications WHERE player_id = ?", p.ID).Scan(&app.FactionID, &app.Role1, &app.Role2) == nil {
			ap.Application = &app
		}
		var v int
		_ = a.db.QueryRow("SELECT COUNT(*) FROM votes WHERE player_id = ?", p.ID).Scan(&v)
		ap.Voted = v > 0
		out = append(out, ap)
	}

	rows, err := a.db.Query(`SELECT id, body, created_at FROM messages WHERE event_id = ? AND needs_approval = 1 AND hidden = 0 ORDER BY id`, id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	type pending struct {
		ID   int64  `json:"id"`
		Body string `json:"body"`
		At   int64  `json:"at"`
	}
	queue := []pending{}
	for rows.Next() {
		var p pending
		if rows.Scan(&p.ID, &p.Body, &p.At) == nil {
			queue = append(queue, p)
		}
	}
	rows.Close()

	feed, _ := loadPublicMessages(a.db, id, 0, 50)
	st, _ := loadSelectionStatus(a.db, ev)
	scores, _ := loadScores(a.db, id)
	writeJSON(w, http.StatusOK, map[string]any{
		"event": ev, "factions": afs, "players": out, "pending": queue, "feed": feed,
		"selection": st, "scores": scores, "now": now(),
	})
}

func (a *App) handleAdminAddPlayers(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	if !okID {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	var body struct {
		Names string `json:"names"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	ev, err := loadEvent(a.db, id)
	if err != nil || (ev.Phase != "setup" && ev.Phase != "selection") {
		writeErr(w, http.StatusConflict, "wrong_phase")
		return
	}
	var names []string
	for _, line := range strings.Split(body.Names, "\n") {
		if n := strings.TrimSpace(line); n != "" {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		writeErr(w, http.StatusBadRequest, "no_names")
		return
	}
	if err := addPlayers(a.db, id, names); err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	a.hub.publish(id, "selection", nil)
	ok(w)
}

func (a *App) handleAdminPhase(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	if !okID {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	var body struct {
		Phase   string `json:"phase"`
		Minutes int    `json:"minutes"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	ev, err := loadEvent(a.db, id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	switch {
	case body.Phase == "selection" && ev.Phase == "setup":
		minutes := body.Minutes
		if minutes <= 0 {
			minutes = 45
		}
		_, err = a.db.Exec("UPDATE events SET phase = 'selection', selection_deadline = ? WHERE id = ?", now()+int64(minutes)*60, id)
		a.notifyAll(id, "notify.selection")
	case body.Phase == "game" && ev.Phase == "selection":
		err = a.lockSelection(id)
	case body.Phase == "ended" && ev.Phase == "game":
		_, err = a.db.Exec("UPDATE events SET phase = 'ended' WHERE id = ?", id)
		a.endGameBonus(id)
		a.notifyAll(id, "notify.phase")
	case body.Phase == "game" && ev.Phase == "ended":
		_, err = a.db.Exec("UPDATE events SET phase = 'game' WHERE id = ?", id)
	default:
		writeErr(w, http.StatusConflict, "bad_transition")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.hub.publish(id, "event", nil)
	ok(w)
}

func (a *App) notifyAll(eventID int64, key string) {
	players, _ := loadPlayers(a.db, eventID)
	ids := make([]int64, 0, len(players))
	for _, p := range players {
		ids = append(ids, p.ID)
	}
	a.push.notify(ids, key)
}

func (a *App) handleAdminLock(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	if !okID {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	if err := a.lockSelection(id); err != nil {
		if errors.Is(err, errWrongPhase) {
			writeErr(w, http.StatusConflict, "wrong_phase")
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	ok(w)
}

// handleAdminAnnounce posts a message signed by Ústředí (HQ), delivered immediately.
func (a *App) handleAdminAnnounce(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	if !okID {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	var body struct {
		Body string `json:"body"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	text, valid := cleanBody(body.Body, 500)
	if !valid {
		writeErr(w, http.StatusBadRequest, "bad_body")
		return
	}
	t := now()
	if _, err := a.db.Exec(`INSERT INTO messages(event_id, channel, signature, body, created_at, deliver_at, delivered)
		VALUES(?, 'public', 'hq', ?, ?, ?, 1)`, id, text, t, t); err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	a.hub.publish(id, "public", nil)
	ok(w)
}

func (a *App) handleAdminModerate(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	if !okID {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	var body struct {
		Action string `json:"action"` // approve | hide
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	var eventID int64
	if err := a.db.QueryRow("SELECT event_id FROM messages WHERE id = ?", id).Scan(&eventID); err != nil {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	var err error
	switch body.Action {
	case "approve":
		_, err = a.db.Exec("UPDATE messages SET needs_approval = 0, delivered = 1, deliver_at = ? WHERE id = ?", now(), id)
	case "hide":
		_, err = a.db.Exec("UPDATE messages SET hidden = 1 WHERE id = ?", id)
	default:
		writeErr(w, http.StatusBadRequest, "bad_action")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	a.hub.publish(eventID, "public", nil)
	ok(w)
}

func (a *App) handleAdminDeletePlayer(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	if !okID {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	p, err := loadPlayer(a.db, "id = ?", id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	if _, err := a.db.Exec("DELETE FROM players WHERE id = ?", id); err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	a.hub.publish(p.EventID, "selection", nil)
	ok(w)
}

func (a *App) handleAdminPlayerMoney(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	if !okID {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	var body struct {
		Amount int64  `json:"amount"`
		Note   string `json:"note"`
	}
	if err := readJSON(r, &body); err != nil || body.Amount == 0 {
		writeErr(w, http.StatusBadRequest, "bad_amount")
		return
	}
	p, err := loadPlayer(a.db, "id = ?", id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	note, _ := cleanBody(body.Note, 120)
	a.mu.Lock()
	if body.Amount > 0 {
		err = a.moveMoney(p.EventID, "bank", 0, "wallet", p.ID, body.Amount, note)
	} else {
		err = a.moveMoney(p.EventID, "wallet", p.ID, "bank", 0, -body.Amount, note)
	}
	a.mu.Unlock()
	if errors.Is(err, errInsufficient) {
		writeErr(w, http.StatusConflict, "insufficient_funds")
		return
	} else if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	a.hub.publishTo(p.EventID, "money", p.ID)
	ok(w)
}

func (a *App) handleAdminFactionMoney(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	if !okID {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	var body struct {
		Amount int64  `json:"amount"`
		Note   string `json:"note"`
	}
	if err := readJSON(r, &body); err != nil || body.Amount == 0 {
		writeErr(w, http.StatusBadRequest, "bad_amount")
		return
	}
	var eventID int64
	if err := a.db.QueryRow("SELECT event_id FROM factions WHERE id = ?", id).Scan(&eventID); err != nil {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	note, _ := cleanBody(body.Note, 120)
	var err error
	a.mu.Lock()
	if body.Amount > 0 {
		err = a.moveMoney(eventID, "bank", 0, "treasury", id, body.Amount, note)
	} else {
		err = a.moveMoney(eventID, "treasury", id, "bank", 0, -body.Amount, note)
	}
	a.mu.Unlock()
	if errors.Is(err, errInsufficient) {
		writeErr(w, http.StatusConflict, "insufficient_funds")
		return
	} else if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	viewers, _ := factionViewerIDs(a.db, id)
	a.hub.publish(eventID, "faction", viewers)
	ok(w)
}

// handleAdminParalyze sets or clears a paralysis (testing and manual corrections by Řídicí).
func (a *App) handleAdminParalyze(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	if !okID {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	var body struct {
		Minutes int `json:"minutes"`
	}
	if err := readJSON(r, &body); err != nil || body.Minutes < 0 {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	p, err := loadPlayer(a.db, "id = ?", id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	var until any
	if body.Minutes > 0 {
		until = now() + int64(body.Minutes)*60
	}
	if _, err := a.db.Exec("UPDATE players SET paralyzed_until = ? WHERE id = ?", until, id); err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	a.hub.publishTo(p.EventID, "me", p.ID)
	ok(w)
}
