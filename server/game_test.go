package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func loadExampleConfig(t *testing.T) *GameConfig {
	t.Helper()
	raw, err := os.ReadFile("../docs/example-game.json")
	if err != nil {
		t.Fatal(err)
	}
	c, err := readConfig(raw)
	if err != nil {
		t.Fatalf("docs/example-game.json: %v", err)
	}
	return c
}

// Local game configurations (games/*/game.json, not in git) must stay valid too.
func TestLocalGameConfigs(t *testing.T) {
	files, _ := filepath.Glob("../games/*/game.json")
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := readConfig(raw); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}

func TestDefaultEventAndConfigRoundTrip(t *testing.T) {
	g := newTestGame(t)
	// An event without a configuration gets the neutral default.
	id, err := createEvent(g.app.db, &GameConfig{Name: "Bare"})
	if err != nil {
		t.Fatal(err)
	}
	ev, _ := loadEvent(g.app.db, id)
	factions, _ := loadFactions(g.app.db, id)
	if ev.ActCount() != len(defaultConfig.Acts) || len(factions) != len(defaultConfig.Factions) {
		t.Fatalf("default event: %d acts, %d factions", ev.ActCount(), len(factions))
	}

	// Export the test event and import it into the bare one.
	code, out := g.do("GET", fmt.Sprintf("/api/admin/events/%d/config", g.eventID), admin, nil)
	if code != http.StatusOK || len(out["missions"].([]any)) == 0 {
		t.Fatalf("export: %d %v", code, out)
	}
	out["players"] = []string{"Nový hráč"}
	g.mustOK("POST", fmt.Sprintf("/api/admin/events/%d/config", id), admin, map[string]any{"config": out})
	exported, _ := exportConfig(g.app.db, id)
	example := loadExampleConfig(t)
	if len(exported.Missions) != len(example.Missions) || len(exported.Beats) != len(example.Beats) || len(exported.Players) != 1 {
		t.Fatalf("after import: %d missions, %d beats, %d players", len(exported.Missions), len(exported.Beats), len(exported.Players))
	}

	// The running game refuses a new story but accepts texts.
	code, _ = g.do("POST", fmt.Sprintf("/api/admin/events/%d/config", g.eventID), admin, map[string]any{"config": out})
	if code != http.StatusConflict {
		t.Fatalf("import into running game: %d", code)
	}
	g.mustOK("POST", fmt.Sprintf("/api/admin/events/%d/config", g.eventID), admin,
		map[string]any{"config": map[string]any{"acts": []map[string]string{{"cs": "A"}, {"cs": "B"}}}})
	ev, _ = loadEvent(g.app.db, g.eventID)
	if ev.ActCount() != 2 || ev.ActName(2, "en") != "B" {
		t.Fatalf("acts after import: %v", ev.Acts)
	}

	// Broken configurations are rejected with a reason.
	code, out = g.do("POST", "/api/admin/events", admin, map[string]any{"name": "X", "config": map[string]any{"missions": []map[string]any{{"act": 9, "kind": "code"}}}})
	if code != http.StatusBadRequest || out["detail"] == nil {
		t.Fatalf("bad config: %d %v", code, out)
	}
}

// testGame sets up an event with 9 players in three factions, locked and in act 1.
type testGame struct {
	t       *testing.T
	app     *App
	mux     *http.ServeMux
	eventID int64
	players []*Player // ordered by id; 0-2 north, 3-5 south, 6-8 syndicate
	admin   string
}

