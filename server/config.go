package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// ---- Game configuration ------------------------------------------------------------------------
//
// Everything specific to one game (factions, code names, act names, HQ announcements, missions,
// trigger texts, players) lives in a JSON file that Řídicí uploads when creating an event or later
// on the story page. The engine ships only a neutral default (default-game.json). An event can be
// exported back to the same format. See docs/KONFIGURACE.md.

//go:embed default-game.json
var defaultGameJSON []byte

// Text is a text in both languages; either may be empty.
type Text struct {
	CS string `json:"cs,omitempty"`
	EN string `json:"en,omitempty"`
}

func (t Text) In(lang string) string {
	if lang == "en" && t.EN != "" {
		return t.EN
	}
	if t.CS != "" {
		return t.CS
	}
	return t.EN
}

func (t Text) empty() bool { return strings.TrimSpace(t.CS) == "" && strings.TrimSpace(t.EN) == "" }

type FactionConfig struct {
	Key         string `json:"key"`
	Name        Text   `json:"name"`
	Independent bool   `json:"independent,omitempty"`
}

type BeatConfig struct {
	Act       int  `json:"act"`
	OffsetMin int  `json:"offsetMin"`
	Push      bool `json:"push,omitempty"`
	Text      Text `json:"text"`
}

type MissionConfig struct {
	Act       int    `json:"act"`
	Kind      string `json:"kind"`            // manual | code | mole
	Scope     string `json:"scope,omitempty"` // all | factions | independent
	Tag       string `json:"tag,omitempty"`   // fragment
	Reward    int64  `json:"reward"`
	Exclusive bool   `json:"exclusive,omitempty"`
	Hidden    bool   `json:"hidden,omitempty"`
	Title     Text   `json:"title"`
	Body      Text   `json:"body"`
}

type GameConfig struct {
	Name           string          `json:"name,omitempty"`
	StartsAt       string          `json:"startsAt,omitempty"`
	Lang           string          `json:"lang,omitempty"`
	MinFactionSize int             `json:"minFactionSize,omitempty"`
	Factions       []FactionConfig `json:"factions,omitempty"`
	AgentNames     []string        `json:"agentNames,omitempty"`
	Acts           []Text          `json:"acts,omitempty"` // names of acts 1..n; the last act wakes the sleepers
	Beats          []BeatConfig    `json:"beats,omitempty"`
	Missions       []MissionConfig `json:"missions,omitempty"`
	Triggers       map[string]Text `json:"triggers,omitempty"`
	Players        []string        `json:"players,omitempty"`
	Mode           string          `json:"mode,omitempty"` // factions (default) | traitors
}

// EventSettings is the part of the configuration kept with the event (the rest goes to tables).
type EventSettings struct {
	AgentNames []string        `json:"agentNames,omitempty"`
	Acts       []Text          `json:"acts,omitempty"`
	Triggers   map[string]Text `json:"triggers,omitempty"`
}

// defaultActCount applies when a configuration has no act names of its own.
const defaultActCount = 3

var defaultConfig = func() *GameConfig {
	var c GameConfig
	if err := json.Unmarshal(defaultGameJSON, &c); err != nil {
		panic("default-game.json: " + err.Error())
	}
	if err := c.validate(); err != nil {
		panic("default-game.json: " + err.Error())
	}
	return &c
}()

// parseSettings reads the stored settings of an event and fills gaps from the default.
func parseSettings(raw string) *EventSettings {
	s := &EventSettings{}
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), s)
	}
	if len(s.AgentNames) == 0 {
		s.AgentNames = defaultConfig.AgentNames
	}
	if len(s.Acts) == 0 {
		s.Acts = defaultConfig.Acts
	}
	return s
}

func (s *EventSettings) trigger(key, lang string) string {
	if t, ok := s.Triggers[key]; ok && !t.empty() {
		return t.In(lang)
	}
	return defaultConfig.Triggers[key].In(lang)
}

var (
	missionKinds  = []string{"manual", "code", "mole"}
	missionScopes = []string{"all", "factions", "independent"}
)

