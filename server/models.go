package main

import (
	"database/sql"
	"errors"
)

type queryer interface {
	QueryRow(query string, args ...any) *sql.Row
	Query(query string, args ...any) (*sql.Rows, error)
	Exec(query string, args ...any) (sql.Result, error)
}

type Event struct {
	ID                int64  `json:"id"`
	Name              string `json:"name"`
	StartsAt          string `json:"startsAt"`
	Phase             string `json:"phase"`
	Lang              string `json:"lang"`
	MinFactionSize    int    `json:"minFactionSize"`
	SelectionDeadline int64  `json:"selectionDeadline"`
}

const eventCols = "id, name, starts_at, phase, lang, min_faction_size, COALESCE(selection_deadline, 0)"

func loadEvent(q queryer, id int64) (*Event, error) {
	e := &Event{}
	err := q.QueryRow("SELECT "+eventCols+" FROM events WHERE id = ?", id).
		Scan(&e.ID, &e.Name, &e.StartsAt, &e.Phase, &e.Lang, &e.MinFactionSize, &e.SelectionDeadline)
	if err != nil {
		return nil, err
	}
	return e, nil
}

type Faction struct {
	ID          int64  `json:"id"`
	Key         string `json:"key"`
	NameCS      string `json:"nameCs"`
	NameEN      string `json:"nameEn"`
	Independent bool   `json:"independent"`
	Treasury    int64  `json:"-"`
}

func loadFactions(q queryer, eventID int64) ([]*Faction, error) {
	rows, err := q.Query("SELECT id, key, name_cs, name_en, independent, treasury FROM factions WHERE event_id = ? ORDER BY id", eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Faction
	for rows.Next() {
		f := &Faction{}
		if err := rows.Scan(&f.ID, &f.Key, &f.NameCS, &f.NameEN, &f.Independent, &f.Treasury); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func findFaction(fs []*Faction, id int64) *Faction {
	for _, f := range fs {
		if f.ID == id {
			return f
		}
	}
	return nil
}

type Player struct {
	ID             int64
	EventID        int64
	RealName       string
	Token          string
	AgentName      string
	AgentCode      string
	Lang           string
	FactionID      int64 // 0 = not assigned yet
	ShownFactionID int64 // 0 = not planted
	Chief          bool
	Wallet         int64
	ParalyzedUntil int64
}

const playerCols = "id, event_id, real_name, token, agent_name, agent_code, lang, COALESCE(faction_id, 0), COALESCE(shown_faction_id, 0), chief, wallet, COALESCE(paralyzed_until, 0)"

type scanner interface{ Scan(dest ...any) error }

func scanPlayer(s scanner) (*Player, error) {
	p := &Player{}
	err := s.Scan(&p.ID, &p.EventID, &p.RealName, &p.Token, &p.AgentName, &p.AgentCode, &p.Lang,
		&p.FactionID, &p.ShownFactionID, &p.Chief, &p.Wallet, &p.ParalyzedUntil)
	if err != nil {
		return nil, err
	}
	return p, nil
}

func loadPlayer(q queryer, where string, args ...any) (*Player, error) {
	return scanPlayer(q.QueryRow("SELECT "+playerCols+" FROM players WHERE "+where, args...))
}

func loadPlayers(q queryer, eventID int64) ([]*Player, error) {
	rows, err := q.Query("SELECT "+playerCols+" FROM players WHERE event_id = ? ORDER BY id", eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Player
	for rows.Next() {
		p, err := scanPlayer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DisplayFactionID is the faction everybody (including the player's official faction) sees the player in.
func (p *Player) DisplayFactionID() int64 {
	if p.ShownFactionID != 0 {
		return p.ShownFactionID
	}
	return p.FactionID
}

func (p *Player) Paralyzed() bool { return p.ParalyzedUntil > now() }

type RoleRow struct {
	Role  string `json:"role"`
	Cover string `json:"cover,omitempty"`
}

func loadRoles(q queryer, playerID int64) ([]RoleRow, error) {
	rows, err := q.Query("SELECT role, COALESCE(cover_role, '') FROM player_roles WHERE player_id = ? ORDER BY role", playerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RoleRow
	for rows.Next() {
		var r RoleRow
		if err := rows.Scan(&r.Role, &r.Cover); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func hasRole(roles []RoleRow, role string) bool {
	for _, r := range roles {
		if r.Role == role {
			return true
		}
	}
	return false
}

// viewableFactions returns the regular factions whose member list and channel the player can see.
// A double agent sees both the faction he is planted in and his real faction.
func viewableFactions(q queryer, p *Player, factions []*Faction) []*Faction {
	var out []*Faction
	add := func(id int64) {
		f := findFaction(factions, id)
		if f == nil || f.Independent {
			return
		}
		for _, x := range out {
			if x.ID == id {
				return
			}
		}
		out = append(out, f)
	}
	add(p.DisplayFactionID())
	if p.ShownFactionID != 0 {
		add(p.FactionID)
	}
	return out
}

// factionViewerIDs returns ids of players allowed to read faction f's channel and member list.
func factionViewerIDs(q queryer, factionID int64) (map[int64]bool, error) {
	rows, err := q.Query(`SELECT id FROM players
		WHERE COALESCE(shown_faction_id, faction_id) = ?
		   OR (faction_id = ? AND shown_faction_id IS NOT NULL)`, factionID, factionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

var errNotFound = errors.New("not_found")
