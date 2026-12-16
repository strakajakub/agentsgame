package main

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
)

// ---- Rules (tunable after a test game) -------------------------------------------------------

const (
	paralysisSeconds = 30 * 60

	freeStickers      = 3 // an assassin activates 3 stickers for free
	stickerPrice      = 8 // every further sticker costs this (same as an antidote)
	stickerReportGift = 2 // first person who reports a sticker seen on someone else

	// Catching an assassin: a correct accusation voids his active stickers and marks him
	// publicly as a convicted assassin (he keeps the ability and may buy new stickers).
	// A wrong accusation is expensive, so random guessing does not pay off.
	accuseBonus   = 3
	accusePenalty = 10

	seduceWindow = 10 * 60 // both records must match within this window
)

const (
	RoleAssassin = "assassin"
	RoleSeducer  = "seducer"
)

// logUse records an ability use. The target faction (for counterintelligence) is the faction the
// target player is seen in, unless the ability targets a faction directly (logUseFaction).
func (a *App) logUse(eventID, actorID int64, ability string, targetID int64, result string) {
	var fid int64
	if targetID != 0 {
		_ = a.db.QueryRow("SELECT COALESCE(shown_faction_id, faction_id, 0) FROM players WHERE id = ?", targetID).Scan(&fid)
	}
	a.logUseFaction(eventID, actorID, ability, targetID, fid, result)
}

func (a *App) logUseFaction(eventID, actorID int64, ability string, targetID, targetFactionID int64, result string) {
	var target, tf any
	if targetID != 0 {
		target = targetID
	}
	if targetFactionID != 0 {
		tf = targetFactionID
	}
	_, _ = a.db.Exec("INSERT INTO ability_uses(event_id, actor_id, ability, target_id, target_faction_id, result, created_at) VALUES(?, ?, ?, ?, ?, ?, ?)",
		eventID, actorID, ability, target, tf, result, now())
	a.hub.publish(eventID, "ability", nil) // counterintelligence feeds and the HQ dashboard refresh
}

func (a *App) lastUse(actorID int64, ability, result string) int64 {
	var t sql.NullInt64
	q := "SELECT MAX(created_at) FROM ability_uses WHERE actor_id = ? AND ability = ?"
	args := []any{actorID, ability}
	if result != "" {
		q += " AND result = ?"
		args = append(args, result)
	}
	_ = a.db.QueryRow(q, args...).Scan(&t)
	return t.Int64
}

// paralyze sets a secret paralysis. Chiefs cannot be paralyzed. Returns false when immune.
func (a *App) paralyze(p *Player) (bool, error) {
	if p.Chief {
		return false, nil
	}
	until := now() + paralysisSeconds
	if a.isTraitors(p.EventID) {
		until = now() + trParalysisSeconds
	}
	if p.ParalyzedUntil > until {
		until = p.ParalyzedUntil
	}
	if _, err := a.db.Exec("UPDATE players SET paralyzed_until = ? WHERE id = ?", until, p.ID); err != nil {
		return false, err
	}
	a.hub.publishTo(p.EventID, "me", p.ID)
	return true, nil
}

// takeUpTo moves at most amount from a wallet to the bank and returns how much was taken. Callers hold a.mu.
func (a *App) takeUpTo(p *Player, amount int64, note string) int64 {
	var wallet int64
	_ = a.db.QueryRow("SELECT wallet FROM players WHERE id = ?", p.ID).Scan(&wallet)
	if wallet < amount {
		amount = wallet
	}
	if amount <= 0 {
		return 0
	}
	if a.moveMoney(p.EventID, "wallet", p.ID, "bank", 0, amount, note) != nil {
		return 0
	}
	return amount
}

func (a *App) playerRoles(p *Player) []RoleRow {
	roles, _ := loadRoles(a.db, p.ID)
	return roles
}

// ---- Players list (real names) ---------------------------------------------------------------