func newTestGame(t *testing.T) *testGame {
	t.Helper()
	db, err := openDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	push, err := newPush(db, "http://localhost")
	if err != nil {
		t.Fatal(err)
	}
	app := &App{db: db, hub: newHub(), push: push, adminPassword: "x"}
	mux := http.NewServeMux()
	app.routes(mux)
	g := &testGame{t: t, app: app, mux: mux, admin: "admintoken"}
	app.adminSessions.Store(g.admin, now()+3600)

	cfg := loadExampleConfig(t)
	cfg.Name = "Test"
	g.eventID, err = createEvent(db, cfg)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for i := range 9 {
		names = append(names, fmt.Sprintf("Hráč %d", i))
	}
	if err := addPlayers(db, g.eventID, names); err != nil {
		t.Fatal(err)
	}
	factions, _ := loadFactions(db, g.eventID)
	players, _ := loadPlayers(db, g.eventID)
	for i, p := range players {
		f := factions[i/3] // north, south, syndicate
		db.Exec("INSERT INTO applications(player_id, faction_id, role1, role2, updated_at) VALUES(?, ?, 'medic', 'gossip', 0)", p.ID, f.ID)
	}
	db.Exec("UPDATE events SET phase = 'selection' WHERE id = ?", g.eventID)
	if err := app.lockSelection(g.eventID); err != nil {
		t.Fatal(err)
	}
	g.reload()
	return g
}

func (g *testGame) reload() {
	g.players, _ = loadPlayers(g.app.db, g.eventID)
}

// setRoles replaces a player's roles (and makes sure he is not the chief, so he can be paralyzed).
func (g *testGame) setRoles(i int, roles ...string) {
	p := g.players[i]
	g.app.db.Exec("DELETE FROM player_roles WHERE player_id = ?", p.ID)
	for _, r := range roles {
		g.app.db.Exec("INSERT INTO player_roles(player_id, role) VALUES(?, ?)", p.ID, r)
	}
}

