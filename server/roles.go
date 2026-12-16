package main

import (
	"database/sql"
	"errors"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
)

// ---- Rules of the remaining roles (tunable after a test game) ---------------------------------

const (
	hackPrice   = 4       // hacker: read another faction's channel …
	hackSeconds = 10 * 60 // … for this long

	analyzePrice = 3 // analyst: real name behind a code name

	healCooldown = 10 * 60 // medic: one cure per 10 minutes
	healReward   = 1       // HQ pays the medic per cure …
	epidemicSize = 3       // … double while at least this many players are paralyzed

	protectCooldown = 15 * 60 // bodyguard: how often he may switch his protégé

	revealPrice = 3 // counterintelligence: who was behind an alert

	forgePrice   = 2       // forger: one fake identity …
	forgeSeconds = 20 * 60 // … valid for this long
)

const (
	RoleHacker       = "hacker"
	RoleAnalyst      = "analyst"
	RoleMedic        = "medic"
	RoleBodyguard    = "bodyguard"
	RoleCounterintel = "counterintel"
	RoleForger       = "forger"
	RoleGossip       = "gossip"
	RoleSleeper      = "sleeper"
)

// Abilities a sleeper can wake up with in act 3.
var sleeperPool = []string{RoleSeducer, RoleHacker, RoleAssassin, RoleAnalyst, RoleMedic, RoleBodyguard, RoleCounterintel, RoleForger, RoleGossip}

// Abilities that counterintelligence notices when they hit its faction.
var hostileAbilities = []string{RoleHacker, RoleAnalyst, RoleAssassin, RoleSeducer, RoleGossip, RoleForger}

// ---- Helpers -----------------------------------------------------------------------------------

func (a *App) abilityAllowed(w http.ResponseWriter, p *Player, role string) bool {
	if !a.gameActionAllowed(w, p) {
		return false
	}
	if !hasRole(a.playerRoles(p), role) {
		writeErr(w, http.StatusForbidden, "no_ability")
		return false
	}
	return true
}

// charge takes a price from the wallet to the bank and writes the error response itself. Callers hold a.mu.
func (a *App) charge(w http.ResponseWriter, p *Player, amount int64, note string) bool {
	err := a.moveMoney(p.EventID, "wallet", p.ID, "bank", 0, amount, note)
	if errors.Is(err, errInsufficient) {
		writeErr(w, http.StatusConflict, "insufficient_funds")
		return false
	} else if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return false
	}
	a.hub.publishTo(p.EventID, "money", p.ID)
	return true
}

func (a *App) paralyzedCount(eventID int64) int {
	var n int
	_ = a.db.QueryRow("SELECT COUNT(*) FROM players WHERE event_id = ? AND paralyzed_until > ?", eventID, now()).Scan(&n)
	return n
}

// activeBodyguard returns the bodyguard currently protecting a player (a paralyzed bodyguard protects nobody).
func (a *App) activeBodyguard(protegeID int64) *Player {
	var id int64
	err := a.db.QueryRow(`SELECT pr.bodyguard_id FROM protections pr JOIN players b ON b.id = pr.bodyguard_id
		WHERE pr.protege_id = ? AND COALESCE(b.paralyzed_until, 0) <= ? ORDER BY pr.since LIMIT 1`, protegeID, now()).Scan(&id)
	if err != nil {
		return nil
	}
	g, err := loadPlayer(a.db, "id = ?", id)
	if err != nil {
		return nil
	}
	return g
}

func (a *App) hackUntil(playerID, factionID int64) int64 {
	var until sql.NullInt64
	_ = a.db.QueryRow("SELECT MAX(until) FROM hacks WHERE hacker_id = ? AND faction_id = ?", playerID, factionID).Scan(&until)
	return until.Int64
}

func readTarget(w http.ResponseWriter, r *http.Request) (int64, bool) {
	var body struct {
		PlayerID int64 `json:"playerId"`
	}
	if err := readJSON(r, &body); err != nil || body.PlayerID == 0 {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return 0, false
	}
	return body.PlayerID, true
}

// ---- Hacker ------------------------------------------------------------------------------------

