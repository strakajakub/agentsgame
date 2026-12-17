package main

import (
	"net/http"
	"sort"
)

// Public endpoints need no login: the Veřejná page anyone can open and the projected screen.

func (a *App) handleEventPublic(w http.ResponseWriter, r *http.Request) {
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
	msgs, err := loadPublicMessages(a.db, id, 0, 200)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"event":    map[string]any{"id": ev.ID, "name": ev.Name, "phase": ev.Phase, "lang": ev.Lang},
		"factions": factions, "messages": msgs, "now": now(),
	})
}

// handleGuestPost lets anybody (also non-players) post anonymously. Řídicí approves it first.
func (a *App) handleGuestPost(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	if !okID {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	ev, err := loadEvent(a.db, id)
	if err != nil || (ev.Phase != "selection" && ev.Phase != "game") {
		writeErr(w, http.StatusConflict, "wrong_phase")
		return
	}
	var body struct {
		Body string `json:"body"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	text, valid := cleanBody(body.Body, 300)
	if !valid {
		writeErr(w, http.StatusBadRequest, "bad_body")
		return
	}
	var pending int
	_ = a.db.QueryRow("SELECT COUNT(*) FROM messages WHERE event_id = ? AND needs_approval = 1 AND hidden = 0", id).Scan(&pending)
	if pending > 50 {
		writeErr(w, http.StatusTooManyRequests, "queue_full")
		return
	}
	t := now()
	if _, err := a.db.Exec(`INSERT INTO messages(event_id, channel, signature, body, created_at, deliver_at, needs_approval)
		VALUES(?, 'public', 'guest', ?, ?, ?, 1)`, id, text, t, t); err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	ok(w)
}

func (a *App) handleScreen(w http.ResponseWriter, r *http.Request) {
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
	msgs, _ := loadPublicMessages(a.db, id, 0, 40)
	resp := map[string]any{
		"event": map[string]any{"id": ev.ID, "name": ev.Name, "phase": ev.Phase, "lang": ev.Lang, "selectionDeadline": ev.SelectionDeadline,
			"act": ev.Act, "actName": ev.ActName(ev.Act, ev.Lang)},
		"factions": factions, "messages": msgs, "now": now(),
	}
	if ev.Mode == ModeTraitors {
		resp["mode"] = ModeTraitors
		st := a.publicState(ev)
		polls := []map[string]any{}
		for _, p := range a.adminPolls(id) {
			if !pollForTraitors(p["kind"].(string)) {
				polls = append(polls, map[string]any{"kind": p["kind"], "votes": p["votes"], "voters": p["voters"], "runoff": p["runoff"]})
			}
		}
		st["polls"] = polls
		// The projector is open to anybody: names only, no player ids or agent keys.
		delete(st, "agents")
		names := []string{}
		for _, pl := range a.living(id, "") {
			if a.verified(pl.ID) {
				names = append(names, pl.RealName+" ✅")
			} else {
				names = append(names, pl.RealName)
			}
		}
		sort.Strings(names)
		st["alive"] = names
		resp["traitors"] = st
	}
	switch ev.Phase {
	case "selection":
		if st, err := loadSelectionStatus(a.db, ev); err == nil {
			counts := map[int64]int{}
			for _, f := range st.Factions {
				counts[f.ID] = f.Count
			}
			resp["selection"] = map[string]any{"votes": st.Votes, "total": st.Total, "needed": st.Needed, "counts": counts, "factionsOk": st.FactionsOK}
		}
	case "game", "ended":
		resp["scores"], _ = loadScores(a.db, id)
	}
	writeJSON(w, http.StatusOK, resp)
}
