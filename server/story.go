package main

import (
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
)

// ---- Rules of the story (tunable) --------------------------------------------------------------

const (
	moleRetry = 10 * 60 // after a wrong mole guess the team waits this long

	fragmentBonus = 15 // most fragments at the end of the game

	bailoutBelow  = 5  // a faction treasury under this gets one emergency loan …
	bailoutAmount = 10 // … of this much

	runawayRatio  = 1.4 // from act 2: leader has this many times the second faction …
	runawayMargin = 20  // … and at least this much more → HQ helps the poorest faction
	runawayAid    = 10

	quietAfter = 20 * 60 // no ability or mission activity for this long → HQ nudges
)

func factionLabel(lang string, f *Faction) string {
	if lang == "en" {
		return f.NameEN
	}
	return f.NameCS
}

// ---- Mission codes -----------------------------------------------------------------------------

func newMissionCode(q queryer) string {
	for {
		c := "M" + randCode(6)
		var n int
		if q.QueryRow("SELECT COUNT(*) FROM missions WHERE code = ?", c).Scan(&n) == nil && n == 0 {
			return c
		}
	}
}

// ---- HQ posts ----------------------------------------------------------------------------------

func (a *App) hqPost(eventID int64, body string) {
	t := now()
	if _, err := a.db.Exec(`INSERT INTO messages(event_id, channel, signature, body, created_at, deliver_at, delivered)
		VALUES(?, 'public', 'hq', ?, ?, ?, 1)`, eventID, body, t, t); err != nil {
		log.Printf("hq post: %v", err)
		return
	}
	a.hub.publish(eventID, "public", nil)
}

// fireOnce marks a trigger key as fired; true only the first time.
func (a *App) fireOnce(eventID int64, key string) bool {
	res, err := a.db.Exec("INSERT OR IGNORE INTO triggers_fired(event_id, key, fired_at) VALUES(?, ?, ?)", eventID, key, now())
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n == 1
}

func (a *App) triggerPost(ev *Event, key string, args ...any) {
	a.hqPost(ev.ID, fmt.Sprintf(ev.settings.trigger(key, ev.Lang), args...))
}

// ---- Acts --------------------------------------------------------------------------------------

func (a *App) startAct(eventID int64, act int) error {
	ev, err := loadEvent(a.db, eventID)
	if err != nil {
		return err
	}
	if _, err := a.db.Exec("UPDATE events SET act = ?, act_started_at = ? WHERE id = ?", act, now(), eventID); err != nil {
		return err
	}
	if act == ev.ActCount() {
		a.wakeSleepers(eventID)
	}
	a.hub.publish(eventID, "event", nil)
	a.hub.publish(eventID, "missions", nil)
	return nil
}

// storyTick runs from the scheduler: scheduled HQ posts and automatic triggers of running games.
func (a *App) storyTick(withTriggers bool) {
	rows, err := a.db.Query("SELECT id FROM events WHERE phase = 'game' AND act > 0")
	if err != nil {
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		ev, err := loadEvent(a.db, id)
		if err != nil {
			continue
		}
		a.fireDueBeats(ev)
		if withTriggers {
			a.checkTriggers(ev)
		}
	}
}

func (a *App) fireDueBeats(ev *Event) {
	rows, err := a.db.Query(`SELECT id, body, push FROM story_beats
		WHERE event_id = ? AND act = ? AND fired_at IS NULL AND ? + offset_min * 60 <= ? ORDER BY offset_min, id`,
		ev.ID, ev.Act, ev.ActStartedAt, now())
	if err != nil {
		return
	}
	type beat struct {
		id   int64
		body string
		push bool
	}
	var due []beat
	for rows.Next() {
		var b beat
		if rows.Scan(&b.id, &b.body, &b.push) == nil {
			due = append(due, b)
		}
	}
	rows.Close()
	for _, b := range due {
		a.fireBeat(ev.ID, b.id, b.body, b.push)
	}
}

func (a *App) fireBeat(eventID, beatID int64, body string, push bool) {
	_, _ = a.db.Exec("UPDATE story_beats SET fired_at = ? WHERE id = ?", now(), beatID)
	a.hqPost(eventID, body)
	if push {
		a.notifyAll(eventID, "notify.hq")
	}
	a.hub.publish(eventID, "story", nil)
}

