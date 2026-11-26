package main

import (
	"database/sql"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
)

// ---- Game template: "Operace Jmelí" -------------------------------------------------------

type factionTemplate struct {
	Key, NameCS, NameEN string
	Independent         bool
}

var factionTemplates = []factionTemplate{
	{"santa", "Santova síť profesionálů", "Santa's Network of Professionals", false},
	{"angels", "Mikulášova andělská úderka", "St. Nicholas' Angelic Strike Force", false},
	{"mafia", "Ježíškova mafie", "The Christkind Mafia", false},
	{"independent", "Nezávislí", "Independents", true},
}

const (
	RoleChief  = "chief"
	RoleDouble = "double"
)

// Every player picks two different roles. Chief and double agent are special.
var allRoles = []string{
	RoleChief, RoleDouble, "seducer", "hacker", "assassin", "analyst",
	"medic", "bodyguard", "counterintel", "forger", "gossip", "sleeper",
}

var regularRoles = []string{
	"seducer", "hacker", "assassin", "analyst", "medic", "bodyguard", "counterintel", "forger", "gossip", "sleeper",
}

var agentNames = []string{
	"Sob", "Perník", "Jmelí", "Rampouch", "Purpura", "Skořice", "Vanilka", "Kometa", "Vločka", "Cukrkandl",
	"Punč", "Svařák", "Hvězdička", "Rolnička", "Šiška", "Mandle", "Ozdoba", "Prskavka", "Kapr", "Saně",
	"Zvoneček", "Andílek", "Linecké", "Vosí hnízdo", "Pracna", "Medvědí tlapka", "Kokoska", "Laskonka",
	"Rumová koule", "Datle", "Hřebíček", "Badyán", "Jablíčko", "Ořech", "Sněhulák", "Stromek", "Svíčka",
	"Vánočka", "Jesle", "Lametta", "Šlehačka", "Kakao", "Marcipán", "Pomeranč", "Rozinka",
}

const (
	startWalletAgent       = 5
	startWalletIndependent = 10
	treasuryPerPlayer      = 5
)

func validRole(r string) bool { return slices.Contains(allRoles, r) }

// ---- Event creation ------------------------------------------------------------------------