func (a *App) handleHack(w http.ResponseWriter, r *http.Request, p *Player) {
	var body struct {
		FactionID int64 `json:"factionId"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	if !a.abilityAllowed(w, p, RoleHacker) {
		return
	}
	factions, _ := loadFactions(a.db, p.EventID)
	f := findFaction(factions, body.FactionID)
	if f == nil || f.Independent || a.canViewFaction(p, f.ID) {
		writeErr(w, http.StatusBadRequest, "bad_faction")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.hackUntil(p.ID, f.ID) > now() {
		writeErr(w, http.StatusConflict, "already_active")
		return
	}
	if !a.charge(w, p, hackPrice, "hack") {
		return
	}
	until := now() + hackSeconds
	_, _ = a.db.Exec("INSERT INTO hacks(event_id, hacker_id, faction_id, until) VALUES(?, ?, ?, ?)", p.EventID, p.ID, f.ID, until)
	a.logUseFaction(p.EventID, p.ID, RoleHacker, 0, f.ID, "ok")
	writeJSON(w, http.StatusOK, map[string]any{"until": until})
}

// ---- Analyst -----------------------------------------------------------------------------------

func (a *App) handleAnalyze(w http.ResponseWriter, r *http.Request, p *Player) {
	var body struct {
		AgentName string `json:"agentName"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	if !a.abilityAllowed(w, p, RoleAnalyst) {
		return
	}
	target, err := loadPlayer(a.db, "event_id = ? AND agent_name = ?", p.EventID, strings.TrimSpace(body.AgentName))
	if err != nil || target.ID == p.ID {
		writeErr(w, http.StatusBadRequest, "unknown_agent")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.charge(w, p, analyzePrice, "analýza") {
		return
	}
	if guard := a.activeBodyguard(target.ID); guard != nil {
		a.logUse(p.EventID, p.ID, RoleAnalyst, target.ID, "blocked")
		a.push.notify([]int64{guard.ID}, "notify.blocked")
		writeJSON(w, http.StatusOK, map[string]any{"blocked": true})
		return
	}
	a.logUse(p.EventID, p.ID, RoleAnalyst, target.ID, "ok")
	writeJSON(w, http.StatusOK, map[string]any{"realName": target.RealName})
}

// ---- Medic -------------------------------------------------------------------------------------

func (a *App) handleHeal(w http.ResponseWriter, r *http.Request, p *Player) {
	targetID, okT := readTarget(w, r)
	if !okT || !a.abilityAllowed(w, p, RoleMedic) {
		return
	}
	if targetID == p.ID {
		writeErr(w, http.StatusBadRequest, "not_self")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	target, err := loadPlayer(a.db, "id = ? AND event_id = ?", targetID, p.EventID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "unknown_player")
		return
	}
	if now()-a.lastUse(p.ID, RoleMedic, "healed") < healCooldown {
		writeErr(w, http.StatusConflict, "cooldown")
		return
	}
	if !target.Paralyzed() {
		writeJSON(w, http.StatusOK, map[string]any{"healed": false})
		return
	}
	reward := int64(healReward)
	if a.paralyzedCount(p.EventID) >= epidemicSize {
		reward *= 2
	}
	_, _ = a.db.Exec("UPDATE players SET paralyzed_until = NULL WHERE id = ?", target.ID)
	if a.isTraitors(p.EventID) {
		reward = 0
	} else {
		_ = a.moveMoney(p.EventID, "bank", 0, "wallet", p.ID, reward, "léčba")
	}
	a.logUse(p.EventID, p.ID, RoleMedic, target.ID, "healed")
	a.hub.publishTo(p.EventID, "me", target.ID)
	a.hub.publishTo(p.EventID, "money", p.ID)
	a.push.notify([]int64{target.ID}, "notify.healed")
	writeJSON(w, http.StatusOK, map[string]any{"healed": true, "reward": reward})
}

// ---- Bodyguard ---------------------------------------------------------------------------------

func (a *App) handleProtect(w http.ResponseWriter, r *http.Request, p *Player) {
	targetID, okT := readTarget(w, r)
	if !okT || !a.abilityAllowed(w, p, RoleBodyguard) {
		return
	}
	if targetID == p.ID {
		writeErr(w, http.StatusBadRequest, "not_self")
		return
	}
	if _, err := loadPlayer(a.db, "id = ? AND event_id = ?", targetID, p.EventID); err != nil {
		writeErr(w, http.StatusBadRequest, "unknown_player")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	var current, since int64
	if a.db.QueryRow("SELECT protege_id, since FROM protections WHERE bodyguard_id = ?", p.ID).Scan(&current, &since) == nil {
		if current == targetID {
			ok(w)
			return
		}
		if now()-since < protectCooldown {
			writeErr(w, http.StatusConflict, "cooldown")
			return
		}
	}
	_, err := a.db.Exec(`INSERT INTO protections(bodyguard_id, event_id, protege_id, since) VALUES(?, ?, ?, ?)
		ON CONFLICT(bodyguard_id) DO UPDATE SET protege_id = excluded.protege_id, since = excluded.since`, p.ID, p.EventID, targetID, now())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	a.logUse(p.EventID, p.ID, RoleBodyguard, targetID, "protect")
	ok(w)
}

// ---- Counterintelligence -----------------------------------------------------------------------

type ciAlert struct {
	ID          int64  `json:"id"`
	Ability     string `json:"ability"`
	Result      string `json:"result"`
	TargetAgent string `json:"targetAgent,omitempty"`
	ActorName   string `json:"actorRealName,omitempty"`
	At          int64  `json:"at"`
}

func (a *App) ciAlerts(p *Player) []ciAlert {
	q := `SELECT u.id, u.ability, u.result, u.created_at, COALESCE(t.agent_name, ''), act.real_name, r.use_id IS NOT NULL
		FROM ability_uses u
		JOIN players act ON act.id = u.actor_id
		LEFT JOIN players t ON t.id = u.target_id
		LEFT JOIN ci_reveals r ON r.use_id = u.id AND r.player_id = ?
		WHERE u.event_id = ? AND u.target_faction_id = ? AND u.actor_id <> ?
		  AND u.ability IN ('` + strings.Join(hostileAbilities, "','") + `')
		ORDER BY u.id DESC LIMIT 40`
	rows, err := a.db.Query(q, p.ID, p.EventID, p.FactionID, p.ID)
	out := []ciAlert{}
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var x ciAlert
		var actor string
		var revealed bool
		if rows.Scan(&x.ID, &x.Ability, &x.Result, &x.At, &x.TargetAgent, &actor, &revealed) == nil {
			if revealed {
				x.ActorName = actor
			}
			out = append(out, x)
		}
	}
	return out
}

func (a *App) handleReveal(w http.ResponseWriter, r *http.Request, p *Player) {
	var body struct {
		UseID int64 `json:"useId"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	if !a.abilityAllowed(w, p, RoleCounterintel) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	var actor string
	err := a.db.QueryRow(`SELECT act.real_name FROM ability_uses u JOIN players act ON act.id = u.actor_id
		WHERE u.id = ? AND u.event_id = ? AND u.target_faction_id = ? AND u.actor_id <> ?`, body.UseID, p.EventID, p.FactionID, p.ID).Scan(&actor)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "unknown_alert")
		return
	}
	var done int
	_ = a.db.QueryRow("SELECT COUNT(*) FROM ci_reveals WHERE player_id = ? AND use_id = ?", p.ID, body.UseID).Scan(&done)
	if done == 0 {
		if !a.charge(w, p, revealPrice, "prověrka") {
			return
		}
		_, _ = a.db.Exec("INSERT INTO ci_reveals(player_id, use_id) VALUES(?, ?)", p.ID, body.UseID)
		a.logUse(p.EventID, p.ID, RoleCounterintel, 0, "reveal")
	}
	writeJSON(w, http.StatusOK, map[string]any{"realName": actor})
}

// ---- Forger and identity cards ------------------------------------------------------------------

func (a *App) handleForge(w http.ResponseWriter, r *http.Request, p *Player) {
	var body struct {
		AgentName string `json:"agentName"`
		FactionID int64  `json:"factionId"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	if !a.abilityAllowed(w, p, RoleForger) {
		return
	}
	name, valid := cleanBody(body.AgentName, 40)
	factions, _ := loadFactions(a.db, p.EventID)
	if !valid || findFaction(factions, body.FactionID) == nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.charge(w, p, forgePrice, "padělek") {
		return
	}
	until := now() + forgeSeconds
	var code string
	for {
		code = "F" + randCode(6)
		if _, err := a.db.Exec("INSERT INTO forgeries(event_id, forger_id, code, agent_name, faction_id, until) VALUES(?, ?, ?, ?, ?, ?)",
			p.EventID, p.ID, code, name, body.FactionID, until); err == nil {
			break
		}
	}
	a.logUseFaction(p.EventID, p.ID, RoleForger, 0, body.FactionID, "ok")
	writeJSON(w, http.StatusOK, map[string]any{"code": code, "until": until})
}

// scanIdentity resolves an identity card: a real one (A + agent code) or a forgery (F…).
// Both answer the same way, so the scanner cannot tell them apart.
func (a *App) scanIdentity(w http.ResponseWriter, p *Player, code string) {
	var name string
	var fid int64
	if strings.HasPrefix(code, "A") {
		t, err := loadPlayer(a.db, "event_id = ? AND agent_code = ?", p.EventID, code[1:])
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"kind": "unknown"})
			return
		}
		name, fid = t.AgentName, t.DisplayFactionID()
	} else if a.db.QueryRow("SELECT agent_name, faction_id FROM forgeries WHERE event_id = ? AND code = ? AND until > ?",
		p.EventID, code, now()).Scan(&name, &fid) != nil {
		writeJSON(w, http.StatusOK, map[string]any{"kind": "unknown"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"kind": "identity", "agentName": name, "factionId": fid})
}

// ---- Sleeper -----------------------------------------------------------------------------------

// wakeSleepers gives every sleeper of the event a random extra ability (act 3).
// The awakened ability is remembered as the sleeper role's cover so the dossier shows "Sleeper · Hacker".
func (a *App) wakeSleepers(eventID int64) {
	rows, err := a.db.Query(`SELECT pr.player_id FROM player_roles pr JOIN players p ON p.id = pr.player_id
		WHERE p.event_id = ? AND pr.role = ? AND COALESCE(pr.cover_role, '') = ''`, eventID, RoleSleeper)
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
		roles, _ := loadRoles(a.db, id)
		var pool []string
		for _, r := range sleeperPool {
			if !hasRole(roles, r) {
				pool = append(pool, r)
			}
		}
		if len(pool) == 0 {
			continue
		}
		role := pool[rand.IntN(len(pool))]
		_, _ = a.db.Exec("INSERT INTO player_roles(player_id, role) VALUES(?, ?)", id, role)
		_, _ = a.db.Exec("UPDATE player_roles SET cover_role = ? WHERE player_id = ? AND role = ?", role, id, RoleSleeper)
		a.hub.publishTo(eventID, "me", id)
	}
	a.push.notify(ids, "notify.awake")
}