// checkTriggers fires the automatic story events. Each fires once (per act or per faction where noted).
func (a *App) checkTriggers(ev *Event) {
	t := now()
	var n int

	if a.db.QueryRow("SELECT COUNT(*) FROM stickers WHERE event_id = ? AND status = 'used'", ev.ID).Scan(&n) == nil && n > 0 &&
		a.fireOnce(ev.ID, "first_hit") {
		a.triggerPost(ev, "first_hit")
	}

	var convicted string
	if a.db.QueryRow("SELECT real_name FROM players WHERE event_id = ? AND convicted_assassin = 1 LIMIT 1", ev.ID).Scan(&convicted) == nil &&
		a.fireOnce(ev.ID, "first_conviction") {
		a.triggerPost(ev, "first_conviction", convicted)
	}

	if a.paralyzedCount(ev.ID) >= epidemicSize && a.fireOnce(ev.ID, fmt.Sprintf("epidemic_%d", ev.Act)) {
		a.triggerPost(ev, "epidemic")
		a.hub.publish(ev.ID, "ability", nil)
	}

	factions, _ := loadFactions(a.db, ev.ID)
	for _, f := range factions {
		if f.Independent || f.Treasury >= bailoutBelow {
			continue
		}
		if a.fireOnce(ev.ID, fmt.Sprintf("bailout_%d", f.ID)) {
			a.mu.Lock()
			_ = a.moveMoney(ev.ID, "bank", 0, "treasury", f.ID, bailoutAmount, "pomoc Ústředí")
			a.mu.Unlock()
			a.triggerPost(ev, "bailout", factionLabel(ev.Lang, f), bailoutAmount)
			a.publishFaction(ev.ID, f.ID)
		}
	}

	if ev.Act >= 2 {
		scores, _ := loadScores(a.db, ev.ID)
		if len(scores) >= 2 {
			sort.Slice(scores, func(i, j int) bool { return scores[i].Total > scores[j].Total })
			lead, second, last := scores[0], scores[1], scores[len(scores)-1]
			if float64(lead.Total) >= runawayRatio*float64(second.Total) && lead.Total-second.Total >= runawayMargin &&
				a.fireOnce(ev.ID, fmt.Sprintf("runaway_%d", ev.Act)) {
				a.mu.Lock()
				_ = a.moveMoney(ev.ID, "bank", 0, "treasury", last.FactionID, runawayAid, "pomoc Ústředí")
				a.mu.Unlock()
				a.triggerPost(ev, "runaway", factionLabel(ev.Lang, findFaction(factions, lead.FactionID)),
					factionLabel(ev.Lang, findFaction(factions, last.FactionID)), runawayAid)
				a.publishFaction(ev.ID, last.FactionID)
			}
		}
	}

	var found, total int
	_ = a.db.QueryRow(`SELECT COUNT(DISTINCT c.mission_id) FROM mission_claims c JOIN missions m ON m.id = c.mission_id
		WHERE m.event_id = ? AND m.tag = 'fragment' AND c.status = 'approved'`, ev.ID).Scan(&found)
	_ = a.db.QueryRow("SELECT COUNT(*) FROM missions WHERE event_id = ? AND tag = 'fragment'", ev.ID).Scan(&total)
	if found >= 3 && total > 3 && a.fireOnce(ev.ID, "fragments_3") {
		a.triggerPost(ev, "fragments_3")
	}
	if total > 0 && found >= total && a.fireOnce(ev.ID, "fragments_all") {
		a.triggerPost(ev, "fragments_all")
	}

	if t-ev.ActStartedAt >= quietAfter {
		var recent int
		_ = a.db.QueryRow(`SELECT (SELECT COUNT(*) FROM ability_uses WHERE event_id = ? AND created_at > ?)
			+ (SELECT COUNT(*) FROM mission_claims WHERE event_id = ? AND created_at > ?)`, ev.ID, t-quietAfter, ev.ID, t-quietAfter).Scan(&recent)
		if recent == 0 && a.fireOnce(ev.ID, fmt.Sprintf("quiet_%d", ev.Act)) {
			a.triggerPost(ev, "quiet")
		}
	}
}