// handlePlayers lists the real people in the game. Everybody knows who came to the party;
// nobody knows which code name belongs to whom.
func (a *App) handlePlayers(w http.ResponseWriter, r *http.Request, p *Player) {
	// A convicted assassin is public knowledge, attached to the real person.
	rows, err := a.db.Query("SELECT id, real_name, convicted_assassin FROM players WHERE event_id = ? AND id <> ? ORDER BY real_name", p.EventID, p.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	defer rows.Close()
	type pl struct {
		ID        int64  `json:"id"`
		RealName  string `json:"realName"`
		Convicted bool   `json:"convictedAssassin"`
	}
	out := []pl{}
	for rows.Next() {
		var x pl
		if rows.Scan(&x.ID, &x.RealName, &x.Convicted) == nil {
			out = append(out, x)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"players": out})
}

// ---- Scanning --------------------------------------------------------------------------------

// normalizeCode accepts a raw code or a URL like https://host/q/CODE.
func normalizeCode(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndex(s, "/q/"); i >= 0 {
		s = s[i+3:]
	}
	s = strings.TrimRight(s, "/")
	return strings.ToUpper(s)
}

type sticker struct {
	ID         int64
	EventID    int64
	Code       string
	AssassinID int64
	Status     string
	ReporterID int64
}

func loadSticker(q queryer, eventID int64, code string) (*sticker, error) {
	s := &sticker{}
	err := q.QueryRow(`SELECT id, event_id, code, COALESCE(assassin_id, 0), status, COALESCE(reporter_id, 0)
		FROM stickers WHERE event_id = ? AND code = ?`, eventID, code).
		Scan(&s.ID, &s.EventID, &s.Code, &s.AssassinID, &s.Status, &s.ReporterID)
	if err != nil {
		return nil, err
	}
	return s, nil
}

func (a *App) handleScan(w http.ResponseWriter, r *http.Request, p *Player) {
	var body struct {
		Code string `json:"code"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	if !a.gameActionAllowed(w, p) {
		return
	}
	code := normalizeCode(body.Code)
	traitors := a.isTraitors(p.EventID)
	if traitors {
		// No identity cards and no missions here; T codes are chain posters and puzzles.
		switch {
		case strings.HasPrefix(code, "T"):
			a.scanTraitorCode(w, p, code)
			return
		case strings.HasPrefix(code, "M"), strings.HasPrefix(code, "A"), strings.HasPrefix(code, "F"):
			writeJSON(w, http.StatusOK, map[string]any{"kind": "unknown"})
			return
		}
	}
	switch {
	case strings.HasPrefix(code, "M"):
		a.scanMission(w, p, code)
		return
	case strings.HasPrefix(code, "A"), strings.HasPrefix(code, "F"):
		a.scanIdentity(w, p, code)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	s, err := loadSticker(a.db, p.EventID, code)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"kind": "unknown"})
		return
	}
	res := map[string]any{"kind": "sticker", "code": s.Code}
	switch s.Status {
	case "free":
		if !hasRole(a.playerRoles(p), RoleAssassin) {
			res["state"] = "inactive"
			break
		}
		var claimed int64
		_ = a.db.QueryRow("SELECT COUNT(*) FROM stickers WHERE assassin_id = ?", p.ID).Scan(&claimed)
		var cost int64
		if traitors {
			if claimed >= trStickers {
				writeErr(w, http.StatusConflict, "no_stickers")
				return
			}
		} else if claimed >= freeStickers {
			cost = stickerPrice
			if err := a.moveMoney(p.EventID, "wallet", p.ID, "bank", 0, cost, "jed"); err != nil {
				if errors.Is(err, errInsufficient) {
					writeErr(w, http.StatusConflict, "insufficient_funds")
				} else {
					writeErr(w, http.StatusInternalServerError, "db")
				}
				return
			}
			a.hub.publishTo(p.EventID, "money", p.ID)
		}
		_, _ = a.db.Exec("UPDATE stickers SET assassin_id = ?, status = 'armed', claimed_at = ? WHERE id = ?", p.ID, now(), s.ID)
		a.logUse(p.EventID, p.ID, "sticker_claim", 0, "")
		res["state"], res["cost"] = "claimed", cost
		a.hub.publishTo(p.EventID, "ability", p.ID)
	case "armed", "reported":
		if s.AssassinID == p.ID {
			res["state"] = "own"
		} else {
			res["state"] = "armed" // the client asks: is it on you, or on somebody else?
		}
	case "used":
		res["state"] = "used"
	default:
		res["state"] = "inactive"
	}
	writeJSON(w, http.StatusOK, res)
}

func (a *App) handleStickerResolve(w http.ResponseWriter, r *http.Request, p *Player) {
	var body struct {
		Code string `json:"code"`
		OnMe bool   `json:"onMe"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	if !a.gameActionAllowed(w, p) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	s, err := loadSticker(a.db, p.EventID, normalizeCode(body.Code))
	if err != nil || (s.Status != "armed" && s.Status != "reported") || s.AssassinID == p.ID {
		writeErr(w, http.StatusConflict, "sticker_inactive")
		return
	}

	if !body.OnMe {
		var bonus int64
		if s.Status == "armed" && s.ReporterID == 0 && !a.isTraitors(p.EventID) {
			bonus = stickerReportGift
			_, _ = a.db.Exec("UPDATE stickers SET status = 'reported', reporter_id = ? WHERE id = ?", p.ID, s.ID)
			_ = a.moveMoney(p.EventID, "bank", 0, "wallet", p.ID, bonus, "nahlášení jedu")
			a.hub.publishTo(p.EventID, "money", p.ID)
		}
		writeJSON(w, http.StatusOK, map[string]any{"state": "reported", "bonus": bonus})
		return
	}

	_, _ = a.db.Exec("UPDATE stickers SET status = 'used', victim_id = ?, used_at = ? WHERE id = ?", p.ID, now(), s.ID)

	// A bodyguard takes the poison instead of his protégé; the protection is used up.
	if guard := a.activeBodyguard(p.ID); guard != nil {
		_, _ = a.db.Exec("DELETE FROM protections WHERE bodyguard_id = ?", guard.ID)
		_, _ = a.paralyze(guard)
		a.logUse(p.EventID, s.AssassinID, RoleAssassin, p.ID, "guarded")
		a.hub.publishTo(p.EventID, "ability", s.AssassinID, guard.ID)
		a.push.notify([]int64{guard.ID}, "notify.guarded")
		writeJSON(w, http.StatusOK, map[string]any{"state": "guarded"})
		return
	}

	paralyzed, err := a.paralyze(p)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	result := "paralyzed"
	if !paralyzed {
		result = "immune"
	}
	a.logUse(p.EventID, s.AssassinID, RoleAssassin, p.ID, result)
	a.hub.publishTo(p.EventID, "ability", s.AssassinID)
	writeJSON(w, http.StatusOK, map[string]any{"state": result})
}

// ---- Catching an assassin --------------------------------------------------------------------

func (a *App) handleAccuse(w http.ResponseWriter, r *http.Request, p *Player) {
	var body struct {
		PlayerID int64 `json:"playerId"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	if a.isTraitors(p.EventID) { // nobody gets "convicted" in the traitors mode
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	if !a.gameActionAllowed(w, p) {
		return
	}
	target, err := loadPlayer(a.db, "id = ? AND event_id = ?", body.PlayerID, p.EventID)
	if err != nil || target.ID == p.ID {
		writeErr(w, http.StatusBadRequest, "unknown_player")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	if !hasRole(a.playerRoles(target), RoleAssassin) {
		taken := a.takeUpTo(p, accusePenalty, "křivé obvinění")
		a.logUse(p.EventID, p.ID, "accuse", target.ID, "wrong")
		a.hub.publishTo(p.EventID, "money", p.ID)
		writeJSON(w, http.StatusOK, map[string]any{"correct": false, "penalty": taken})
		return
	}

	// Correct: his current stickers stop working and he is publicly a convicted assassin.
	// He keeps the ability and may buy new stickers.
	res, _ := a.db.Exec("UPDATE stickers SET status = 'void' WHERE assassin_id = ? AND status IN ('armed', 'reported')", target.ID)
	voided, _ := res.RowsAffected()
	var wasConvicted bool
	_ = a.db.QueryRow("SELECT convicted_assassin FROM players WHERE id = ?", target.ID).Scan(&wasConvicted)
	_, _ = a.db.Exec("UPDATE players SET convicted_assassin = 1 WHERE id = ?", target.ID)

	// No reward for re-reporting an already convicted assassin who has nothing armed.
	var bonus int64
	if voided > 0 || !wasConvicted {
		bonus = accuseBonus
		_ = a.moveMoney(p.EventID, "bank", 0, "wallet", p.ID, bonus, "dopadení vraha")
	}
	a.logUse(p.EventID, p.ID, "accuse", target.ID, "correct")
	a.hub.publishTo(p.EventID, "money", p.ID)
	a.hub.publish(p.EventID, "ability", nil) // the conviction is public
	a.push.notify([]int64{target.ID}, "notify.caught")
	writeJSON(w, http.StatusOK, map[string]any{"correct": true, "bonus": bonus, "voided": voided})
}

// ---- Seduction -------------------------------------------------------------------------------

func (a *App) handleSeduce(w http.ResponseWriter, r *http.Request, p *Player) {
	var body struct {
		PlayerID int64 `json:"playerId"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	if !a.gameActionAllowed(w, p) {
		return
	}
	if !hasRole(a.playerRoles(p), RoleSeducer) {
		writeErr(w, http.StatusForbidden, "no_ability")
		return
	}
	a.recordSeduction(w, p, p.ID, body.PlayerID, true)
}

func (a *App) handleSeduced(w http.ResponseWriter, r *http.Request, p *Player) {
	var body struct {
		PlayerID int64 `json:"playerId"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	if !a.gameActionAllowed(w, p) {
		return
	}
	a.recordSeduction(w, p, body.PlayerID, p.ID, false)
}

// recordSeduction stores one side of a seduction and completes it when the other side matches.
func (a *App) recordSeduction(w http.ResponseWriter, p *Player, seducerID, victimID int64, bySeducer bool) {
	other := victimID
	if !bySeducer {
		other = seducerID
	}
	if other == p.ID {
		writeErr(w, http.StatusBadRequest, "unknown_player")
		return
	}
	if _, err := loadPlayer(a.db, "id = ? AND event_id = ?", other, p.EventID); err != nil {
		writeErr(w, http.StatusBadRequest, "unknown_player")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	t := now()

	mySide, otherSide := "by_seducer", "by_victim"
	if !bySeducer {
		mySide, otherSide = otherSide, mySide
	}
	var matchID int64
	err := a.db.QueryRow(`SELECT id FROM seductions WHERE seducer_id = ? AND victim_id = ? AND matched_at IS NULL
		AND `+otherSide+` = 1 AND created_at >= ? ORDER BY id DESC LIMIT 1`, seducerID, victimID, t-seduceWindow).Scan(&matchID)
	if err == nil {
		_, _ = a.db.Exec("UPDATE seductions SET by_seducer = 1, by_victim = 1, matched_at = ? WHERE id = ?", t, matchID)
		a.logUse(p.EventID, seducerID, RoleSeducer, victimID, "ok")
		a.hub.publishTo(p.EventID, "ability", seducerID, victimID)
		a.push.notify([]int64{seducerID}, "notify.seduced")
		writeJSON(w, http.StatusOK, map[string]any{"matched": true})
		return
	}

	// One open record per side at a time: a new one replaces the previous one.
	if bySeducer {
		_, _ = a.db.Exec("DELETE FROM seductions WHERE seducer_id = ? AND matched_at IS NULL AND by_seducer = 1", seducerID)
	} else {
		_, _ = a.db.Exec("DELETE FROM seductions WHERE victim_id = ? AND matched_at IS NULL AND by_victim = 1", victimID)
	}
	_, err = a.db.Exec("INSERT INTO seductions(event_id, seducer_id, victim_id, "+mySide+", created_at) VALUES(?, ?, ?, 1, ?)",
		p.EventID, seducerID, victimID, t)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"matched": false, "expiresAt": t + seduceWindow})
}

// ---- Overview for the abilities page -----------------------------------------------------------

func (a *App) handleAbilities(w http.ResponseWriter, r *http.Request, p *Player) {
	roles := a.playerRoles(p)
	t := now()
	resp := map[string]any{"roles": roles, "now": t}

	resp["accuse"] = map[string]int{"bonus": accuseBonus, "penalty": accusePenalty}

	if hasRole(roles, RoleAssassin) {
		rows, err := a.db.Query("SELECT code, status, COALESCE(used_at, 0) FROM stickers WHERE assassin_id = ? ORDER BY claimed_at", p.ID)
		stickers := []map[string]any{}
		if err == nil {
			for rows.Next() {
				var code, status string
				var used int64
				if rows.Scan(&code, &status, &used) == nil {
					stickers = append(stickers, map[string]any{"code": code, "status": status, "usedAt": used})
				}
			}
			rows.Close()
		}
		limit := freeStickers
		if a.isTraitors(p.EventID) {
			limit = trStickers
		}
		free := limit - len(stickers)
		if free < 0 {
			free = 0
		}
		resp["assassin"] = map[string]any{"stickers": stickers, "freeLeft": free, "price": stickerPrice}
	}

	if hasRole(roles, RoleSeducer) {
		sd := map[string]any{}
		var pendingName string
		var created int64
		if a.db.QueryRow(`SELECT pl.real_name, s.created_at FROM seductions s JOIN players pl ON pl.id = s.victim_id
			WHERE s.seducer_id = ? AND s.matched_at IS NULL AND s.by_seducer = 1 AND s.created_at >= ?`, p.ID, t-seduceWindow).
			Scan(&pendingName, &created) == nil {
			sd["pending"] = map[string]any{"realName": pendingName, "expiresAt": created + seduceWindow}
		}
		results := []map[string]any{}
		rows, err := a.db.Query(`SELECT pl.real_name, pl.agent_name, COALESCE(pl.shown_faction_id, pl.faction_id, 0), s.matched_at
			FROM seductions s JOIN players pl ON pl.id = s.victim_id
			WHERE s.seducer_id = ? AND s.matched_at IS NOT NULL ORDER BY s.matched_at DESC`, p.ID)
		if err == nil {
			for rows.Next() {
				var real, agent string
				var fid, at int64
				if rows.Scan(&real, &agent, &fid, &at) == nil {
					results = append(results, map[string]any{"realName": real, "agentName": agent, "factionId": fid, "at": at})
				}
			}
			rows.Close()
		}
		sd["results"] = results
		resp["seducer"] = sd
	}

	// Everyone: who seduced me (I learn that this person is a seducer, not the code name).
	seducedBy := []map[string]any{}
	rows, err := a.db.Query(`SELECT pl.real_name, s.matched_at FROM seductions s JOIN players pl ON pl.id = s.seducer_id
		WHERE s.victim_id = ? AND s.matched_at IS NOT NULL ORDER BY s.matched_at DESC`, p.ID)
	if err == nil {
		for rows.Next() {
			var real string
			var at int64
			if rows.Scan(&real, &at) == nil {
				seducedBy = append(seducedBy, map[string]any{"realName": real, "at": at})
			}
		}
		rows.Close()
	}
	resp["seducedBy"] = seducedBy
	var claimName string
	var claimAt int64
	if a.db.QueryRow(`SELECT pl.real_name, s.created_at FROM seductions s JOIN players pl ON pl.id = s.seducer_id
		WHERE s.victim_id = ? AND s.matched_at IS NULL AND s.by_victim = 1 AND s.created_at >= ?`, p.ID, t-seduceWindow).
		Scan(&claimName, &claimAt) == nil {
		resp["seducedPending"] = map[string]any{"realName": claimName, "expiresAt": claimAt + seduceWindow}
	}
	a.extendAbilities(p, roles, resp)
	writeJSON(w, http.StatusOK, resp)
}

// ---- Admin: sticker sheets ---------------------------------------------------------------------

func (a *App) handleAdminCreateStickers(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	if !okID {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	var body struct {
		Count int `json:"count"`
	}
	if err := readJSON(r, &body); err != nil || body.Count < 1 || body.Count > 200 {
		writeErr(w, http.StatusBadRequest, "bad_count")
		return
	}
	if _, err := loadEvent(a.db, id); err != nil {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	for i := 0; i < body.Count; i++ {
		for {
			// "J" for jed (poison); unique across the whole server.
			if _, err := a.db.Exec("INSERT INTO stickers(event_id, code) VALUES(?, ?)", id, "J"+randCode(6)); err == nil {
				break
			}
		}
	}
	ok(w)
}

func (a *App) handleAdminStickers(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	if !okID {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	rows, err := a.db.Query(`SELECT s.code, s.status, COALESCE(pa.agent_name, ''), COALESCE(pv.agent_name, ''), COALESCE(pr.agent_name, '')
		FROM stickers s
		LEFT JOIN players pa ON pa.id = s.assassin_id
		LEFT JOIN players pv ON pv.id = s.victim_id
		LEFT JOIN players pr ON pr.id = s.reporter_id
		WHERE s.event_id = ? ORDER BY s.id`, id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	defer rows.Close()
	out := []map[string]string{}
	for rows.Next() {
		var code, status, assassin, victim, reporter string
		if rows.Scan(&code, &status, &assassin, &victim, &reporter) == nil {
			out = append(out, map[string]string{"code": code, "status": status, "assassin": assassin, "victim": victim, "reporter": reporter})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"stickers": out})
}