func (g *testGame) do(method, path string, who int, body any) (int, map[string]any) {
	g.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	if who >= 0 {
		req.AddCookie(&http.Cookie{Name: playerCookie, Value: g.players[who].Token})
	} else {
		req.AddCookie(&http.Cookie{Name: adminCookie, Value: g.admin})
	}
	rec := httptest.NewRecorder()
	g.mux.ServeHTTP(rec, req)
	out := map[string]any{}
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (g *testGame) mustOK(method, path string, who int, body any) map[string]any {
	g.t.Helper()
	code, out := g.do(method, path, who, body)
	if code != http.StatusOK {
		g.t.Fatalf("%s %s: %d %v", method, path, code, out)
	}
	return out
}

const admin = -1

func TestLockStartsActOneWithStory(t *testing.T) {
	g := newTestGame(t)
	ev, _ := loadEvent(g.app.db, g.eventID)
	if ev.Phase != "game" || ev.Act != 1 || ev.ActStartedAt == 0 {
		t.Fatalf("event after lock: %+v", ev)
	}
	var missions, beats int
	g.app.db.QueryRow("SELECT COUNT(*) FROM missions WHERE event_id = ?", g.eventID).Scan(&missions)
	g.app.db.QueryRow("SELECT COUNT(*) FROM story_beats WHERE event_id = ?", g.eventID).Scan(&beats)
	cfg := loadExampleConfig(t)
	if missions != len(cfg.Missions) || beats != len(cfg.Beats) {
		t.Fatalf("seeded %d missions, %d beats", missions, beats)
	}
	// The opening HQ post fires on the next scheduler tick.
	g.app.storyTick(true)
	var hq int
	g.app.db.QueryRow("SELECT COUNT(*) FROM messages WHERE event_id = ? AND signature = 'hq'", g.eventID).Scan(&hq)
	if hq != 1 {
		t.Fatalf("hq posts after first tick: %d", hq)
	}
	// Only act 1 missions are visible.
	out := g.mustOK("GET", "/api/missions", 0, nil)
	for _, m := range out["missions"].([]any) {
		if m.(map[string]any)["act"].(float64) != 1 {
			t.Fatalf("mission of a later act visible: %v", m)
		}
	}
}

func TestHackerAnalystCounterintel(t *testing.T) {
	g := newTestGame(t)
	g.setRoles(0, RoleHacker, RoleAnalyst)      // north
	g.setRoles(3, RoleCounterintel, RoleForger) // south
	g.setRoles(4, RoleBodyguard, RoleMedic)     // south
	angels := g.players[3].FactionID

	g.app.moveMoney(g.eventID, "bank", 0, "wallet", g.players[0].ID, 10, "test") // 5 start + 10 = hack 4 + 2 × analysis 3
	path := fmt.Sprintf("/api/faction/%d/messages", angels)
	if code, _ := g.do("GET", path, 0, nil); code != http.StatusForbidden {
		t.Fatalf("channel readable before hack: %d", code)
	}
	g.mustOK("POST", "/api/hack", 0, map[string]any{"factionId": angels})
	g.mustOK("GET", path, 0, nil)
	if code, _ := g.do("POST", path, 0, map[string]any{"body": "hi"}); code != http.StatusForbidden {
		t.Fatalf("hacker could write: %d", code)
	}

	// Analyst learns the real name; a protected target is blocked.
	out := g.mustOK("POST", "/api/analyze", 0, map[string]any{"agentName": g.players[5].AgentName})
	if out["realName"] != g.players[5].RealName {
		t.Fatalf("analyze: %v", out)
	}
	g.mustOK("POST", "/api/protect", 4, map[string]any{"playerId": g.players[5].ID})
	out = g.mustOK("POST", "/api/analyze", 0, map[string]any{"agentName": g.players[5].AgentName})
	if out["blocked"] != true {
		t.Fatalf("protected analyze: %v", out)
	}

	// Counterintelligence of the angels sees the hack and both analyses; reveal costs money.
	ab := g.mustOK("GET", "/api/abilities", 3, nil)
	alerts := ab["counterintel"].(map[string]any)["alerts"].([]any)
	if len(alerts) != 3 {
		t.Fatalf("alerts: %v", alerts)
	}
	useID := alerts[0].(map[string]any)["id"]
	out = g.mustOK("POST", "/api/counterintel/reveal", 3, map[string]any{"useId": useID})
	if out["realName"] != g.players[0].RealName {
		t.Fatalf("reveal: %v", out)
	}
	g.reload()
	if w := g.players[0].Wallet; w != 15-hackPrice-2*analyzePrice {
		t.Fatalf("hacker wallet %d", w)
	}
}

func TestBodyguardTakesPoisonAndMedicCures(t *testing.T) {
	g := newTestGame(t)
	g.setRoles(1, RoleAssassin, RoleGossip)
	g.setRoles(4, RoleBodyguard, RoleGossip)
	g.setRoles(5, RoleMedic, RoleGossip)
	g.app.db.Exec("UPDATE players SET chief = 0 WHERE id IN (?, ?, ?)", g.players[4].ID, g.players[5].ID, g.players[7].ID)
	g.reload()
	victim := 7

	g.mustOK("POST", "/api/admin/events/"+fmt.Sprint(g.eventID)+"/stickers", admin, map[string]any{"count": 2})
	var codes []string
	rows, _ := g.app.db.Query("SELECT code FROM stickers WHERE event_id = ?", g.eventID)
	for rows.Next() {
		var c string
		rows.Scan(&c)
		codes = append(codes, c)
	}
	rows.Close()
	for _, c := range codes {
		g.mustOK("POST", "/api/scan", 1, map[string]any{"code": c})
	}

	g.mustOK("POST", "/api/protect", 4, map[string]any{"playerId": g.players[victim].ID})
	out := g.mustOK("POST", "/api/sticker/resolve", victim, map[string]any{"code": codes[0], "onMe": true})
	if out["state"] != "guarded" {
		t.Fatalf("first sticker: %v", out)
	}
	g.reload()
	if g.players[victim].Paralyzed() || !g.players[4].Paralyzed() {
		t.Fatal("the bodyguard should be paralyzed instead of the victim")
	}
	out = g.mustOK("POST", "/api/sticker/resolve", victim, map[string]any{"code": codes[1], "onMe": true})
	if out["state"] != "paralyzed" {
		t.Fatalf("second sticker: %v", out)
	}

	out = g.mustOK("POST", "/api/heal", 5, map[string]any{"playerId": g.players[victim].ID})
	if out["healed"] != true {
		t.Fatalf("heal: %v", out)
	}
	g.reload()
	if g.players[victim].Paralyzed() {
		t.Fatal("still paralyzed after cure")
	}
	if code, out := g.do("POST", "/api/heal", 5, map[string]any{"playerId": g.players[4].ID}); code != http.StatusConflict {
		t.Fatalf("second cure within cooldown: %d %v", code, out)
	}

	g.app.checkTriggers(mustEvent(t, g))
	var fired int
	g.app.db.QueryRow("SELECT COUNT(*) FROM triggers_fired WHERE event_id = ? AND key = 'first_hit'", g.eventID).Scan(&fired)
	if fired != 1 {
		t.Fatal("first_hit trigger did not fire")
	}
}

func mustEvent(t *testing.T, g *testGame) *Event {
	ev, err := loadEvent(g.app.db, g.eventID)
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

func TestForgerAndIdentity(t *testing.T) {
	g := newTestGame(t)
	g.setRoles(2, RoleForger, RoleGossip)
	out := g.mustOK("POST", "/api/scan", 0, map[string]any{"code": "A" + g.players[4].AgentCode})
	if out["kind"] != "identity" || out["agentName"] != g.players[4].AgentName {
		t.Fatalf("identity scan: %v", out)
	}
	mafia := g.players[6].FactionID
	forged := g.mustOK("POST", "/api/forge", 2, map[string]any{"agentName": "Falešná Kobra", "factionId": mafia})
	out = g.mustOK("POST", "/api/scan", 0, map[string]any{"code": "https://x/q/" + forged["code"].(string)})
	if out["kind"] != "identity" || out["agentName"] != "Falešná Kobra" || out["factionId"].(float64) != float64(mafia) {
		t.Fatalf("forged scan: %v", out)
	}
}

func TestGossipSignsForeignFaction(t *testing.T) {
	g := newTestGame(t)
	g.setRoles(0, RoleGossip, RoleMedic)
	g.setRoles(1, RoleMedic, RoleHacker)
	mafia := g.players[6].FactionID
	msg := map[string]any{"body": "Mafie přiznává daňové úniky", "signature": "faction", "factionId": mafia, "delay": 0}
	if code, _ := g.do("POST", "/api/public", 1, msg); code != http.StatusForbidden {
		t.Fatalf("non-gossip signed a foreign faction: %d", code)
	}
	g.mustOK("POST", "/api/public", 0, msg)
}

func TestMissionsCodeExclusiveManualMole(t *testing.T) {
	g := newTestGame(t)
	ev := mustEvent(t, g)
	g.mustOK("POST", fmt.Sprintf("/api/admin/events/%d/act", ev.ID), admin, map[string]any{"act": 2})

	var fragID int64
	var fragCode string
	g.app.db.QueryRow("SELECT id, code FROM missions WHERE event_id = ? AND tag = 'fragment' ORDER BY id LIMIT 1", ev.ID).Scan(&fragID, &fragCode)
	north := g.players[0].FactionID
	var before int64
	g.app.db.QueryRow("SELECT treasury FROM factions WHERE id = ?", north).Scan(&before)

	out := g.mustOK("POST", "/api/scan", 0, map[string]any{"code": fragCode})
	if out["kind"] != "mission" || out["state"] != "done" {
		t.Fatalf("fragment scan: %v", out)
	}
	var after int64
	g.app.db.QueryRow("SELECT treasury FROM factions WHERE id = ?", north).Scan(&after)
	if after != before+6 {
		t.Fatalf("treasury %d -> %d", before, after)
	}
	if code, out := g.do("POST", fmt.Sprintf("/api/missions/%d/claim", fragID), 3, map[string]any{"answer": fragCode}); code != http.StatusConflict || out["error"] != "mission_taken" {
		t.Fatalf("exclusive fragment claimed twice: %d %v", code, out)
	}

	// Manual mission: pending until HQ approves.
	var manualID int64
	g.app.db.QueryRow("SELECT id FROM missions WHERE event_id = ? AND kind = 'manual' AND act = 2 ORDER BY id LIMIT 1", ev.ID).Scan(&manualID)
	out = g.mustOK("POST", fmt.Sprintf("/api/missions/%d/claim", manualID), 4, map[string]any{"answer": "Mafie: Hráč 6"})
	if out["status"] != "pending" {
		t.Fatalf("manual claim: %v", out)
	}
	var claimID int64
	g.app.db.QueryRow("SELECT id FROM mission_claims WHERE mission_id = ?", manualID).Scan(&claimID)
	g.mustOK("POST", fmt.Sprintf("/api/admin/claims/%d", claimID), admin, map[string]any{"approve": true})
	if code, _ := g.do("POST", fmt.Sprintf("/api/missions/%d/claim", manualID), 5, map[string]any{"answer": "again"}); code != http.StatusConflict {
		t.Fatalf("same team claimed twice: %d", code)
	}

	// Mole: plant a mafia double agent into the angels; an angel names him.
	mole := g.players[7]
	g.app.db.Exec("UPDATE players SET shown_faction_id = ? WHERE id = ?", g.players[3].FactionID, mole.ID)
	var moleID int64
	g.app.db.QueryRow("SELECT id FROM missions WHERE event_id = ? AND kind = 'mole'", ev.ID).Scan(&moleID)
	out = g.mustOK("POST", fmt.Sprintf("/api/missions/%d/claim", moleID), 3, map[string]any{"answer": g.players[0].AgentName})
	if out["status"] != "rejected" {
		t.Fatalf("wrong mole: %v", out)
	}
	if code, _ := g.do("POST", fmt.Sprintf("/api/missions/%d/claim", moleID), 3, map[string]any{"answer": mole.AgentName}); code != http.StatusConflict {
		t.Fatal("mole retry should wait")
	}
	g.app.db.Exec("UPDATE mission_claims SET created_at = created_at - 3600 WHERE mission_id = ?", moleID)
	out = g.mustOK("POST", fmt.Sprintf("/api/missions/%d/claim", moleID), 3, map[string]any{"answer": mole.AgentName})
	if out["status"] != "done" {
		t.Fatalf("right mole: %v", out)
	}

	// End of game: north holds the only fragment and gets the bonus.
	g.app.db.QueryRow("SELECT treasury FROM factions WHERE id = ?", north).Scan(&before)
	g.mustOK("POST", fmt.Sprintf("/api/admin/events/%d/phase", ev.ID), admin, map[string]any{"phase": "ended"})
	g.app.db.QueryRow("SELECT treasury FROM factions WHERE id = ?", north).Scan(&after)
	if after != before+fragmentBonus {
		t.Fatalf("end bonus: %d -> %d", before, after)
	}
}

func TestSleeperWakesInActThree(t *testing.T) {
	g := newTestGame(t)
	g.setRoles(8, RoleSleeper, RoleMedic)
	g.mustOK("POST", fmt.Sprintf("/api/admin/events/%d/act", g.eventID), admin, map[string]any{"act": 3})
	roles, _ := loadRoles(g.app.db, g.players[8].ID)
	if len(roles) != 3 {
		t.Fatalf("roles after waking: %v", roles)
	}
	for _, r := range roles {
		if r.Role == RoleSleeper && r.Cover == "" {
			t.Fatal("sleeper role does not show the awakened ability")
		}
	}
}

func TestDashboard(t *testing.T) {
	g := newTestGame(t)
	g.mustOK("POST", "/api/money/transfer", 0, map[string]any{"to": g.players[1].AgentName, "amount": 2})
	out := g.mustOK("GET", fmt.Sprintf("/api/admin/events/%d/dashboard", g.eventID), admin, nil)
	k := out["kpis"].(map[string]any)
	// 9 players × 5 start + 3 treasuries × 45 = 180 ducats in circulation.
	if k["supply"].(float64) != 180 || k["minted"].(float64) != 180 || k["transfers"].(float64) != 2 {
		t.Fatalf("kpis: %v", k)
	}
	if len(out["timeline"].([]any)) == 0 || len(out["factions"].([]any)) != 4 {
		t.Fatalf("timeline/factions: %v", out)
	}
}