func createEvent(db *sql.DB, name, startsAt, lang string) (int64, error) {
	tx, err := db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.Exec("INSERT INTO events(name, starts_at, lang, created_at) VALUES(?, ?, ?, ?)", name, startsAt, lang, now())
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	for _, f := range factionTemplates {
		if _, err := tx.Exec("INSERT INTO factions(event_id, key, name_cs, name_en, independent) VALUES(?, ?, ?, ?, ?)",
			id, f.Key, f.NameCS, f.NameEN, f.Independent); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit()
}

func addPlayers(db *sql.DB, eventID int64, names []string) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	used := map[string]bool{}
	rows, err := tx.Query("SELECT agent_name, agent_code FROM players WHERE event_id = ?", eventID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var n, c string
		if err := rows.Scan(&n, &c); err != nil {
			rows.Close()
			return err
		}
		used[n] = true
		used["code:"+c] = true
	}
	rows.Close()
	free := []string{}
	for _, n := range agentNames {
		if !used[n] {
			free = append(free, n)
		}
	}
	rand.Shuffle(len(free), func(i, j int) { free[i], free[j] = free[j], free[i] })
	for i, real := range names {
		var agent string
		if len(free) > 0 {
			agent, free = free[0], free[1:]
		} else {
			agent = fmt.Sprintf("Agent %03d", len(used)+i+1)
		}
		code := randCode(4)
		for used["code:"+code] {
			code = randCode(4)
		}
		used["code:"+code] = true
		if _, err := tx.Exec(`INSERT INTO players(event_id, real_name, token, agent_name, agent_code, created_at)
			VALUES(?, ?, ?, ?, ?, ?)`, eventID, real, randToken(24), agent, code, now()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ---- Selection phase -----------------------------------------------------------------------

type application struct {
	FactionID int64  `json:"factionId"`
	Role1     string `json:"role1"`
	Role2     string `json:"role2"`
}

type selectionFaction struct {
	*Faction
	Count      int            `json:"count"`
	RoleCounts map[string]int `json:"roleCounts"`
}

type selectionStatus struct {
	Factions       []selectionFaction `json:"factions"`
	Votes          int                `json:"votes"`
	Total          int                `json:"total"`
	Needed         int                `json:"needed"`
	FactionsOK     bool               `json:"factionsOk"`
	MinFactionSize int                `json:"minFactionSize"`
	Deadline       int64              `json:"deadline"`
	CanLock        bool               `json:"canLock"`
}

func loadSelectionStatus(q queryer, ev *Event) (*selectionStatus, error) {
	factions, err := loadFactions(q, ev.ID)
	if err != nil {
		return nil, err
	}
	st := &selectionStatus{MinFactionSize: ev.MinFactionSize, Deadline: ev.SelectionDeadline}
	idx := map[int64]int{}
	for i, f := range factions {
		st.Factions = append(st.Factions, selectionFaction{Faction: f, RoleCounts: map[string]int{}})
		idx[f.ID] = i
	}
	rows, err := q.Query(`SELECT a.faction_id, a.role1, a.role2 FROM applications a
		JOIN players p ON p.id = a.player_id WHERE p.event_id = ?`, ev.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var a application
		if err := rows.Scan(&a.FactionID, &a.Role1, &a.Role2); err != nil {
			rows.Close()
			return nil, err
		}
		if i, ok := idx[a.FactionID]; ok {
			st.Factions[i].Count++
			st.Factions[i].RoleCounts[a.Role1]++
			st.Factions[i].RoleCounts[a.Role2]++
		}
	}
	rows.Close()
	if err := q.QueryRow("SELECT COUNT(*) FROM players WHERE event_id = ?", ev.ID).Scan(&st.Total); err != nil {
		return nil, err
	}
	if err := q.QueryRow("SELECT COUNT(*) FROM votes v JOIN players p ON p.id = v.player_id WHERE p.event_id = ?", ev.ID).Scan(&st.Votes); err != nil {
		return nil, err
	}
	st.Needed = (2*st.Total + 2) / 3
	st.FactionsOK = true
	for _, f := range st.Factions {
		if !f.Independent && f.Count < ev.MinFactionSize {
			st.FactionsOK = false
		}
	}
	st.CanLock = ev.Phase == "selection" && st.Total > 0 && st.Votes >= st.Needed && st.FactionsOK
	return st, nil
}

// normalizeRoles makes sure a player ends up with exactly two different valid roles
// that are allowed in the chosen faction.
func normalizeRoles(roles []string, independent bool) []string {
	var out []string
	for _, r := range roles {
		if !validRole(r) || slices.Contains(out, r) {
			continue
		}
		if independent && (r == RoleChief || r == RoleDouble) {
			continue
		}
		out = append(out, r)
	}
	if slices.Contains(out, RoleChief) && slices.Contains(out, RoleDouble) {
		out = slices.DeleteFunc(out, func(r string) bool { return r == RoleDouble })
	}
	for len(out) < 2 {
		out = append(out, randomRegularRole(out))
	}
	return out[:2]
}

func randomRegularRole(have []string) string {
	var pool []string
	for _, r := range regularRoles {
		if !slices.Contains(have, r) {
			pool = append(pool, r)
		}
	}
	return pool[rand.IntN(len(pool))]
}

var errWrongPhase = errors.New("wrong_phase")

// lockSelection writes the applications as final factions and roles and starts the game.
func (a *App) lockSelection(eventID int64) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	ev, err := loadEvent(tx, eventID)
	if err != nil {
		return err
	}
	if ev.Phase != "selection" {
		return errWrongPhase
	}
	factions, err := loadFactions(tx, eventID)
	if err != nil {
		return err
	}
	var regular []*Faction
	for _, f := range factions {
		if !f.Independent {
			regular = append(regular, f)
		}
	}
	players, err := loadPlayers(tx, eventID)
	if err != nil {
		return err
	}

	apps := map[int64]application{}
	counts := map[int64]int{}
	rows, err := tx.Query(`SELECT a.player_id, a.faction_id, a.role1, a.role2 FROM applications a
		JOIN players p ON p.id = a.player_id WHERE p.event_id = ?`, eventID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var pid int64
		var ap application
		if err := rows.Scan(&pid, &ap.FactionID, &ap.Role1, &ap.Role2); err != nil {
			rows.Close()
			return err
		}
		if findFaction(factions, ap.FactionID) != nil {
			apps[pid] = ap
			counts[ap.FactionID]++
		}
	}
	rows.Close()

	type assignment struct {
		faction *Faction
		roles   []string
		chief   bool
	}
	assign := map[int64]*assignment{}
	byFaction := map[int64][]int64{}

	for _, p := range players {
		as := &assignment{}
		if ap, ok := apps[p.ID]; ok {
			as.faction = findFaction(factions, ap.FactionID)
			as.roles = normalizeRoles([]string{ap.Role1, ap.Role2}, as.faction.Independent)
		} else {
			// Players who did not apply go to the smallest regular faction with random roles.
			var best *Faction
			for _, f := range regular {
				if best == nil || counts[f.ID] < counts[best.ID] {
					best = f
				}
			}
			if best == nil {
				best = factions[0]
			}
			counts[best.ID]++
			as.faction = best
			as.roles = normalizeRoles(nil, best.Independent)
		}
		assign[p.ID] = as
		byFaction[as.faction.ID] = append(byFaction[as.faction.ID], p.ID)
	}

	// Exactly one chief per regular faction.
	for _, f := range regular {
		members := byFaction[f.ID]
		if len(members) == 0 {
			continue
		}
		var candidates []int64
		for _, pid := range members {
			if slices.Contains(assign[pid].roles, RoleChief) {
				candidates = append(candidates, pid)
			}
		}
		var winner int64
		if len(candidates) > 0 {
			winner = candidates[rand.IntN(len(candidates))]
		} else {
			// Nobody applied: draw a chief among members who are not double agents.
			var pool []int64
			for _, pid := range members {
				if !slices.Contains(assign[pid].roles, RoleDouble) {
					pool = append(pool, pid)
				}
			}
			if len(pool) == 0 {
				pool = members
			}
			winner = pool[rand.IntN(len(pool))]
			as := assign[winner]
			as.roles = slices.DeleteFunc(as.roles, func(r string) bool { return r == RoleDouble })
			if len(as.roles) >= 2 {
				as.roles = as.roles[:1]
			}
			as.roles = append(as.roles, RoleChief)
		}
		for _, pid := range candidates {
			if pid == winner {
				continue
			}
			as := assign[pid]
			rest := slices.DeleteFunc(slices.Clone(as.roles), func(r string) bool { return r == RoleChief })
			as.roles = append(rest, randomRegularRole(append(rest, RoleChief)))
		}
		assign[winner].chief = true
	}

	ts := now()
	if _, err := tx.Exec("DELETE FROM player_roles WHERE player_id IN (SELECT id FROM players WHERE event_id = ?)", eventID); err != nil {
		return err
	}
	for _, p := range players {
		as := assign[p.ID]
		wallet := int64(startWalletAgent)
		if as.faction.Independent {
			wallet = startWalletIndependent
		}
		if _, err := tx.Exec("UPDATE players SET faction_id = ?, shown_faction_id = NULL, chief = ?, wallet = ?, paralyzed_until = NULL WHERE id = ?",
			as.faction.ID, as.chief, wallet, p.ID); err != nil {
			return err
		}
		for _, r := range as.roles {
			if _, err := tx.Exec("INSERT INTO player_roles(player_id, role) VALUES(?, ?)", p.ID, r); err != nil {
				return err
			}
		}
		if _, err := tx.Exec("INSERT INTO ledger(event_id, from_kind, to_kind, to_id, amount, note, created_at) VALUES(?, 'bank', 'wallet', ?, ?, 'start', ?)",
			eventID, p.ID, wallet, ts); err != nil {
			return err
		}
	}
	treasury := int64(treasuryPerPlayer * len(players))
	for _, f := range regular {
		if _, err := tx.Exec("UPDATE factions SET treasury = ? WHERE id = ?", treasury, f.ID); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO ledger(event_id, from_kind, to_kind, to_id, amount, note, created_at) VALUES(?, 'bank', 'treasury', ?, ?, 'start', ?)",
			eventID, f.ID, treasury, ts); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("UPDATE events SET phase = 'game', selection_deadline = NULL WHERE id = ?", eventID); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM votes WHERE player_id IN (SELECT id FROM players WHERE event_id = ?)", eventID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}

	a.hub.publish(eventID, "event", nil)
	a.hub.publish(eventID, "me", nil)
	ids := make([]int64, 0, len(players))
	for _, p := range players {
		ids = append(ids, p.ID)
	}
	a.push.notify(ids, "notify.locked")
	return nil
}

// maybeLock locks the selection automatically when the vote and faction conditions are met.
func (a *App) maybeLock(eventID int64) {
	ev, err := loadEvent(a.db, eventID)
	if err != nil || ev.Phase != "selection" {
		return
	}
	st, err := loadSelectionStatus(a.db, ev)
	if err != nil || !st.CanLock {
		return
	}
	_ = a.lockSelection(eventID)
}

// ---- Scores --------------------------------------------------------------------------------

type factionScore struct {
	FactionID int64 `json:"factionId"`
	Total     int64 `json:"total"`
}

func loadScores(q queryer, eventID int64) ([]factionScore, error) {
	rows, err := q.Query(`SELECT f.id, f.treasury + COALESCE((SELECT SUM(wallet) FROM players p WHERE p.faction_id = f.id), 0)
		FROM factions f WHERE f.event_id = ? AND f.independent = 0 ORDER BY f.id`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []factionScore
	for rows.Next() {
		var s factionScore
		if err := rows.Scan(&s.FactionID, &s.Total); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