func (a *App) publishFaction(eventID, factionID int64) {
	viewers, _ := factionViewerIDs(a.db, factionID)
	a.hub.publish(eventID, "faction", viewers)
	a.hub.publish(eventID, "money", viewers)
}

// endGameBonus gives the fragment bonus to the team holding most fragments (no bonus on a tie).
func (a *App) endGameBonus(eventID int64) {
	ev, err := loadEvent(a.db, eventID)
	if err != nil || !a.fireOnce(eventID, "end_bonus") {
		return
	}
	rows, err := a.db.Query(`SELECT COALESCE(c.faction_id, 0), c.player_id, COUNT(*) FROM mission_claims c JOIN missions m ON m.id = c.mission_id
		WHERE m.event_id = ? AND m.tag = 'fragment' AND c.status = 'approved'
		GROUP BY COALESCE(c.faction_id, -c.player_id)`, eventID)
	if err != nil {
		return
	}
	type team struct{ faction, player, n int64 }
	var teams []team
	for rows.Next() {
		var x team
		if rows.Scan(&x.faction, &x.player, &x.n) == nil {
			teams = append(teams, x)
		}
	}
	rows.Close()
	if len(teams) == 0 {
		return
	}
	sort.Slice(teams, func(i, j int) bool { return teams[i].n > teams[j].n })
	if len(teams) > 1 && teams[0].n == teams[1].n {
		a.triggerPost(ev, "end_tie")
		return
	}
	w := teams[0]
	a.mu.Lock()
	defer a.mu.Unlock()
	if w.faction != 0 {
		factions, _ := loadFactions(a.db, eventID)
		_ = a.moveMoney(eventID, "bank", 0, "treasury", w.faction, fragmentBonus, "prémie za fragmenty")
		a.triggerPost(ev, "end_bonus", factionLabel(ev.Lang, findFaction(factions, w.faction)), fragmentBonus)
		a.publishFaction(eventID, w.faction)
	} else {
		p, err := loadPlayer(a.db, "id = ?", w.player)
		if err != nil {
			return
		}
		_ = a.moveMoney(eventID, "bank", 0, "wallet", p.ID, fragmentBonus, "prémie za fragmenty")
		a.triggerPost(ev, "end_bonus", p.AgentName, fragmentBonus)
		a.hub.publishTo(eventID, "money", p.ID)
	}
}

// ---- Missions: player side ---------------------------------------------------------------------