// ---- Overview for the abilities page -----------------------------------------------------------

func (a *App) extendAbilities(p *Player, roles []RoleRow, resp map[string]any) {
	t := now()
	resp["identity"] = map[string]any{"code": "A" + p.AgentCode}

	if hasRole(roles, RoleHacker) {
		active := []map[string]any{}
		rows, err := a.db.Query("SELECT faction_id, MAX(until) FROM hacks WHERE hacker_id = ? AND until > ? GROUP BY faction_id", p.ID, t)
		if err == nil {
			for rows.Next() {
				var fid, until int64
				if rows.Scan(&fid, &until) == nil {
					active = append(active, map[string]any{"factionId": fid, "until": until})
				}
			}
			rows.Close()
		}
		resp["hacker"] = map[string]any{"price": hackPrice, "minutes": hackSeconds / 60, "active": active}
	}

	if hasRole(roles, RoleAnalyst) {
		results := []map[string]any{}
		rows, err := a.db.Query(`SELECT t.agent_name, t.real_name, u.result, u.created_at FROM ability_uses u
			JOIN players t ON t.id = u.target_id WHERE u.actor_id = ? AND u.ability = ? ORDER BY u.id DESC`, p.ID, RoleAnalyst)
		if err == nil {
			for rows.Next() {
				var agent, real, result string
				var at int64
				if rows.Scan(&agent, &real, &result, &at) == nil {
					x := map[string]any{"agentName": agent, "blocked": result == "blocked", "at": at}
					if result == "ok" {
						x["realName"] = real
					}
					results = append(results, x)
				}
			}
			rows.Close()
		}
		resp["analyst"] = map[string]any{"price": analyzePrice, "results": results}
	}

	if hasRole(roles, RoleMedic) {
		var cooldown int64
		if last := a.lastUse(p.ID, RoleMedic, "healed"); last+healCooldown > t {
			cooldown = last + healCooldown
		}
		resp["medic"] = map[string]any{"cooldownUntil": cooldown, "reward": healReward, "epidemic": a.paralyzedCount(p.EventID) >= epidemicSize}
	}

	if hasRole(roles, RoleBodyguard) {
		bg := map[string]any{}
		var pid, since int64
		var name string
		if a.db.QueryRow(`SELECT pr.protege_id, pr.since, pl.real_name FROM protections pr JOIN players pl ON pl.id = pr.protege_id
			WHERE pr.bodyguard_id = ?`, p.ID).Scan(&pid, &since, &name) == nil {
			bg["protege"] = map[string]any{"id": pid, "realName": name}
			if since+protectCooldown > t {
				bg["changeAt"] = since + protectCooldown
			}
		}
		resp["bodyguard"] = bg
	}

	if hasRole(roles, RoleCounterintel) {
		resp["counterintel"] = map[string]any{"price": revealPrice, "alerts": a.ciAlerts(p)}
	}

	if hasRole(roles, RoleForger) {
		list := []map[string]any{}
		rows, err := a.db.Query("SELECT code, agent_name, faction_id, until FROM forgeries WHERE forger_id = ? AND until > ? ORDER BY id DESC", p.ID, t)
		if err == nil {
			for rows.Next() {
				var code, name string
				var fid, until int64
				if rows.Scan(&code, &name, &fid, &until) == nil {
					list = append(list, map[string]any{"code": code, "agentName": name, "factionId": fid, "until": until})
				}
			}
			rows.Close()
		}
		resp["forger"] = map[string]any{"price": forgePrice, "minutes": forgeSeconds / 60, "forgeries": list}
	}

	if hasRole(roles, RoleGossip) {
		resp["gossip"] = true
	}

	if i := slices.IndexFunc(roles, func(r RoleRow) bool { return r.Role == RoleSleeper }); i >= 0 {
		resp["sleeper"] = map[string]any{"awakened": roles[i].Cover}
	}
}