// validate checks a configuration and fills defaults inside it. Sections that are missing stay
// missing: on import they mean "keep what the event has".
func (c *GameConfig) validate() error {
	c.Name = strings.TrimSpace(c.Name)
	if c.Lang != "" && c.Lang != "cs" && c.Lang != "en" {
		return errors.New("lang must be cs or en")
	}
	if c.MinFactionSize < 0 {
		return errors.New("minFactionSize must be positive")
	}
	if len(c.Factions) > 0 {
		keys := map[string]bool{}
		regular := 0
		for i, f := range c.Factions {
			if f.Key == "" || keys[f.Key] {
				return fmt.Errorf("faction %d: missing or duplicate key", i+1)
			}
			if f.Name.empty() {
				return fmt.Errorf("faction %q: missing name", f.Key)
			}
			keys[f.Key] = true
			if !f.Independent {
				regular++
			}
		}
		if regular < 2 {
			return errors.New("at least two regular (not independent) factions are needed")
		}
	}
	acts := len(c.Acts)
	if acts == 0 {
		acts = defaultActCount
	}
	for i, b := range c.Beats {
		if b.Act < 1 || b.Act > acts || b.OffsetMin < 0 || b.Text.empty() {
			return fmt.Errorf("beat %d: act 1–%d, offsetMin ≥ 0 and a text are required", i+1, acts)
		}
	}
	for i := range c.Missions {
		m := &c.Missions[i]
		if m.Scope == "" {
			m.Scope = "all"
		}
		if m.Act < 1 || m.Act > acts || m.Title.empty() || m.Reward < 0 ||
			!slices.Contains(missionKinds, m.Kind) || !slices.Contains(missionScopes, m.Scope) || (m.Tag != "" && m.Tag != "fragment") {
			return fmt.Errorf("mission %d: act 1–%d, title, reward ≥ 0, kind manual|code|mole, scope all|factions|independent, tag fragment or empty", i+1, acts)
		}
	}
	return nil
}

func (c *GameConfig) settings() *EventSettings {
	return &EventSettings{AgentNames: c.AgentNames, Acts: c.Acts, Triggers: c.Triggers}
}