type mission struct {
	ID        int64  `json:"id"`
	Act       int    `json:"act"`
	Kind      string `json:"kind"`
	Scope     string `json:"scope"`
	Tag       string `json:"tag,omitempty"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	Code      string `json:"code,omitempty"` // admin only
	Reward    int64  `json:"reward"`
	Exclusive bool   `json:"exclusive"`
	Hidden    bool   `json:"hidden"`
}

const missionCols = "id, act, kind, scope, tag, title, body, COALESCE(code, ''), reward, exclusive, hidden"

func scanMissionRow(s scanner) (*mission, error) {
	m := &mission{}
	return m, s.Scan(&m.ID, &m.Act, &m.Kind, &m.Scope, &m.Tag, &m.Title, &m.Body, &m.Code, &m.Reward, &m.Exclusive, &m.Hidden)
}

// team identifies who completes missions: the real faction, or the player himself when independent.
type team struct {
	factionID   int64 // 0 for an independent
	playerID    int64
	independent bool
}

func (a *App) teamOf(p *Player) team {
	factions, _ := loadFactions(a.db, p.EventID)
	f := findFaction(factions, p.FactionID)
	if f == nil || f.Independent {
		return team{playerID: p.ID, independent: true}
	}
	return team{factionID: f.ID, playerID: p.ID}
}

func (t team) where() (string, int64) {
	if t.independent {
		return "c.player_id = ? AND c.faction_id IS NULL", t.playerID
	}
	return "c.faction_id = ?", t.factionID
}

func (m *mission) visibleTo(t team) bool {
	switch m.Scope {
	case "factions":
		return !t.independent
	case "independent":
		return t.independent
	}
	return true
}

type playerMission struct {
	*mission
	Status  string `json:"status"` // open | pending | done | rejected | taken
	RetryAt int64  `json:"retryAt,omitempty"`
	Answer  string `json:"answer,omitempty"`
}

func (a *App) missionStatus(m *mission, t team) (status string, retryAt int64, answer string) {
	w, arg := t.where()
	var st string
	var at int64
	err := a.db.QueryRow("SELECT c.status, c.created_at, c.answer FROM mission_claims c WHERE c.mission_id = ? AND "+w+
		" ORDER BY (c.status = 'approved') DESC, c.id DESC LIMIT 1", m.ID, arg).Scan(&st, &at, &answer)
	if err == nil {
		switch st {
		case "approved":
			return "done", 0, answer
		case "pending":
			return "pending", 0, answer
		case "rejected":
			status = "rejected"
			if m.Kind == "mole" && at+moleRetry > now() {
				retryAt = at + moleRetry
			}
		}
	}
	if m.Exclusive {
		var n int
		_ = a.db.QueryRow("SELECT COUNT(*) FROM mission_claims WHERE mission_id = ? AND status = 'approved'", m.ID).Scan(&n)
		if n > 0 {
			return "taken", 0, ""
		}
	}
	if status == "" {
		status = "open"
	}
	return status, retryAt, answer
}

func (a *App) handleMissions(w http.ResponseWriter, r *http.Request, p *Player) {
	ev, err := loadEvent(a.db, p.EventID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	resp := map[string]any{"act": ev.Act, "actName": ev.ActName(ev.Act, p.Lang), "missions": []playerMission{}, "now": now()}
	if ev.Phase != "game" && ev.Phase != "ended" {
		writeJSON(w, http.StatusOK, resp)
		return
	}
	rows, err := a.db.Query("SELECT "+missionCols+" FROM missions WHERE event_id = ? AND hidden = 0 AND act <= ? ORDER BY act DESC, sort, id", p.EventID, ev.Act)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	var ms []*mission
	for rows.Next() {
		if m, err := scanMissionRow(rows); err == nil {
			m.Code = ""
			ms = append(ms, m)
		}
	}
	rows.Close()
	t := a.teamOf(p)
	out := []playerMission{}
	for _, m := range ms {
		if !m.visibleTo(t) {
			continue
		}
		pm := playerMission{mission: m}
		pm.Status, pm.RetryAt, pm.Answer = a.missionStatus(m, t)
		out = append(out, pm)
	}
	resp["missions"] = out
	writeJSON(w, http.StatusOK, resp)
}

func (a *App) handleClaimMission(w http.ResponseWriter, r *http.Request, p *Player) {
	id, okID := pathID(r, "id")
	var body struct {
		Answer string `json:"answer"`
	}
	if !okID || readJSON(r, &body) != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	if !a.gameActionAllowed(w, p) {
		return
	}
	m, err := scanMissionRow(a.db.QueryRow("SELECT "+missionCols+" FROM missions WHERE id = ? AND event_id = ?", id, p.EventID))
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	res, code, status := a.claimMission(p, m, body.Answer)
	if code != "" {
		writeErr(w, status, code)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// scanMission handles a scanned mission code (the QR on a fragment card, a dead drop …).
func (a *App) scanMission(w http.ResponseWriter, p *Player, code string) {
	m, err := scanMissionRow(a.db.QueryRow("SELECT "+missionCols+" FROM missions WHERE event_id = ? AND code = ?", p.EventID, code))
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"kind": "unknown"})
		return
	}
	res, errCode, _ := a.claimMission(p, m, code)
	out := map[string]any{"kind": "mission", "title": m.Title, "reward": m.Reward}
	if errCode != "" {
		out["state"] = errCode
	} else {
		out["state"] = res["status"]
	}
	writeJSON(w, http.StatusOK, out)
}

// claimMission returns (result, "", 0) or ("", errorCode, httpStatus).
func (a *App) claimMission(p *Player, m *mission, answer string) (map[string]any, string, int) {
	ev, err := loadEvent(a.db, p.EventID)
	if err != nil {
		return nil, "db", http.StatusInternalServerError
	}
	t := a.teamOf(p)
	if m.Hidden || m.Act > ev.Act || !m.visibleTo(t) {
		return nil, "mission_closed", http.StatusConflict
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	status, retryAt, _ := a.missionStatus(m, t)
	switch status {
	case "done":
		return nil, "already_done", http.StatusConflict
	case "pending":
		return nil, "already_pending", http.StatusConflict
	case "taken":
		return nil, "mission_taken", http.StatusConflict
	}
	if retryAt > now() {
		return nil, "cooldown", http.StatusConflict
	}
	answer = strings.TrimSpace(answer)
	if len([]rune(answer)) > 300 {
		return nil, "bad_body", http.StatusBadRequest
	}

	switch m.Kind {
	case "code":
		if normalizeCode(answer) != m.Code {
			return nil, "wrong_code", http.StatusBadRequest
		}
		a.approveClaim(ev, m, t, p, answer)
		return map[string]any{"status": "done", "reward": m.Reward}, "", 0
	case "mole":
		mole, err := loadPlayer(a.db, "event_id = ? AND agent_name = ?", p.EventID, answer)
		if err == nil && mole.ID != p.ID && mole.ShownFactionID != 0 && mole.ShownFactionID == p.DisplayFactionID() {
			a.approveClaim(ev, m, t, p, answer)
			factions, _ := loadFactions(a.db, p.EventID)
			if f := findFaction(factions, p.DisplayFactionID()); f != nil {
				a.triggerPost(ev, "mole_found", factionLabel(ev.Lang, f))
			}
			return map[string]any{"status": "done", "reward": m.Reward}, "", 0
		}
		a.insertClaim(m, t, p, answer, "rejected")
		a.hub.publish(p.EventID, "missions", nil)
		return map[string]any{"status": "rejected", "retryAt": now() + moleRetry}, "", 0
	default:
		a.insertClaim(m, t, p, answer, "pending")
		a.hub.publish(p.EventID, "missions", nil)
		return map[string]any{"status": "pending"}, "", 0
	}
}

func (a *App) insertClaim(m *mission, t team, p *Player, answer, status string) int64 {
	var fid any
	if !t.independent {
		fid = t.factionID
	}
	var resolved any
	if status != "pending" {
		resolved = now()
	}
	res, err := a.db.Exec(`INSERT INTO mission_claims(mission_id, event_id, player_id, faction_id, answer, status, created_at, resolved_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?)`, m.ID, p.EventID, p.ID, fid, answer, status, now(), resolved)
	if err != nil {
		return 0
	}
	id, _ := res.LastInsertId()
	return id
}

// approveClaim records an approved claim and pays the reward. Callers hold a.mu.
func (a *App) approveClaim(ev *Event, m *mission, t team, p *Player, answer string) {
	a.insertClaim(m, t, p, answer, "approved")
	a.payMission(ev, m, t, p.ID)
}

func (a *App) payMission(ev *Event, m *mission, t team, playerID int64) {
	if m.Reward > 0 {
		note := "mise: " + m.Title
		if t.independent {
			_ = a.moveMoney(ev.ID, "bank", 0, "wallet", playerID, m.Reward, note)
			a.hub.publishTo(ev.ID, "money", playerID)
		} else {
			_ = a.moveMoney(ev.ID, "bank", 0, "treasury", t.factionID, m.Reward, note)
			a.publishFaction(ev.ID, t.factionID)
		}
	}
	if m.Tag == "fragment" {
		a.triggerPost(ev, "fragment_found", m.Title)
	}
	a.hub.publish(ev.ID, "missions", nil)
}

// ---- Missions and story: admin side ------------------------------------------------------------

type adminClaim struct {
	ID        int64  `json:"id"`
	MissionID int64  `json:"missionId"`
	AgentName string `json:"agentName"`
	RealName  string `json:"realName"`
	FactionID int64  `json:"factionId"`
	Answer    string `json:"answer"`
	Status    string `json:"status"`
	At        int64  `json:"at"`
}

type adminBeat struct {
	ID        int64  `json:"id"`
	Act       int    `json:"act"`
	OffsetMin int    `json:"offsetMin"`
	Body      string `json:"body"`
	Push      bool   `json:"push"`
	FiredAt   int64  `json:"firedAt"`
}

func (a *App) handleAdminStory(w http.ResponseWriter, r *http.Request) {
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
	beats := []adminBeat{}
	rows, err := a.db.Query("SELECT id, act, offset_min, body, push, COALESCE(fired_at, 0) FROM story_beats WHERE event_id = ? ORDER BY act, offset_min, id", id)
	if err == nil {
		for rows.Next() {
			var b adminBeat
			if rows.Scan(&b.ID, &b.Act, &b.OffsetMin, &b.Body, &b.Push, &b.FiredAt) == nil {
				beats = append(beats, b)
			}
		}
		rows.Close()
	}
	missions := []*mission{}
	rows, err = a.db.Query("SELECT "+missionCols+" FROM missions WHERE event_id = ? ORDER BY act, sort, id", id)
	if err == nil {
		for rows.Next() {
			if m, err := scanMissionRow(rows); err == nil {
				missions = append(missions, m)
			}
		}
		rows.Close()
	}
	claims := []adminClaim{}
	rows, err = a.db.Query(`SELECT c.id, c.mission_id, p.agent_name, p.real_name, COALESCE(c.faction_id, 0), c.answer, c.status, c.created_at
		FROM mission_claims c JOIN players p ON p.id = c.player_id WHERE c.event_id = ? ORDER BY c.id DESC`, id)
	if err == nil {
		for rows.Next() {
			var c adminClaim
			if rows.Scan(&c.ID, &c.MissionID, &c.AgentName, &c.RealName, &c.FactionID, &c.Answer, &c.Status, &c.At) == nil {
				claims = append(claims, c)
			}
		}
		rows.Close()
	}
	triggers := []map[string]any{}
	rows, err = a.db.Query("SELECT key, fired_at FROM triggers_fired WHERE event_id = ? ORDER BY fired_at DESC", id)
	if err == nil {
		for rows.Next() {
			var k string
			var at int64
			if rows.Scan(&k, &at) == nil {
				triggers = append(triggers, map[string]any{"key": k, "at": at})
			}
		}
		rows.Close()
	}
	factions, _ := loadFactions(a.db, id)
	writeJSON(w, http.StatusOK, map[string]any{
		"event": ev, "actNames": ev.ActNames(), "beats": beats, "missions": missions, "claims": claims,
		"triggers": triggers, "factions": factions, "now": now(),
	})
}

func (a *App) handleAdminAct(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	var body struct {
		Act int `json:"act"`
	}
	if !okID || readJSON(r, &body) != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	ev, err := loadEvent(a.db, id)
	if err != nil || ev.Phase != "game" {
		writeErr(w, http.StatusConflict, "wrong_phase")
		return
	}
	if body.Act < 1 || body.Act > ev.ActCount() {
		writeErr(w, http.StatusBadRequest, "bad_act")
		return
	}
	if err := a.startAct(id, body.Act); err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	ok(w)
}

func (a *App) handleAdminSaveBeat(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	var b adminBeat
	ev, err := loadEvent(a.db, id)
	if !okID || err != nil || readJSON(r, &b) != nil || b.Act < 1 || b.Act > ev.ActCount() || b.OffsetMin < 0 {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	text, valid := cleanBody(b.Body, 500)
	if !valid {
		writeErr(w, http.StatusBadRequest, "bad_body")
		return
	}
	if b.ID == 0 {
		_, err = a.db.Exec("INSERT INTO story_beats(event_id, act, offset_min, body, push) VALUES(?, ?, ?, ?, ?)", id, b.Act, b.OffsetMin, text, b.Push)
	} else {
		_, err = a.db.Exec("UPDATE story_beats SET act = ?, offset_min = ?, body = ?, push = ? WHERE id = ? AND event_id = ?", b.Act, b.OffsetMin, text, b.Push, b.ID, id)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	ok(w)
}

func (a *App) handleAdminDeleteBeat(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	if !okID {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	_, _ = a.db.Exec("DELETE FROM story_beats WHERE id = ?", id)
	ok(w)
}

func (a *App) handleAdminFireBeat(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	var eventID int64
	var body string
	var push bool
	if !okID || a.db.QueryRow("SELECT event_id, body, push FROM story_beats WHERE id = ?", id).Scan(&eventID, &body, &push) != nil {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	a.fireBeat(eventID, id, body, push)
	ok(w)
}

func (a *App) handleAdminSaveMission(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	var m mission
	ev, err := loadEvent(a.db, id)
	if !okID || err != nil || readJSON(r, &m) != nil || m.Act < 1 || m.Act > ev.ActCount() || m.Reward < 0 {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	title, valid := cleanBody(m.Title, 80)
	if !valid {
		writeErr(w, http.StatusBadRequest, "bad_body")
		return
	}
	text := strings.TrimSpace(m.Body)
	if m.Kind != "manual" && m.Kind != "code" && m.Kind != "mole" {
		m.Kind = "manual"
	}
	if m.Scope != "all" && m.Scope != "factions" && m.Scope != "independent" {
		m.Scope = "all"
	}
	if m.Tag != "fragment" {
		m.Tag = ""
	}
	if m.ID == 0 {
		var code any
		if m.Kind == "code" {
			code = newMissionCode(a.db)
		}
		_, err = a.db.Exec(`INSERT INTO missions(event_id, act, kind, scope, tag, title, body, code, reward, exclusive, hidden, sort)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, (SELECT COALESCE(MAX(sort), 0) + 1 FROM missions WHERE event_id = ?))`,
			id, m.Act, m.Kind, m.Scope, m.Tag, title, text, code, m.Reward, m.Exclusive, m.Hidden, id)
	} else {
		_, err = a.db.Exec(`UPDATE missions SET act = ?, kind = ?, scope = ?, tag = ?, title = ?, body = ?, reward = ?, exclusive = ?, hidden = ?,
			code = CASE WHEN ? = 'code' THEN COALESCE(code, ?) ELSE code END WHERE id = ? AND event_id = ?`,
			m.Act, m.Kind, m.Scope, m.Tag, title, text, m.Reward, m.Exclusive, m.Hidden, m.Kind, newMissionCode(a.db), m.ID, id)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	a.hub.publish(id, "missions", nil)
	ok(w)
}

func (a *App) handleAdminDeleteMission(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	var eventID int64
	if !okID || a.db.QueryRow("SELECT event_id FROM missions WHERE id = ?", id).Scan(&eventID) != nil {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	var n int
	_ = a.db.QueryRow("SELECT COUNT(*) FROM mission_claims WHERE mission_id = ? AND status = 'approved'", id).Scan(&n)
	if n > 0 {
		writeErr(w, http.StatusConflict, "has_claims") // hide it instead, the money was already paid
		return
	}
	_, _ = a.db.Exec("DELETE FROM missions WHERE id = ?", id)
	a.hub.publish(eventID, "missions", nil)
	ok(w)
}

// handleAdminClaim approves or rejects a pending claim of a manual mission.
func (a *App) handleAdminClaim(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	var body struct {
		Approve bool `json:"approve"`
	}
	if !okID || readJSON(r, &body) != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	var missionID, playerID int64
	var factionID sql.NullInt64
	var status string
	if a.db.QueryRow("SELECT mission_id, player_id, faction_id, status FROM mission_claims WHERE id = ?", id).
		Scan(&missionID, &playerID, &factionID, &status) != nil {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	if status != "pending" {
		writeErr(w, http.StatusConflict, "already_resolved")
		return
	}
	m, err := scanMissionRow(a.db.QueryRow("SELECT "+missionCols+" FROM missions WHERE id = ?", missionID))
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	p, err := loadPlayer(a.db, "id = ?", playerID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	ev, _ := loadEvent(a.db, p.EventID)
	if !body.Approve {
		_, _ = a.db.Exec("UPDATE mission_claims SET status = 'rejected', resolved_at = ? WHERE id = ?", now(), id)
		a.hub.publish(p.EventID, "missions", nil)
		a.push.notify([]int64{playerID}, "notify.missionRejected")
		ok(w)
		return
	}
	if m.Exclusive {
		var n int
		_ = a.db.QueryRow("SELECT COUNT(*) FROM mission_claims WHERE mission_id = ? AND status = 'approved'", m.ID).Scan(&n)
		if n > 0 {
			writeErr(w, http.StatusConflict, "mission_taken")
			return
		}
	}
	_, _ = a.db.Exec("UPDATE mission_claims SET status = 'approved', resolved_at = ? WHERE id = ?", now(), id)
	t := team{factionID: factionID.Int64, playerID: playerID, independent: !factionID.Valid}
	a.payMission(ev, m, t, playerID)
	a.push.notify([]int64{playerID}, "notify.missionApproved")
	ok(w)
}
