package main

import (
	"database/sql"
	"errors"
	"math/rand/v2"
	"net/http"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

// ---- Session -------------------------------------------------------------------------------

func (a *App) handleLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token string `json:"token"`
	}
	if err := readJSON(r, &body); err != nil || body.Token == "" {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	p, err := loadPlayer(a.db, "token = ?", body.Token)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "unknown_token")
		return
	}
	// The organizer's check-in screen shows who has already opened his entry code.
	if res, err := a.db.Exec("UPDATE players SET joined_at = ? WHERE id = ? AND joined_at IS NULL", now(), p.ID); err == nil {
		if n, _ := res.RowsAffected(); n > 0 {
			a.hub.publish(p.EventID, "admin", map[int64]bool{0: true}) // only the organizer and the screens
		}
	}
	setCookie(w, r, playerCookie, p.Token, 60*24*3600)
	ok(w)
}

func (a *App) handleLogout(w http.ResponseWriter, r *http.Request) {
	setCookie(w, r, playerCookie, "", -1)
	ok(w)
}

func (a *App) handleMe(w http.ResponseWriter, r *http.Request, p *Player) {
	ev, err := loadEvent(a.db, p.EventID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	factions, _ := loadFactions(a.db, p.EventID)
	roles, _ := loadRoles(a.db, p.ID)
	isDouble := hasRole(roles, RoleDouble)
	me := map[string]any{
		"id":             p.ID,
		"realName":       p.RealName,
		"agentName":      p.AgentName,
		"agentCode":      p.AgentCode,
		"lang":           p.Lang,
		"factionId":      p.DisplayFactionID(),
		"isChief":        p.Chief,
		"isDouble":       isDouble,
		"roles":          roles,
		"wallet":         p.Wallet,
		"paralyzedUntil": p.ParalyzedUntil,
	}
	if isDouble {
		// Only the double agent himself learns which faction he really serves.
		me["realFactionId"] = p.FactionID
	}
	if ev.Mode == ModeTraitors {
		me["side"], me["alive"], me["deathKind"] = p.Side, p.Alive(), p.DeathKind
		if p.Side == SideTraitor {
			fellows := []map[string]any{}
			for _, t := range a.allTraitors(p.EventID) {
				if t.ID != p.ID {
					fellows = append(fellows, map[string]any{"id": t.ID, "realName": t.RealName, "agentName": t.AgentName, "alive": t.Alive()})
				}
			}
			me["fellows"] = fellows
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"me": me, "event": ev, "factions": factions, "now": now()})
}

func (a *App) handleSetLang(w http.ResponseWriter, r *http.Request, p *Player) {
	var body struct {
		Lang string `json:"lang"`
	}
	if err := readJSON(r, &body); err != nil || (body.Lang != "cs" && body.Lang != "en") {
		writeErr(w, http.StatusBadRequest, "bad_lang")
		return
	}
	_, _ = a.db.Exec("UPDATE players SET lang = ? WHERE id = ?", body.Lang, p.ID)
	ok(w)
}

// ---- Selection -----------------------------------------------------------------------------

func (a *App) handleSelection(w http.ResponseWriter, r *http.Request, p *Player) {
	ev, err := loadEvent(a.db, p.EventID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	st, err := loadSelectionStatus(a.db, ev)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	var mine *application
	var ap application
	if err := a.db.QueryRow("SELECT faction_id, role1, role2 FROM applications WHERE player_id = ?", p.ID).
		Scan(&ap.FactionID, &ap.Role1, &ap.Role2); err == nil {
		mine = &ap
	}
	var voted int
	_ = a.db.QueryRow("SELECT COUNT(*) FROM votes WHERE player_id = ?", p.ID).Scan(&voted)
	writeJSON(w, http.StatusOK, map[string]any{
		"phase": ev.Phase, "status": st, "mine": mine, "voted": voted > 0, "roles": allRoles, "now": now(),
	})
}

func (a *App) handleApply(w http.ResponseWriter, r *http.Request, p *Player) {
	var body application
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	ev, err := loadEvent(a.db, p.EventID)
	if err != nil || ev.Phase != "selection" {
		writeErr(w, http.StatusConflict, "wrong_phase")
		return
	}
	factions, _ := loadFactions(a.db, p.EventID)
	f := findFaction(factions, body.FactionID)
	switch {
	case f == nil:
		writeErr(w, http.StatusBadRequest, "bad_faction")
		return
	case !validRole(body.Role1) || !validRole(body.Role2) || body.Role1 == body.Role2:
		writeErr(w, http.StatusBadRequest, "bad_roles")
		return
	case f.Independent && (slices.Contains([]string{body.Role1, body.Role2}, RoleChief) || slices.Contains([]string{body.Role1, body.Role2}, RoleDouble)):
		writeErr(w, http.StatusBadRequest, "independent_roles")
		return
	case slices.Contains([]string{body.Role1, body.Role2}, RoleChief) && slices.Contains([]string{body.Role1, body.Role2}, RoleDouble):
		writeErr(w, http.StatusBadRequest, "chief_not_double")
		return
	}
	_, err = a.db.Exec(`INSERT INTO applications(player_id, faction_id, role1, role2, updated_at) VALUES(?, ?, ?, ?, ?)
		ON CONFLICT(player_id) DO UPDATE SET faction_id = excluded.faction_id, role1 = excluded.role1, role2 = excluded.role2, updated_at = excluded.updated_at`,
		p.ID, f.ID, body.Role1, body.Role2, now())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	a.hub.publish(p.EventID, "selection", nil)
	a.maybeLock(p.EventID)
	ok(w)
}

func (a *App) handleVote(w http.ResponseWriter, r *http.Request, p *Player) {
	var body struct {
		Vote bool `json:"vote"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	ev, err := loadEvent(a.db, p.EventID)
	if err != nil || ev.Phase != "selection" {
		writeErr(w, http.StatusConflict, "wrong_phase")
		return
	}
	if body.Vote {
		_, err = a.db.Exec("INSERT OR IGNORE INTO votes(player_id, created_at) VALUES(?, ?)", p.ID, now())
	} else {
		_, err = a.db.Exec("DELETE FROM votes WHERE player_id = ?", p.ID)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	a.hub.publish(p.EventID, "selection", nil)
	a.maybeLock(p.EventID)
	ok(w)
}

// ---- Agents and factions -------------------------------------------------------------------

func (a *App) handleAgents(w http.ResponseWriter, r *http.Request, p *Player) {
	ev, err := loadEvent(a.db, p.EventID)
	if err != nil || (ev.Phase != "game" && ev.Phase != "ended") {
		writeJSON(w, http.StatusOK, map[string]any{"agents": []string{}})
		return
	}
	rows, err := a.db.Query("SELECT agent_name FROM players WHERE event_id = ? AND id <> ?", p.EventID, p.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	defer rows.Close()
	names := []string{}
	for rows.Next() {
		var n string
		if rows.Scan(&n) == nil {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	writeJSON(w, http.StatusOK, map[string]any{"agents": names})
}

type memberView struct {
	ID        int64     `json:"id"`
	AgentName string    `json:"agentName"`
	Chief     bool      `json:"chief"`
	Roles     []RoleRow `json:"roles,omitempty"`
	Planted   int64     `json:"plantedFactionId,omitempty"`
	Paralyzed bool      `json:"paralyzed,omitempty"`
}

type factionView struct {
	*Faction
	Treasury  int64        `json:"treasury"`
	Displayed bool         `json:"displayed"` // the faction everyone sees me in
	Real      bool         `json:"real"`      // the faction I really serve
	ChiefView bool         `json:"chiefView"`
	Members   []memberView `json:"members"`
	Planted   []memberView `json:"planted,omitempty"` // our double agents planted elsewhere (chief only)
}

func (a *App) handleFaction(w http.ResponseWriter, r *http.Request, p *Player) {
	ev, err := loadEvent(a.db, p.EventID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	factions, _ := loadFactions(a.db, p.EventID)
	resp := map[string]any{"factions": []factionView{}, "allFactions": factions}
	if ev.Phase != "game" && ev.Phase != "ended" {
		writeJSON(w, http.StatusOK, resp)
		return
	}
	players, err := loadPlayers(a.db, p.EventID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	var views []factionView
	for _, f := range viewableFactions(a.db, p, factions) {
		v := factionView{Faction: f, Treasury: f.Treasury, Displayed: f.ID == p.DisplayFactionID(), Real: f.ID == p.FactionID}
		v.ChiefView = p.Chief && p.FactionID == f.ID
		for _, m := range players {
			if m.DisplayFactionID() != f.ID {
				continue
			}
			mv := memberView{ID: m.ID, AgentName: m.AgentName, Chief: m.Chief}
			if v.ChiefView {
				roles, _ := loadRoles(a.db, m.ID)
				for i, rr := range roles {
					// A double agent planted into this faction shows only his cover role.
					if rr.Role == RoleDouble && m.FactionID != f.ID {
						cover := rr.Cover
						if cover == "" {
							cover = "unknown"
						}
						roles[i] = RoleRow{Role: cover}
					}
					roles[i].Cover = ""
				}
				mv.Roles = roles
				mv.Paralyzed = m.Paralyzed()
			}
			v.Members = append(v.Members, mv)
		}
		if v.ChiefView {
			for _, m := range players {
				if m.FactionID == f.ID && m.ShownFactionID != 0 {
					roles, _ := loadRoles(a.db, m.ID)
					v.Planted = append(v.Planted, memberView{ID: m.ID, AgentName: m.AgentName, Roles: roles, Planted: m.ShownFactionID})
				}
			}
		}
		views = append(views, v)
	}
	if views != nil {
		resp["factions"] = views
	}
	writeJSON(w, http.StatusOK, resp)
}

func (a *App) canViewFaction(p *Player, factionID int64) bool {
	factions, _ := loadFactions(a.db, p.EventID)
	for _, f := range viewableFactions(a.db, p, factions) {
		if f.ID == factionID {
			return true
		}
	}
	return false
}

type channelMessage struct {
	ID        int64  `json:"id"`
	AgentName string `json:"agentName"`
	Body      string `json:"body"`
	At        int64  `json:"at"`
	Mine      bool   `json:"mine"`
}

func (a *App) handleFactionMessages(w http.ResponseWriter, r *http.Request, p *Player) {
	fid, okID := pathID(r, "id")
	// A hacker with an active hack may read (not write) another faction's channel.
	if !okID || (!a.canViewFaction(p, fid) && a.hackUntil(p.ID, fid) <= now()) {
		writeErr(w, http.StatusForbidden, "forbidden")
		return
	}
	rows, err := a.db.Query(`SELECT m.id, COALESCE(pl.agent_name, ''), m.body, m.deliver_at, COALESCE(m.author_player_id, 0)
		FROM messages m LEFT JOIN players pl ON pl.id = m.author_player_id
		WHERE m.channel = 'faction' AND m.faction_id = ? AND m.hidden = 0 ORDER BY m.id DESC LIMIT 200`, fid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	defer rows.Close()
	out := []channelMessage{}
	for rows.Next() {
		var m channelMessage
		var author int64
		if rows.Scan(&m.ID, &m.AgentName, &m.Body, &m.At, &author) == nil {
			m.Mine = author == p.ID
			out = append(out, m)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": out})
}

func cleanBody(s string, max int) (string, bool) {
	s = strings.TrimSpace(s)
	return s, s != "" && utf8.RuneCountInString(s) <= max
}

func (a *App) handlePostFactionMessage(w http.ResponseWriter, r *http.Request, p *Player) {
	fid, okID := pathID(r, "id")
	if !okID || !a.canViewFaction(p, fid) {
		writeErr(w, http.StatusForbidden, "forbidden")
		return
	}
	if p.Paralyzed() {
		writeErr(w, http.StatusLocked, "paralyzed")
		return
	}
	var body struct {
		Body string `json:"body"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	text, valid := cleanBody(body.Body, 1000)
	if !valid {
		writeErr(w, http.StatusBadRequest, "bad_body")
		return
	}
	t := now()
	if _, err := a.db.Exec(`INSERT INTO messages(event_id, channel, faction_id, author_player_id, signature, body, created_at, deliver_at, delivered)
		VALUES(?, 'faction', ?, ?, 'agent', ?, ?, ?, 1)`, p.EventID, fid, p.ID, text, t, t); err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	viewers, _ := factionViewerIDs(a.db, fid)
	a.hub.publish(p.EventID, "faction", viewers)
	delete(viewers, p.ID)
	ids := make([]int64, 0, len(viewers))
	for id := range viewers {
		ids = append(ids, id)
	}
	a.push.notify(ids, "notify.faction")
	ok(w)
}

// ---- Veřejná (public channel) --------------------------------------------------------------

type publicMessage struct {
	ID        int64  `json:"id"`
	Signature string `json:"signature"`
	FactionID int64  `json:"factionId,omitempty"`
	AgentName string `json:"agentName,omitempty"`
	Body      string `json:"body"`
	At        int64  `json:"at"`
	Pending   bool   `json:"pending,omitempty"`
	Mine      bool   `json:"mine,omitempty"`
}

func loadPublicMessages(q queryer, eventID, viewerID int64, limit int) ([]publicMessage, error) {
	rows, err := q.Query(`SELECT m.id, m.signature, COALESCE(m.sig_faction_id, 0), COALESCE(pl.agent_name, ''), m.body, m.deliver_at, m.delivered, COALESCE(m.author_player_id, 0)
		FROM messages m LEFT JOIN players pl ON pl.id = COALESCE(m.as_player_id, m.author_player_id)
		WHERE m.event_id = ? AND m.channel = 'public' AND m.hidden = 0 AND m.needs_approval = 0
		  AND (m.delivered = 1 OR (? > 0 AND m.author_player_id = ?))
		ORDER BY m.delivered ASC, m.deliver_at DESC, m.id DESC LIMIT ?`, eventID, viewerID, viewerID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []publicMessage{}
	for rows.Next() {
		var m publicMessage
		var agent string
		var delivered bool
		var author int64
		if err := rows.Scan(&m.ID, &m.Signature, &m.FactionID, &agent, &m.Body, &m.At, &delivered, &author); err != nil {
			return nil, err
		}
		if m.Signature == "agent" {
			m.AgentName = agent
		}
		m.Pending = !delivered
		m.Mine = viewerID > 0 && author == viewerID
		out = append(out, m)
	}
	return out, rows.Err()
}

func (a *App) handlePlayerPublic(w http.ResponseWriter, r *http.Request, p *Player) {
	msgs, err := loadPublicMessages(a.db, p.EventID, p.ID, 200)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": msgs, "now": now()})
}

func (a *App) handlePostPublic(w http.ResponseWriter, r *http.Request, p *Player) {
	var body struct {
		Body      string `json:"body"`
		Signature string `json:"signature"`
		FactionID int64  `json:"factionId"`
		Delay     int    `json:"delay"` // seconds, -1 = random 1–5 min
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	ev, err := loadEvent(a.db, p.EventID)
	if err != nil || (ev.Phase != "selection" && ev.Phase != "game") {
		writeErr(w, http.StatusConflict, "wrong_phase")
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
	text, valid := cleanBody(body.Body, 500)
	if !valid {
		writeErr(w, http.StatusBadRequest, "bad_body")
		return
	}
	if ev.Mode == ModeTraitors && body.Signature != "anon" && body.Signature != "agent" {
		writeErr(w, http.StatusBadRequest, "bad_signature")
		return
	}
	var sigFaction any
	gossip := false
	switch body.Signature {
	case "anon", "agent":
	case "faction":
		if !a.canViewFaction(p, body.FactionID) {
			// The gossip may sign on behalf of any regular faction (only during the game).
			factions, _ := loadFactions(a.db, p.EventID)
			f := findFaction(factions, body.FactionID)
			if f == nil || f.Independent || ev.Phase != "game" || !hasRole(a.playerRoles(p), RoleGossip) {
				writeErr(w, http.StatusForbidden, "bad_signature")
				return
			}
			gossip = true
		}
		sigFaction = body.FactionID
	case "chief":
		if !p.Chief {
			writeErr(w, http.StatusForbidden, "bad_signature")
			return
		}
		sigFaction = p.FactionID
	default:
		writeErr(w, http.StatusBadRequest, "bad_signature")
		return
	}
	delay := body.Delay
	if delay < 0 {
		delay = 60 + rand.IntN(241)
	}
	if delay > 900 {
		delay = 900
	}
	t := now()
	delivered := delay == 0
	// A traitor who poses as another agent signs the wall with that agent's name.
	var as any
	if ev.Mode == ModeTraitors && body.Signature == "agent" {
		pose, valid := a.poseOf(p)
		if !valid {
			writeErr(w, http.StatusConflict, "pose_invalid")
			return
		}
		if pose != nil {
			as = pose.ID
		}
	}
	if _, err := a.db.Exec(`INSERT INTO messages(event_id, channel, author_player_id, signature, sig_faction_id, body, created_at, deliver_at, delivered, as_player_id)
		VALUES(?, 'public', ?, ?, ?, ?, ?, ?, ?, ?)`, p.EventID, p.ID, body.Signature, sigFaction, text, t, t+int64(delay), delivered, as); err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	if gossip {
		a.logUseFaction(p.EventID, p.ID, RoleGossip, 0, body.FactionID, "ok")
	}
	if delivered {
		a.hub.publish(p.EventID, "public", nil)
	} else {
		a.hub.publishTo(p.EventID, "public", p.ID)
	}
	ok(w)
}

// ---- Money ---------------------------------------------------------------------------------

type ledgerLine struct {
	ID          int64  `json:"id"`
	Kind        string `json:"kind"` // start | admin | payout_in | transfer_in | transfer_out | payout_out | treasury_in
	Amount      int64  `json:"amount"`
	Counterpart string `json:"counterpart,omitempty"`
	Note        string `json:"note,omitempty"`
	At          int64  `json:"at"`
}

func (a *App) handleMoney(w http.ResponseWriter, r *http.Request, p *Player) {
	rows, err := a.db.Query(`SELECT l.id, l.from_kind, COALESCE(l.from_id, 0), l.to_kind, COALESCE(l.to_id, 0), l.amount, l.note, l.created_at,
			COALESCE(tp.agent_name, '')
		FROM ledger l LEFT JOIN players tp ON l.to_kind = 'wallet' AND tp.id = l.to_id
		WHERE l.event_id = ? AND ((l.to_kind = 'wallet' AND l.to_id = ?) OR (l.from_kind = 'wallet' AND l.from_id = ?)
		   OR (? AND ((l.to_kind = 'treasury' AND l.to_id = ?) OR (l.from_kind = 'treasury' AND l.from_id = ?))))
		ORDER BY l.id DESC LIMIT 300`, p.EventID, p.ID, p.ID, p.Chief, p.FactionID, p.FactionID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	defer rows.Close()
	wallet, treasury := []ledgerLine{}, []ledgerLine{}
	for rows.Next() {
		var l ledgerLine
		var fromKind, toKind, toName string
		var fromID, toID int64
		if rows.Scan(&l.ID, &fromKind, &fromID, &toKind, &toID, &l.Amount, &l.Note, &l.At, &toName) != nil {
			continue
		}
		switch {
		case toKind == "wallet" && toID == p.ID:
			switch fromKind {
			case "bank":
				l.Kind = "admin"
				if l.Note == "start" {
					l.Kind, l.Note = "start", ""
				}
			case "treasury":
				l.Kind = "payout_in"
			default:
				l.Kind = "transfer_in" // anonymous
			}
			wallet = append(wallet, l)
		case fromKind == "wallet" && fromID == p.ID:
			l.Amount = -l.Amount
			l.Kind = "transfer_out"
			if toKind == "bank" {
				l.Kind = "admin"
			}
			l.Counterpart = toName
			wallet = append(wallet, l)
		case fromKind == "treasury":
			l.Amount = -l.Amount
			l.Kind, l.Counterpart = "payout_out", toName
			treasury = append(treasury, l)
		case toKind == "treasury":
			l.Kind = "treasury_in"
			if l.Note == "start" {
				l.Kind, l.Note = "start", ""
			}
			treasury = append(treasury, l)
		}
	}
	resp := map[string]any{"wallet": p.Wallet, "lines": wallet}
	if p.Chief {
		var t int64
		_ = a.db.QueryRow("SELECT treasury FROM factions WHERE id = ?", p.FactionID).Scan(&t)
		resp["treasury"] = t
		resp["treasuryLines"] = treasury
	}
	writeJSON(w, http.StatusOK, resp)
}

var errInsufficient = errors.New("insufficient_funds")

func (a *App) gameActionAllowed(w http.ResponseWriter, p *Player) bool {
	ev, err := loadEvent(a.db, p.EventID)
	if err != nil || ev.Phase != "game" {
		writeErr(w, http.StatusConflict, "wrong_phase")
		return false
	}
	if !p.Alive() {
		writeErr(w, http.StatusLocked, "dead")
		return false
	}
	if p.Paralyzed() {
		writeErr(w, http.StatusLocked, "paralyzed")
		return false
	}
	return true
}

func (a *App) handleTransfer(w http.ResponseWriter, r *http.Request, p *Player) {
	var body struct {
		To     string `json:"to"`
		Amount int64  `json:"amount"`
	}
	if err := readJSON(r, &body); err != nil || body.Amount <= 0 {
		writeErr(w, http.StatusBadRequest, "bad_amount")
		return
	}
	if !a.gameActionAllowed(w, p) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	target, err := loadPlayer(a.db, "event_id = ? AND agent_name = ?", p.EventID, body.To)
	if err != nil || target.ID == p.ID {
		writeErr(w, http.StatusBadRequest, "unknown_agent")
		return
	}
	err = a.moveMoney(p.EventID, "wallet", p.ID, "wallet", target.ID, body.Amount, "")
	if errors.Is(err, errInsufficient) {
		writeErr(w, http.StatusConflict, "insufficient_funds")
		return
	} else if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	a.hub.publishTo(p.EventID, "money", p.ID, target.ID)
	a.push.notify([]int64{target.ID}, "notify.money")
	ok(w)
}

func (a *App) handlePayout(w http.ResponseWriter, r *http.Request, p *Player) {
	var body struct {
		To     string `json:"to"`
		Amount int64  `json:"amount"`
		Note   string `json:"note"`
	}
	if err := readJSON(r, &body); err != nil || body.Amount <= 0 {
		writeErr(w, http.StatusBadRequest, "bad_amount")
		return
	}
	if !p.Chief {
		writeErr(w, http.StatusForbidden, "chief_only")
		return
	}
	if !a.gameActionAllowed(w, p) {
		return
	}
	note, _ := cleanBody(body.Note, 120)
	a.mu.Lock()
	defer a.mu.Unlock()
	target, err := loadPlayer(a.db, "event_id = ? AND agent_name = ?", p.EventID, body.To)
	if err != nil || target.ID == p.ID {
		writeErr(w, http.StatusBadRequest, "unknown_agent")
		return
	}
	err = a.moveMoney(p.EventID, "treasury", p.FactionID, "wallet", target.ID, body.Amount, note)
	if errors.Is(err, errInsufficient) {
		writeErr(w, http.StatusConflict, "insufficient_funds")
		return
	} else if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	viewers, _ := factionViewerIDs(a.db, p.FactionID)
	a.hub.publish(p.EventID, "faction", viewers)
	a.hub.publishTo(p.EventID, "money", p.ID, target.ID)
	a.push.notify([]int64{target.ID}, "notify.money")
	ok(w)
}

// moveMoney moves an amount between wallets, treasuries and the bank in one transaction.
// Callers hold a.mu.
func (a *App) moveMoney(eventID int64, fromKind string, fromID int64, toKind string, toID int64, amount int64, note string) error {
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	debit := func(kind string, id int64) error {
		var res sql.Result
		switch kind {
		case "wallet":
			res, err = tx.Exec("UPDATE players SET wallet = wallet - ? WHERE id = ? AND wallet >= ?", amount, id, amount)
		case "treasury":
			res, err = tx.Exec("UPDATE factions SET treasury = treasury - ? WHERE id = ? AND treasury >= ?", amount, id, amount)
		default:
			return nil
		}
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return errInsufficient
		}
		return nil
	}
	credit := func(kind string, id int64) error {
		switch kind {
		case "wallet":
			_, err = tx.Exec("UPDATE players SET wallet = wallet + ? WHERE id = ?", amount, id)
		case "treasury":
			_, err = tx.Exec("UPDATE factions SET treasury = treasury + ? WHERE id = ?", amount, id)
		}
		return err
	}
	if err := debit(fromKind, fromID); err != nil {
		return err
	}
	if err := credit(toKind, toID); err != nil {
		return err
	}
	var fromAny, toAny any
	if fromKind != "bank" {
		fromAny = fromID
	}
	if toKind != "bank" {
		toAny = toID
	}
	if _, err := tx.Exec("INSERT INTO ledger(event_id, from_kind, from_id, to_kind, to_id, amount, note, created_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?)",
		eventID, fromKind, fromAny, toKind, toAny, amount, note, now()); err != nil {
		return err
	}
	return tx.Commit()
}

// ---- Chief: planting a double agent --------------------------------------------------------

func (a *App) handlePlant(w http.ResponseWriter, r *http.Request, p *Player) {
	var body struct {
		PlayerID        int64  `json:"playerId"`
		TargetFactionID int64  `json:"targetFactionId"`
		CoverRole       string `json:"coverRole"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	if !p.Chief {
		writeErr(w, http.StatusForbidden, "chief_only")
		return
	}
	if !a.gameActionAllowed(w, p) {
		return
	}
	agent, err := loadPlayer(a.db, "id = ? AND event_id = ?", body.PlayerID, p.EventID)
	if err != nil || agent.FactionID != p.FactionID || agent.ShownFactionID != 0 {
		writeErr(w, http.StatusBadRequest, "bad_agent")
		return
	}
	roles, _ := loadRoles(a.db, agent.ID)
	if !hasRole(roles, RoleDouble) {
		writeErr(w, http.StatusBadRequest, "not_double")
		return
	}
	factions, _ := loadFactions(a.db, p.EventID)
	target := findFaction(factions, body.TargetFactionID)
	if target == nil || target.Independent || target.ID == p.FactionID {
		writeErr(w, http.StatusBadRequest, "bad_faction")
		return
	}
	if !slices.Contains(regularRoles, body.CoverRole) || hasRole(roles, body.CoverRole) {
		writeErr(w, http.StatusBadRequest, "bad_cover")
		return
	}
	if _, err := a.db.Exec("UPDATE players SET shown_faction_id = ? WHERE id = ?", target.ID, agent.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	_, _ = a.db.Exec("UPDATE player_roles SET cover_role = ? WHERE player_id = ? AND role = ?", body.CoverRole, agent.ID, RoleDouble)
	for _, fid := range []int64{p.FactionID, target.ID} {
		viewers, _ := factionViewerIDs(a.db, fid)
		a.hub.publish(p.EventID, "faction", viewers)
	}
	a.hub.publishTo(p.EventID, "me", agent.ID)
	ok(w)
}

// ---- Push ----------------------------------------------------------------------------------

func (a *App) handlePushKey(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"key": a.push.public})
}

func (a *App) handlePushSubscribe(w http.ResponseWriter, r *http.Request, p *Player) {
	var body struct {
		Endpoint string `json:"endpoint"`
		Keys     struct {
			P256dh string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
	}
	if err := readJSON(r, &body); err != nil || !strings.HasPrefix(body.Endpoint, "https://") || body.Keys.P256dh == "" || body.Keys.Auth == "" {
		writeErr(w, http.StatusBadRequest, "bad_subscription")
		return
	}
	_, err := a.db.Exec(`INSERT INTO push_subs(player_id, endpoint, p256dh, auth) VALUES(?, ?, ?, ?)
		ON CONFLICT(endpoint) DO UPDATE SET player_id = excluded.player_id, p256dh = excluded.p256dh, auth = excluded.auth`,
		p.ID, body.Endpoint, body.Keys.P256dh, body.Keys.Auth)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	ok(w)
}