func readConfig(raw json.RawMessage) (*GameConfig, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var c GameConfig
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return nil, err
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

// ---- Applying a configuration to an event -----------------------------------------------------

func insertFactions(q queryer, eventID int64, fs []FactionConfig) error {
	for _, f := range fs {
		if _, err := q.Exec("INSERT INTO factions(event_id, key, name_cs, name_en, independent) VALUES(?, ?, ?, ?, ?)",
			eventID, f.Key, f.Name.In("cs"), f.Name.In("en"), f.Independent); err != nil {
			return err
		}
	}
	return nil
}

func insertStory(q queryer, eventID int64, lang string, c *GameConfig) error {
	for _, b := range c.Beats {
		if _, err := q.Exec("INSERT INTO story_beats(event_id, act, offset_min, body, push) VALUES(?, ?, ?, ?, ?)",
			eventID, b.Act, b.OffsetMin, b.Text.In(lang), b.Push); err != nil {
			return err
		}
	}
	for i, m := range c.Missions {
		var code any
		if m.Kind == "code" {
			code = newMissionCode(q)
		}
		if _, err := q.Exec(`INSERT INTO missions(event_id, act, kind, scope, tag, title, body, code, reward, exclusive, hidden, sort)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, eventID, m.Act, m.Kind, m.Scope, m.Tag, m.Title.In(lang), m.Body.In(lang),
			code, m.Reward, m.Exclusive, m.Hidden, i); err != nil {
			return err
		}
	}
	return nil
}

func saveSettings(q queryer, eventID int64, s *EventSettings) error {
	b, _ := json.Marshal(s)
	_, err := q.Exec("UPDATE events SET config = ? WHERE id = ?", string(b), eventID)
	return err
}

var errGameRunning = errors.New("game_running")

// importConfig applies an uploaded configuration to an existing event. The story, factions and
// players can only change before the game starts; names, act names and trigger texts any time.
func (a *App) importConfig(eventID int64, c *GameConfig) error {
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
	beforeGame := ev.Phase == "setup" || ev.Phase == "selection"
	if !beforeGame && (len(c.Factions) > 0 || len(c.Beats) > 0 || len(c.Missions) > 0 || len(c.Players) > 0) {
		return errGameRunning
	}
	if c.Name != "" {
		if _, err := tx.Exec("UPDATE events SET name = ? WHERE id = ?", c.Name, eventID); err != nil {
			return err
		}
	}
	if c.StartsAt != "" {
		_, _ = tx.Exec("UPDATE events SET starts_at = ? WHERE id = ?", c.StartsAt, eventID)
	}
	if c.Lang != "" {
		ev.Lang = c.Lang
		_, _ = tx.Exec("UPDATE events SET lang = ? WHERE id = ?", c.Lang, eventID)
	}
	if c.MinFactionSize > 0 {
		_, _ = tx.Exec("UPDATE events SET min_faction_size = ? WHERE id = ?", c.MinFactionSize, eventID)
	}
	if len(c.Factions) > 0 {
		// Applications point at factions; they are made again after the change.
		if _, err := tx.Exec("DELETE FROM applications WHERE player_id IN (SELECT id FROM players WHERE event_id = ?)", eventID); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM factions WHERE event_id = ?", eventID); err != nil {
			return err
		}
		if err := insertFactions(tx, eventID, c.Factions); err != nil {
			return err
		}
	}
	if len(c.Beats) > 0 || len(c.Missions) > 0 {
		if _, err := tx.Exec("DELETE FROM story_beats WHERE event_id = ?", eventID); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM missions WHERE event_id = ?", eventID); err != nil {
			return err
		}
		if err := insertStory(tx, eventID, ev.Lang, c); err != nil {
			return err
		}
	}
	s := ev.settings
	if len(c.AgentNames) > 0 {
		s.AgentNames = c.AgentNames
	}
	if len(c.Acts) > 0 {
		s.Acts = c.Acts
	}
	if len(c.Triggers) > 0 {
		s.Triggers = c.Triggers
	}
	if err := saveSettings(tx, eventID, s); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if len(c.Players) > 0 {
		var existing []string
		players, _ := loadPlayers(a.db, eventID)
		for _, p := range players {
			existing = append(existing, p.RealName)
		}
		var add []string
		for _, n := range c.Players {
			if n = strings.TrimSpace(n); n != "" && !slices.Contains(existing, n) && !slices.Contains(add, n) {
				add = append(add, n)
			}
		}
		if err := addPlayers(a.db, eventID, add); err != nil {
			return err
		}
	}
	for _, topic := range []string{"event", "missions", "story"} {
		a.hub.publish(eventID, topic, nil)
	}
	return nil
}

// exportConfig writes an event back as a configuration (texts in the event language).
func exportConfig(q queryer, eventID int64) (*GameConfig, error) {
	ev, err := loadEvent(q, eventID)
	if err != nil {
		return nil, err
	}
	in := func(s string) Text {
		if ev.Lang == "en" {
			return Text{EN: s}
		}
		return Text{CS: s}
	}
	c := &GameConfig{Name: ev.Name, StartsAt: ev.StartsAt, Lang: ev.Lang, MinFactionSize: ev.MinFactionSize,
		AgentNames: ev.settings.AgentNames, Acts: ev.settings.Acts, Triggers: ev.settings.Triggers}
	factions, err := loadFactions(q, eventID)
	if err != nil {
		return nil, err
	}
	for _, f := range factions {
		c.Factions = append(c.Factions, FactionConfig{Key: f.Key, Name: Text{CS: f.NameCS, EN: f.NameEN}, Independent: f.Independent})
	}
	rows, err := q.Query("SELECT act, offset_min, push, body FROM story_beats WHERE event_id = ? ORDER BY act, offset_min, id", eventID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var b BeatConfig
		var body string
		if rows.Scan(&b.Act, &b.OffsetMin, &b.Push, &body) == nil {
			b.Text = in(body)
			c.Beats = append(c.Beats, b)
		}
	}
	rows.Close()
	rows, err = q.Query("SELECT act, kind, scope, tag, reward, exclusive, hidden, title, body FROM missions WHERE event_id = ? ORDER BY act, sort, id", eventID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var m MissionConfig
		var title, body string
		if rows.Scan(&m.Act, &m.Kind, &m.Scope, &m.Tag, &m.Reward, &m.Exclusive, &m.Hidden, &title, &body) == nil {
			m.Title, m.Body = in(title), in(body)
			c.Missions = append(c.Missions, m)
		}
	}
	rows.Close()
	players, err := loadPlayers(q, eventID)
	if err != nil {
		return nil, err
	}
	for _, p := range players {
		c.Players = append(c.Players, p.RealName)
	}
	return c, nil
}

// ---- Handlers ----------------------------------------------------------------------------------

func (a *App) handleAdminExportConfig(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	if !okID {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	c, err := exportConfig(a.db, id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="event-%d.json"`, id))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	_ = enc.Encode(c)
}

func (a *App) handleAdminImportConfig(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	var body struct {
		Config json.RawMessage `json:"config"`
	}
	if !okID || readJSONLimit(r, &body, 1<<20) != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	c, err := readConfig(body.Config)
	if err != nil || c == nil {
		msg := "empty"
		if err != nil {
			msg = err.Error()
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_config", "detail": msg})
		return
	}
	if err := a.importConfig(id, c); err != nil {
		if errors.Is(err, errGameRunning) {
			writeErr(w, http.StatusConflict, "game_running")
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "db", "detail": err.Error()})
		return
	}
	ok(w)
}
