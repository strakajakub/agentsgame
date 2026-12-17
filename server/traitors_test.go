package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func newTraitorGame(t *testing.T, n, traitors int) *testGame {
	t.Helper()
	g := newTraitorSetup(t, n)
	body := map[string]any{}
	if traitors > 0 {
		body["traitors"] = traitors
	}
	g.mustOK("POST", fmt.Sprintf("/api/admin/events/%d/traitors/start", g.eventID), admin, body)
	g.reload()
	return g
}

// newTraitorSetup creates a traitors event with n registered players, not started yet.
func newTraitorSetup(t *testing.T, n int) *testGame {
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
	g.eventID, err = createEvent(db, &GameConfig{Name: "Zrádci", Mode: ModeTraitors})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for i := range n {
		names = append(names, fmt.Sprintf("Hráč %02d", i))
	}
	if err := addPlayers(db, g.eventID, names); err != nil {
		t.Fatal(err)
	}
	g.reload()
	return g
}

// bySide returns indexes of living players of a side.
func (g *testGame) bySide(side string) []int {
	g.reload()
	var out []int
	for i, p := range g.players {
		if p.Side == side && p.Alive() {
			out = append(out, i)
		}
	}
	return out
}

func (g *testGame) living() []int {
	return append(g.bySide(SideTraitor), g.bySide(SideFaithful)...)
}

func (g *testGame) next() string {
	g.t.Helper()
	out := g.mustOK("POST", fmt.Sprintf("/api/admin/events/%d/traitors/next", g.eventID), admin, nil)
	return out["phase"].(string)
}

func (g *testGame) phase() (int, string) {
	st := g.app.trState(g.eventID)
	return st.Round, st.Phase
}

// pollID returns the id of the open poll of a kind as seen by a player (0 = not visible).
func (g *testGame) pollID(who int, kind string) int64 {
	g.t.Helper()
	out := g.mustOK("GET", "/api/t/polls", who, nil)
	for _, x := range out["polls"].([]any) {
		p := x.(map[string]any)
		if p["kind"] == kind {
			return int64(p["id"].(float64))
		}
	}
	return 0
}

// vote casts a vote of player who for player target in the open poll of a kind.
func (g *testGame) vote(who int, kind string, target int) int {
	g.t.Helper()
	var id int64
	g.app.db.QueryRow("SELECT id FROM tr_polls WHERE event_id = ? AND kind = ? AND status = 'open'", g.eventID, kind).Scan(&id)
	if id == 0 {
		g.t.Fatalf("no open poll %s", kind)
	}
	key := fmt.Sprint(g.players[target].ID)
	if pollTargetType(kind) == "agent" {
		key = g.players[target].AgentCode
	}
	code, _ := g.do("POST", fmt.Sprintf("/api/t/polls/%d/vote", id), who, map[string]any{"key": key})
	return code
}

func (g *testGame) allVote(kind string, voters []int, target int) {
	g.t.Helper()
	for _, v := range voters {
		if v == target && kind == PollTrial {
			continue
		}
		if code := g.vote(v, kind, target); code != 200 {
			g.t.Fatalf("vote %s by %d: %d", kind, v, code)
		}
	}
}

func (g *testGame) hqPosts() []string {
	rows, _ := g.app.db.Query("SELECT body FROM messages WHERE event_id = ? AND channel = 'public' AND signature = 'hq' ORDER BY id", g.eventID)
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		rows.Scan(&s)
		out = append(out, s)
	}
	return out
}

// lastPost returns the latest HQ post that contains a marker (an emoji of the announcement kind).
func (g *testGame) lastPost(marker string) string {
	p := g.hqPosts()
	for i := len(p) - 1; i >= 0; i-- {
		if strings.Contains(p[i], marker) {
			return p[i]
		}
	}
	return ""
}

func (g *testGame) scanCode(who int, kind string) (int, map[string]any) {
	var code string
	g.app.db.QueryRow("SELECT code FROM tr_codes WHERE event_id = ? AND kind = ?", g.eventID, kind).Scan(&code)
	return g.do("POST", "/api/scan", who, map[string]any{"code": code})
}

func (g *testGame) dead(i int) bool {
	g.reload()
	return !g.players[i].Alive()
}

// ---- Task 1 --------------------------------------------------------------------------------

func TestTraitorsStart(t *testing.T) {
	allAbilities(t)
	g := newTraitorGame(t, 20, 0)
	if n := len(g.bySide(SideTraitor)); n != 3 {
		t.Fatalf("traitors = %d, want 3", n)
	}
	if n := len(g.bySide(SideFaithful)); n != 17 {
		t.Fatalf("faithful = %d, want 17", n)
	}
	for _, role := range []string{RoleAssassin, RoleSeducer, RoleMedic} {
		var n int
		g.app.db.QueryRow(`SELECT COUNT(DISTINCT pr.player_id) FROM player_roles pr JOIN players p ON p.id = pr.player_id
			WHERE p.event_id = ? AND pr.role = ?`, g.eventID, role).Scan(&n)
		if n != 3 {
			t.Fatalf("%s = %d, want 3", role, n)
		}
	}
	var multi int
	g.app.db.QueryRow(`SELECT COUNT(*) FROM (SELECT player_id FROM player_roles pr JOIN players p ON p.id = pr.player_id
		WHERE p.event_id = ? GROUP BY player_id HAVING COUNT(*) > 1)`, g.eventID).Scan(&multi)
	if multi != 0 {
		t.Fatalf("%d players hold two abilities", multi)
	}
	if r, ph := g.phase(); r != 1 || ph != PhaseTask {
		t.Fatalf("state = %d/%s", r, ph)
	}
	var codes int
	g.app.db.QueryRow("SELECT COUNT(*) FROM tr_codes WHERE event_id = ?", g.eventID).Scan(&codes)
	if codes != 4 {
		t.Fatalf("codes = %d", codes)
	}
	if code, _ := g.do("POST", fmt.Sprintf("/api/admin/events/%d/traitors/start", g.eventID), admin, nil); code != http.StatusConflict {
		t.Fatalf("second start = %d", code)
	}
	tr := g.bySide(SideTraitor)[0]
	me := g.mustOK("GET", "/api/me", tr, nil)["me"].(map[string]any)
	if me["side"] != SideTraitor || len(me["fellows"].([]any)) != 2 {
		t.Fatalf("traitor me = %v", me)
	}
	me = g.mustOK("GET", "/api/me", g.bySide(SideFaithful)[0], nil)["me"].(map[string]any)
	if me["side"] != SideFaithful || me["fellows"] != nil {
		t.Fatalf("faithful me = %v", me)
	}

	if n := len(newTraitorGame(t, 24, 0).bySide(SideTraitor)); n != 4 {
		t.Fatalf("24 players: traitors = %d", n)
	}
	if n := len(newTraitorGame(t, 20, 2).bySide(SideTraitor)); n != 2 {
		t.Fatalf("override: traitors = %d", n)
	}
}

// ---- Task 2 --------------------------------------------------------------------------------

// toTrial moves a fresh game to the first trial without anybody scanning.
func (g *testGame) toPhase(want string) {
	g.t.Helper()
	for range 8 {
		if _, ph := g.phase(); ph == want {
			return
		}
		g.next()
	}
	g.t.Fatalf("phase %s not reached", want)
}

func TestPollPluralityAndRevote(t *testing.T) {
	g := newTraitorGame(t, 12, 3)
	g.toPhase(PhaseTrial)
	f := g.bySide(SideFaithful)
	g.vote(f[0], PollTrial, f[1])
	g.vote(f[0], PollTrial, f[2]) // re-vote overwrites
	g.vote(f[1], PollTrial, f[2])
	g.vote(f[3], PollTrial, f[1])
	g.next()
	if !g.dead(f[2]) || g.dead(f[1]) {
		t.Fatal("plurality winner should be executed")
	}
}

func TestPollIgnoresDeadAndParalyzedVoters(t *testing.T) {
	g := newTraitorGame(t, 12, 3)
	g.toPhase(PhaseTrial)
	f := g.bySide(SideFaithful)
	g.vote(f[0], PollTrial, f[5])
	g.vote(f[1], PollTrial, f[5])
	g.vote(f[2], PollTrial, f[6])
	// Both voters for f[5] drop out before the poll closes.
	g.app.db.Exec("UPDATE players SET paralyzed_until = ? WHERE id = ?", now()+600, g.players[f[0]].ID)
	g.app.db.Exec("UPDATE players SET dead_at = ?, death_kind = 'murdered' WHERE id = ?", now(), g.players[f[1]].ID)
	if code := g.vote(f[0], PollTrial, f[6]); code != http.StatusLocked {
		t.Fatalf("paralyzed vote = %d", code)
	}
	g.next()
	if !g.dead(f[6]) || g.dead(f[5]) {
		t.Fatal("votes of dead and paralyzed voters must not count")
	}
}

func TestPollZeroVotes(t *testing.T) {
	g := newTraitorGame(t, 12, 3)
	g.toPhase(PhaseTrial)
	if ph := g.next(); ph != PhaseNight {
		t.Fatalf("phase = %s", ph)
	}
	if n := len(g.living()); n != 12 {
		t.Fatalf("nobody should die without votes, living = %d", n)
	}
	g.next() // night without votes: nobody is murdered
	if n := len(g.living()); n != 12 {
		t.Fatalf("living = %d", n)
	}
}

func TestTraitorPollHiddenFromFaithful(t *testing.T) {
	g := newTraitorGame(t, 12, 3)
	g.toPhase(PhaseNight)
	f, tr := g.bySide(SideFaithful), g.bySide(SideTraitor)
	if g.pollID(f[0], PollMurder) != 0 {
		t.Fatal("faithful sees the murder poll")
	}
	if g.pollID(tr[0], PollMurder) == 0 {
		t.Fatal("traitor does not see the murder poll")
	}
	// A hidden poll must answer exactly like a missing one (no oracle for guessing ids).
	if code := g.vote(f[0], PollMurder, f[1]); code != http.StatusConflict {
		t.Fatalf("faithful murder vote = %d", code)
	}
	if code, _ := g.do("POST", "/api/t/polls/99999/vote", f[0], map[string]any{"key": "1"}); code != http.StatusConflict {
		t.Fatalf("missing poll = %d", code)
	}
	if code := g.vote(tr[0], PollMurder, tr[1]); code != http.StatusBadRequest {
		t.Fatalf("traitors cannot murder a traitor: %d", code)
	}
}

// ---- Task 3 --------------------------------------------------------------------------------

func TestTrialExecutesAndRevealsSide(t *testing.T) {
	g := newTraitorGame(t, 12, 3)
	g.toPhase(PhaseTrial)
	tr := g.bySide(SideTraitor)[0]
	g.allVote(PollTrial, g.bySide(SideFaithful), tr)
	g.next()
	if !g.dead(tr) {
		t.Fatal("traitor not executed")
	}
	post := strings.Join(g.hqPosts(), "\n")
	p := g.players[tr]
	if !strings.Contains(post, p.RealName) || !strings.Contains(post, p.AgentName) || !strings.Contains(post, "zrádce") {
		t.Fatalf("execution post missing identity or side: %s", post)
	}
	st := g.mustOK("GET", "/api/t/state", g.bySide(SideFaithful)[0], nil)
	d := st["dead"].([]any)[0].(map[string]any)
	if d["side"] != SideTraitor || d["agentName"] != p.AgentName {
		t.Fatalf("dead entry = %v", d)
	}
}

func TestTrialTieRunoffThenRandom(t *testing.T) {
	g := newTraitorGame(t, 12, 3)
	g.toPhase(PhaseTrial)
	f := g.bySide(SideFaithful)
	g.vote(f[0], PollTrial, f[1])
	g.vote(f[2], PollTrial, f[3])
	if ph := g.next(); ph != PhaseTrial {
		t.Fatalf("tie should stay in trial, got %s", ph)
	}
	if len(g.living()) != 12 {
		t.Fatal("nobody dies on a tie")
	}
	// The runoff offers only the tied players.
	if code := g.vote(f[4], PollTrial, f[5]); code != http.StatusBadRequest {
		t.Fatalf("vote outside runoff candidates = %d", code)
	}
	g.vote(f[0], PollTrial, f[1])
	g.vote(f[2], PollTrial, f[3])
	if ph := g.next(); ph != PhaseNight {
		t.Fatalf("second tie resolves by lot, got %s", ph)
	}
	if g.dead(f[1]) == g.dead(f[3]) {
		t.Fatal("exactly one of the tied players must be executed")
	}
}

func TestNightMurderAndLeak(t *testing.T) {
	g := newTraitorGame(t, 12, 3)
	g.toPhase(PhaseNight)
	tr, f := g.bySide(SideTraitor), g.bySide(SideFaithful)
	g.allVote(PollMurder, tr, f[0])
	g.next()
	if !g.dead(f[0]) {
		t.Fatal("victim alive")
	}
	if r, ph := g.phase(); r != 2 || ph != PhaseTask {
		t.Fatalf("state = %d/%s", r, ph)
	}
	var leaked []int64
	rows, _ := g.app.db.Query("SELECT player_id FROM tr_leaks WHERE event_id = ?", g.eventID)
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		leaked = append(leaked, id)
	}
	rows.Close()
	if len(leaked) != 1 {
		t.Fatalf("leaks = %v", leaked)
	}
	lp, _ := loadPlayer(g.app.db, "id = ?", leaked[0])
	if lp.Side != SideTraitor || !strings.Contains(strings.Join(g.hqPosts(), "\n"), lp.AgentName) {
		t.Fatal("leak must publish a traitor's agent name")
	}
}

func TestAdvanceTalliesEachPollOnce(t *testing.T) {
	g := newTraitorGame(t, 12, 3)
	g.toPhase(PhaseTrial)
	f := g.bySide(SideFaithful)
	g.allVote(PollTrial, f[1:], f[0])
	g.next()
	g.next()
	var open, executed int
	g.app.db.QueryRow("SELECT COUNT(*) FROM tr_polls WHERE event_id = ? AND status = 'open'", g.eventID).Scan(&open)
	g.app.db.QueryRow("SELECT COUNT(*) FROM players WHERE event_id = ? AND death_kind = 'executed'", g.eventID).Scan(&executed)
	if open != 0 || executed != 1 {
		t.Fatalf("open polls = %d, executed = %d", open, executed)
	}
	if r, ph := g.phase(); r != 2 || ph != PhaseTask {
		t.Fatalf("state = %d/%s", r, ph)
	}
}

func TestEndConditions(t *testing.T) {
	// All traitors executed: the faithful win at once.
	g := newTraitorGame(t, 12, 1)
	g.toPhase(PhaseTrial)
	g.allVote(PollTrial, g.bySide(SideFaithful), g.bySide(SideTraitor)[0])
	if ph := g.next(); ph != PhaseEnded {
		t.Fatalf("phase = %s", ph)
	}
	if w := g.app.trState(g.eventID).Winner; w != SideFaithful {
		t.Fatalf("winner = %s", w)
	}
	if ev := mustEvent(t, g); ev.Phase != "ended" {
		t.Fatalf("event phase = %s", ev.Phase)
	}

	// Traitors reach parity.
	g = newTraitorGame(t, 5, 2)
	g.toPhase(PhaseNight)
	g.allVote(PollMurder, g.bySide(SideTraitor), g.bySide(SideFaithful)[0])
	if ph := g.next(); ph != PhaseEnded || g.app.trState(g.eventID).Winner != SideTraitor {
		t.Fatalf("parity: phase %s winner %s", ph, g.app.trState(g.eventID).Winner)
	}

	// A traitor survives the fifth trial.
	g = newTraitorGame(t, 30, 1)
	for range 40 {
		if _, ph := g.phase(); ph == PhaseEnded {
			break
		}
		g.next()
	}
	st := g.app.trState(g.eventID)
	if st.Phase != PhaseEnded || st.Winner != SideTraitor || st.Round != 5 {
		t.Fatalf("final state = %+v", st)
	}
}

// ---- Task 4 --------------------------------------------------------------------------------

func TestChainSuccessRevealsTruth(t *testing.T) {
	g := newTraitorGame(t, 12, 3) // 9 faithful → 3 in a row needed
	f := g.bySide(SideFaithful)
	for _, i := range f[:3] {
		if code, out := g.scanCode(i, "chain1"); code != 200 || out["kind"] != "chain" {
			t.Fatalf("scan = %d %v", code, out)
		}
	}
	// A traitor scanning afterwards cannot undo a finished chain.
	g.scanCode(g.bySide(SideTraitor)[0], "chain1")
	if ph := g.next(); ph != PhaseReward {
		t.Fatalf("phase = %s", ph)
	}
	if g.pollID(g.bySide(SideTraitor)[0], PollFake) != 0 {
		t.Fatal("no fake poll after a successful chain")
	}
	// ... but its row exists either way, so public poll ids look the same after a sabotage.
	var rows int
	g.app.db.QueryRow("SELECT COUNT(*) FROM tr_polls WHERE event_id = ? AND kind = ?", g.eventID, PollFake).Scan(&rows)
	if rows != 1 {
		t.Fatalf("fake poll rows = %d", rows)
	}
	g.allVote(PollReveal, f, f[4])
	g.next()
	p := g.players[f[4]]
	if post := g.lastPost("📜"); !strings.Contains(post, p.AgentName) || !strings.Contains(post, p.RealName) {
		t.Fatalf("truthful reveal expected, got %q", post)
	}
}

func TestChainSabotagedRevealsFakeChosenByTraitors(t *testing.T) {
	g := newTraitorGame(t, 12, 3)
	f, tr := g.bySide(SideFaithful), g.bySide(SideTraitor)
	g.scanCode(f[0], "chain1")
	g.scanCode(f[1], "chain1")
	g.scanCode(tr[0], "chain1") // breaks the run
	g.scanCode(f[2], "chain1")
	g.scanCode(f[3], "chain1")
	g.next()
	if g.pollID(f[0], PollFake) != 0 || g.pollID(tr[0], PollFake) == 0 {
		t.Fatal("fake poll must be visible to traitors only")
	}
	g.allVote(PollReveal, f, f[4])
	g.allVote(PollFake, tr, f[5])
	g.next()
	post := g.lastPost("📜")
	if !strings.Contains(post, g.players[f[4]].AgentName) || !strings.Contains(post, g.players[f[5]].RealName) {
		t.Fatalf("fake reveal expected, got %q", post)
	}
	if strings.Contains(post, g.players[f[4]].RealName) {
		t.Fatal("true identity leaked after sabotage")
	}
}

func TestChainRejectsDuplicateDeadParalyzedAndWrongPhase(t *testing.T) {
	g := newTraitorGame(t, 12, 3)
	f := g.bySide(SideFaithful)
	g.scanCode(f[0], "chain1")
	if code, _ := g.scanCode(f[0], "chain1"); code != http.StatusConflict {
		t.Fatalf("duplicate = %d", code)
	}
	g.app.db.Exec("UPDATE players SET dead_at = ? WHERE id = ?", now(), g.players[f[1]].ID)
	g.app.db.Exec("UPDATE players SET paralyzed_until = ? WHERE id = ?", now()+600, g.players[f[2]].ID)
	if code, _ := g.scanCode(f[1], "chain1"); code != http.StatusLocked {
		t.Fatalf("dead = %d", code)
	}
	if code, _ := g.scanCode(f[2], "chain1"); code != http.StatusLocked {
		t.Fatalf("paralyzed = %d", code)
	}
	if code, _ := g.scanCode(f[3], "puzzleA"); code != http.StatusConflict {
		t.Fatalf("puzzle code in a chain round = %d", code)
	}
	g.next()
	if code, _ := g.scanCode(f[3], "chain1"); code != http.StatusConflict {
		t.Fatalf("wrong phase = %d", code)
	}
	var n int
	g.app.db.QueryRow("SELECT COUNT(*) FROM tr_chain_scans WHERE event_id = ?", g.eventID).Scan(&n)
	if n != 1 {
		t.Fatalf("scans = %d", n)
	}
}

func TestChainResponseLeaksNothing(t *testing.T) {
	g := newTraitorGame(t, 12, 3)
	f, tr := g.bySide(SideFaithful), g.bySide(SideTraitor)
	var seen []string
	for _, i := range []int{f[0], tr[0], f[1], f[2], f[3]} { // the last scan completes the chain
		_, out := g.scanCode(i, "chain1")
		b, _ := json.Marshal(out)
		seen = append(seen, string(b))
	}
	for _, s := range seen {
		if s != seen[0] {
			t.Fatalf("scan answers differ: %v", seen)
		}
	}
	st := g.mustOK("GET", "/api/t/state", f[0], nil)["task"].(map[string]any)
	if _, ok := st["chain"]; ok {
		t.Fatal("faithful sees the chain status")
	}
	st = g.mustOK("GET", "/api/t/state", tr[0], nil)["task"].(map[string]any)
	if st["chain"].(map[string]any)["ok"] != true {
		t.Fatalf("traitor should see the chain status: %v", st)
	}
}

func TestPuzzleRewards(t *testing.T) {
	mixedTasks(t)
	g := newTraitorGame(t, 12, 3)
	g.toPhase(PhaseNight)
	g.next() // round 2 task
	f, tr := g.bySide(SideFaithful), g.bySide(SideTraitor)
	g.scanCode(f[0], "puzzleA")
	g.scanCode(f[1], "puzzleB")
	if ph := g.next(); ph != PhaseReward {
		t.Fatalf("phase = %s", ph)
	}
	g.allVote(PollRevealTrue, f, tr[0])
	g.allVote(PollImmunity, f, f[2])
	g.next()
	posts := strings.Join(g.hqPosts(), "\n")
	if !strings.Contains(posts, g.players[tr[0]].RealName) {
		t.Fatal("puzzle A must reveal the true identity")
	}
	g.toPhase(PhaseNight)
	g.allVote(PollMurder, g.bySide(SideTraitor), f[2])
	g.next()
	if g.dead(f[2]) {
		t.Fatal("immune agent was murdered")
	}
	// Nothing solved → no reward phase.
	g = newTraitorGame(t, 12, 3)
	g.toPhase(PhaseNight)
	g.next()
	if ph := g.next(); ph != PhaseOracle {
		t.Fatalf("round 2 without puzzles should go to the oracle, got %s", ph)
	}
}

func TestOracleTruthful(t *testing.T) {
	g := newTraitorGame(t, 12, 3)
	g.toPhase(PhaseOracle)
	if r, _ := g.phase(); r != 2 {
		t.Fatalf("first oracle in round %d", r)
	}
	tr := g.bySide(SideTraitor)[0]
	g.allVote(PollOracle, g.bySide(SideFaithful), tr)
	g.next()
	if post := g.lastPost("🔮 Orákulum:"); !strings.Contains(post, g.players[tr].AgentName) || !strings.Contains(post, "ZRÁDCE") {
		t.Fatalf("oracle post = %q", post)
	}
	if strings.Contains(g.lastPost("🔮 Orákulum:"), g.players[tr].RealName) {
		t.Fatal("oracle must not name the player")
	}
}

func TestToastsQuorumGivesSecondOracle(t *testing.T) {
	mixedTasks(t)
	g := newTraitorGame(t, 30, 1)
	for {
		if r, ph := g.phase(); r == 4 && ph == PhaseTask {
			break
		}
		g.next()
	}
	l := g.living()
	toast := func(a, b int) int {
		code, _ := g.do("POST", "/api/t/toast", a, map[string]any{"playerId": g.players[b].ID})
		return code
	}
	for i := range l { // everybody toasts with the next three in a ring
		for d := 1; d <= 3; d++ {
			j := l[(i+d)%len(l)]
			if toast(l[i], j) != 200 || toast(j, l[i]) != 200 {
				t.Fatal("toast failed")
			}
		}
	}
	st := g.mustOK("GET", "/api/t/state", l[0], nil)["task"].(map[string]any)
	if st["mine"].(float64) < 3 || st["percent"].(float64) != 100 {
		t.Fatalf("toast status = %v", st)
	}
	if ph := g.next(); ph != PhaseOracle {
		t.Fatalf("phase = %s", ph)
	}
	before := len(g.hqPosts())
	f := g.bySide(SideFaithful)
	g.vote(f[0], PollOracle, f[1])
	g.vote(f[2], PollOracle, f[1])
	g.vote(f[3], PollOracle, f[4])
	g.next()
	answers := 0
	for _, p := range g.hqPosts()[before:] {
		if strings.Contains(p, "Orákulum:") {
			answers++
		}
	}
	if answers != 2 {
		t.Fatalf("oracle answers = %d, want 2", answers)
	}
}

// ---- Task 5 --------------------------------------------------------------------------------

func (g *testGame) withRole(role string) int {
	for i, p := range g.players {
		if hasRole(g.app.playerRoles(p), role) {
			return i
		}
	}
	g.t.Fatalf("nobody has %s", role)
	return -1
}

func TestTraitorsAbilitiesNoMoney(t *testing.T) {
	allAbilities(t)
	g := newTraitorGame(t, 12, 3)
	g.mustOK("POST", fmt.Sprintf("/api/admin/events/%d/stickers", g.eventID), admin, map[string]any{"count": 3})
	var codes []string
	rows, _ := g.app.db.Query("SELECT code FROM stickers WHERE event_id = ?", g.eventID)
	for rows.Next() {
		var c string
		rows.Scan(&c)
		codes = append(codes, c)
	}
	rows.Close()
	a := g.withRole(RoleAssassin)
	g.mustOK("POST", "/api/scan", a, map[string]any{"code": codes[0]})
	g.mustOK("POST", "/api/scan", a, map[string]any{"code": codes[1]})
	if code, out := g.do("POST", "/api/scan", a, map[string]any{"code": codes[2]}); code != http.StatusConflict || out["error"] != "no_stickers" {
		t.Fatalf("third sticker = %d %v", code, out)
	}
	victim := (a + 1) % 12
	out := g.mustOK("POST", "/api/sticker/resolve", victim, map[string]any{"code": codes[0], "onMe": true})
	if out["state"] != "paralyzed" {
		t.Fatalf("resolve = %v", out)
	}
	g.reload()
	if d := g.players[victim].ParalyzedUntil - now(); d < 19*60 || d > 20*60 {
		t.Fatalf("paralysis = %d s", d)
	}
	if code, _ := g.do("POST", "/api/accuse", a, map[string]any{"playerId": g.players[victim].ID}); code != http.StatusNotFound {
		t.Fatalf("accuse = %d", code)
	}
	m := g.withRole(RoleMedic)
	if m == victim {
		t.Skip("medic drawn as victim")
	}
	if out := g.mustOK("POST", "/api/heal", m, map[string]any{"playerId": g.players[victim].ID}); out["healed"] != true {
		t.Fatalf("heal = %v", out)
	}
	var ledger int
	g.app.db.QueryRow("SELECT COUNT(*) FROM ledger WHERE event_id = ?", g.eventID).Scan(&ledger)
	if ledger != 0 {
		t.Fatalf("ledger rows = %d", ledger)
	}
	_, id := g.do("POST", "/api/scan", m, map[string]any{"code": "A" + g.players[victim].AgentCode})
	if id["kind"] != "unknown" {
		t.Fatalf("identity card must not exist: %v", id)
	}
}

func TestMedicShieldOnce(t *testing.T) {
	allAbilities(t)
	g := newTraitorGame(t, 12, 3)
	m := g.withRole(RoleMedic)
	f := g.bySide(SideFaithful)
	target := f[0]
	if target == m {
		target = f[1]
	}
	g.mustOK("POST", "/api/t/shield", m, map[string]any{"playerId": g.players[target].ID})
	if code, _ := g.do("POST", "/api/t/shield", m, map[string]any{"playerId": g.players[target].ID}); code != http.StatusConflict {
		t.Fatalf("second shield = %d", code)
	}
	g.toPhase(PhaseNight)
	g.allVote(PollMurder, g.bySide(SideTraitor), target)
	g.next()
	if g.dead(target) {
		t.Fatal("shielded player was murdered")
	}
}

func TestDeadAndParalyzedAreReadOnly(t *testing.T) {
	g := newTraitorGame(t, 12, 3)
	f := g.bySide(SideFaithful)
	g.app.db.Exec("UPDATE players SET dead_at = ?, death_kind = 'executed' WHERE id = ?", now(), g.players[f[0]].ID)
	post := map[string]any{"body": "ahoj", "signature": "agent", "delay": 0}
	if code, _ := g.do("POST", "/api/public", f[0], post); code != http.StatusLocked {
		t.Fatalf("dead post = %d", code)
	}
	if code, _ := g.do("POST", "/api/t/dm/"+g.players[f[1]].AgentCode, f[0], map[string]any{"body": "x"}); code != http.StatusLocked {
		t.Fatalf("dead dm = %d", code)
	}
	if code, _ := g.do("GET", "/api/public", f[0], nil); code != 200 {
		t.Fatalf("dead read = %d", code)
	}
	g.mustOK("POST", "/api/public", f[1], post)
	post["signature"] = "faction"
	if code, _ := g.do("POST", "/api/public", f[1], post); code != http.StatusBadRequest {
		t.Fatalf("faction signature = %d", code)
	}
}

func TestDMByAgentKey(t *testing.T) {
	g := newTraitorGame(t, 12, 3)
	a, b, c := 0, 1, 2
	g.mustOK("POST", "/api/t/dm/"+g.players[b].AgentCode, a, map[string]any{"body": "tajné"})
	msgs := g.mustOK("GET", "/api/t/dm/"+g.players[a].AgentCode, b, nil)["messages"].([]any)
	if len(msgs) != 1 || msgs[0].(map[string]any)["body"] != "tajné" || msgs[0].(map[string]any)["mine"] == true {
		t.Fatalf("dm = %v", msgs)
	}
	if n := len(g.mustOK("GET", "/api/t/dm/"+g.players[a].AgentCode, c, nil)["messages"].([]any)); n != 0 {
		t.Fatal("third party reads the conversation")
	}
	th := g.mustOK("GET", "/api/t/dm", b, nil)["threads"].([]any)
	if len(th) != 1 || th[0].(map[string]any)["agentName"] != g.players[a].AgentName {
		t.Fatalf("threads = %v", th)
	}
}

func TestTraitorBoardAccess(t *testing.T) {
	g := newTraitorGame(t, 12, 3)
	tr, f := g.bySide(SideTraitor), g.bySide(SideFaithful)
	g.mustOK("POST", "/api/t/traitors/messages", tr[0], map[string]any{"body": "koho?"})
	if n := len(g.mustOK("GET", "/api/t/traitors/messages", tr[1], nil)["messages"].([]any)); n != 1 {
		t.Fatalf("board = %d", n)
	}
	if code, _ := g.do("GET", "/api/t/traitors/messages", f[0], nil); code != http.StatusForbidden {
		t.Fatalf("faithful read = %d", code)
	}
	if code, _ := g.do("POST", "/api/t/traitors/messages", f[0], map[string]any{"body": "x"}); code != http.StatusForbidden {
		t.Fatalf("faithful write = %d", code)
	}
}

// TestIdentityFirewall walks every read endpoint of a living faithful player and makes sure
// no JSON object ties a living stranger's real name (or id) to an agent name or key.
func TestIdentityFirewall(t *testing.T) {
	g := newTraitorGame(t, 12, 3)
	f := g.bySide(SideFaithful)
	me := f[0]
	g.mustOK("POST", "/api/public", f[1], map[string]any{"body": "ahoj", "signature": "agent", "delay": 0})
	g.mustOK("POST", "/api/t/dm/"+g.players[me].AgentCode, f[2], map[string]any{"body": "psst"})
	g.toPhase(PhaseTrial)
	g.reload()

	var check func(path string, v any)
	check = func(path string, v any) {
		switch x := v.(type) {
		case []any:
			for _, e := range x {
				check(path, e)
			}
		case map[string]any:
			flat := ""
			for k, e := range x {
				if s, ok := e.(string); ok {
					flat += k + "=" + s + ";"
				} else {
					check(path, e)
				}
			}
			for i, p := range g.players {
				if i == me || !p.Alive() {
					continue
				}
				real := strings.Contains(flat, p.RealName)
				if id, ok := x["id"].(float64); ok && int64(id) == p.ID && x["realName"] != nil {
					real = true
				}
				agent := strings.Contains(flat, p.AgentName) || strings.Contains(flat, "="+p.AgentCode+";")
				if real && agent {
					t.Errorf("%s ties %s to %s: %v", path, p.RealName, p.AgentName, x)
				}
			}
		}
	}
	for _, path := range []string{"/api/me", "/api/players", "/api/agents", "/api/public", "/api/abilities",
		"/api/t/state", "/api/t/polls", "/api/t/dm", "/api/t/dm/" + g.players[f[2]].AgentCode} {
		req := httptest.NewRequest("GET", path, nil)
		req.AddCookie(&http.Cookie{Name: playerCookie, Value: g.players[me].Token})
		rec := httptest.NewRecorder()
		g.mux.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%s: %d", path, rec.Code)
		}
		var v any
		json.Unmarshal(rec.Body.Bytes(), &v)
		check(path, v)
		// Ids and agent keys must not be correlated by position either: lists carry one or the other.
		for i, p := range g.players {
			if i != me && p.Alive() && strings.Contains(rec.Body.String(), p.Token) {
				t.Fatalf("%s leaks a login token", path)
			}
		}
	}
	// The living list and the agent list come in unrelated orders.
	st := g.mustOK("GET", "/api/t/state", me, nil)
	alive, agents := st["alive"].([]any), st["agents"].([]any)
	same := 0
	for i := range alive {
		id := int64(alive[i].(map[string]any)["id"].(float64))
		p, _ := loadPlayer(g.app.db, "id = ?", id)
		if i < len(agents) && agents[i].(map[string]any)["agentName"] == p.AgentName {
			same++
		}
	}
	if same == len(alive) {
		t.Fatal("alive and agents lists are in the same order")
	}
}

// ---- Task 9 --------------------------------------------------------------------------------

func TestTraitorsFullGame(t *testing.T) {
	for _, faithfulWin := range []bool{true, false} {
		g := newTraitorGame(t, 20, 0)
		for guard := 0; guard < 60; guard++ {
			r, ph := g.phase()
			if ph == PhaseEnded {
				break
			}
			f, tr := g.bySide(SideFaithful), g.bySide(SideTraitor)
			switch ph {
			case PhaseTask:
				switch r {
				case 1, 3:
					for _, i := range f {
						g.scanCode(i, fmt.Sprintf("chain%d", (r+1)/2))
					}
				case 2:
					g.scanCode(f[0], "puzzleA")
					g.scanCode(f[0], "puzzleB")
				}
			case PhaseReward:
				for _, k := range []string{PollReveal, PollRevealTrue, PollImmunity} {
					var n int
					g.app.db.QueryRow("SELECT COUNT(*) FROM tr_polls WHERE event_id = ? AND kind = ? AND status = 'open'", g.eventID, k).Scan(&n)
					if n > 0 {
						g.allVote(k, f, f[0])
					}
				}
			case PhaseOracle:
				g.allVote(PollOracle, f, tr[0])
			case PhaseTrial:
				target := f[len(f)-1]
				if faithfulWin {
					target = tr[0]
				}
				g.allVote(PollTrial, f, target)
			case PhaseNight:
				g.allVote(PollMurder, tr, f[1])
			}
			g.next()
		}
		st := g.app.trState(g.eventID)
		want := SideTraitor
		if faithfulWin {
			want = SideFaithful
		}
		if st.Phase != PhaseEnded || st.Winner != want {
			t.Fatalf("faithfulWin=%v: final %+v", faithfulWin, st)
		}
		if faithfulWin && st.Round != 3 {
			t.Fatalf("three traitors executed in three trials, ended in round %d", st.Round)
		}
		out := g.mustOK("GET", "/api/t/state", 0, nil)
		if len(out["traitors"].([]any)) != 3 {
			t.Fatalf("final state must list all traitors: %v", out["traitors"])
		}
	}
}

func TestTraitorsWinIsAnnounced(t *testing.T) {
	g := newTraitorGame(t, 5, 2)
	g.toPhase(PhaseNight)
	g.allVote(PollMurder, g.bySide(SideTraitor), g.bySide(SideFaithful)[0])
	g.next()
	post := g.lastPost("🏁")
	if !strings.Contains(post, "Vyhráli ZRÁDCI") || strings.Contains(post, "%!") {
		t.Fatalf("end announcement = %q", post)
	}
}

func TestRunoffRestartsCountdown(t *testing.T) {
	g := newTraitorGame(t, 12, 2)
	g.toPhase(PhaseTrial)
	f := g.bySide(SideFaithful)
	g.vote(f[0], PollTrial, f[2])
	g.vote(f[1], PollTrial, f[3])
	if _, err := g.app.db.Exec("UPDATE tr_state SET phase_started_at = phase_started_at - 1000 WHERE event_id = ?", g.eventID); err != nil {
		t.Fatal(err)
	}
	if ph := g.next(); ph != PhaseTrial {
		t.Fatalf("phase = %s", ph)
	}
	if st := g.app.trState(g.eventID); now()-st.StartedAt > 5 {
		t.Fatalf("runoff countdown not restarted: started %d s ago", now()-st.StartedAt)
	}
}

func (g *testGame) setPref(i int, pref string) {
	g.t.Helper()
	g.mustOK("POST", fmt.Sprintf("/api/admin/players/%d/pref", g.players[i].ID), admin, map[string]any{"pref": pref})
}

func TestSidePreferencesAreHonoured(t *testing.T) {
	// Wishes fit: the two volunteers become traitors, nobody who refused does.
	for range 20 {
		g := newTraitorSetup(t, 12)
		g.setPref(3, "traitor")
		g.setPref(7, "traitor")
		for _, i := range []int{0, 1, 2, 4} {
			g.setPref(i, "faithful")
		}
		g.mustOK("POST", fmt.Sprintf("/api/admin/events/%d/traitors/start", g.eventID), admin, map[string]any{"traitors": 3})
		g.reload()
		if g.players[3].Side != SideTraitor || g.players[7].Side != SideTraitor {
			t.Fatal("a volunteer was not made a traitor")
		}
		for _, i := range []int{0, 1, 2, 4} {
			if g.players[i].Side != SideFaithful {
				t.Fatalf("player %d refused to be a traitor and became one", i)
			}
		}
		if n := len(g.bySide(SideTraitor)); n != 3 {
			t.Fatalf("traitors = %d", n)
		}
	}
}

func TestSidePreferencesGiveWayToTheCount(t *testing.T) {
	// More volunteers than seats: only as many traitors as asked for.
	g := newTraitorSetup(t, 10)
	for i := range 5 {
		g.setPref(i, "traitor")
	}
	g.mustOK("POST", fmt.Sprintf("/api/admin/events/%d/traitors/start", g.eventID), admin, map[string]any{"traitors": 2})
	g.reload()
	tr := g.bySide(SideTraitor)
	if len(tr) != 2 || tr[0] > 4 || tr[1] > 4 {
		t.Fatalf("traitors = %v", tr)
	}
	// Everybody refuses: the game still gets its traitors.
	g = newTraitorSetup(t, 10)
	for i := range 10 {
		g.setPref(i, "faithful")
	}
	g.mustOK("POST", fmt.Sprintf("/api/admin/events/%d/traitors/start", g.eventID), admin, map[string]any{"traitors": 2})
	g.reload()
	if n := len(g.bySide(SideTraitor)); n != 2 {
		t.Fatalf("traitors = %d", n)
	}
	if code, _ := g.do("POST", fmt.Sprintf("/api/admin/players/%d/pref", g.players[0].ID), admin, map[string]any{"pref": "king"}); code != 400 {
		t.Fatalf("bad pref accepted: %d", code)
	}
}

func TestSidePreferenceIsAdminOnly(t *testing.T) {
	g := newTraitorSetup(t, 10)
	g.setPref(2, "traitor")
	out := g.mustOK("GET", fmt.Sprintf("/api/admin/events/%d/traitors", g.eventID), admin, nil)
	if p := out["players"].([]any)[2].(map[string]any); p["pref"] != "traitor" {
		t.Fatalf("admin does not see the wish: %v", p)
	}
	_, me := g.do("GET", "/api/me", 2, nil)
	if b, _ := json.Marshal(me); strings.Contains(string(b), "pref") {
		t.Fatalf("/api/me leaks the wish: %s", b)
	}
}

// ---- Showing identity ------------------------------------------------------------------------

// show lets player from display his identity code and player to scan it.
func (g *testGame) show(from, to int) (int, map[string]any) {
	g.t.Helper()
	out := g.mustOK("POST", "/api/t/show", from, map[string]any{})
	return g.do("POST", "/api/scan", to, map[string]any{"code": out["code"]})
}

func TestShowIdentityRevealsAgentName(t *testing.T) {
	g := newTraitorGame(t, 10, 2)
	f := g.bySide(SideFaithful)
	code, out := g.show(f[0], f[1])
	if code != 200 || out["kind"] != "identity" || out["realName"] != g.players[f[0]].RealName || out["agentName"] != g.players[f[0]].AgentName {
		t.Fatalf("show: %d %v", code, out)
	}
	if _, has := out["side"]; has {
		t.Fatal("showing identity must not reveal the side")
	}
	// The viewer keeps a list of the identities he has seen; nobody else gets it.
	st := g.mustOK("GET", "/api/t/state", f[1], nil)
	seen := st["identity"].(map[string]any)["seen"].([]any)
	if len(seen) != 1 || seen[0].(map[string]any)["agentName"] != g.players[f[0]].AgentName {
		t.Fatalf("seen = %v", seen)
	}
	other := g.mustOK("GET", "/api/t/state", f[2], nil)
	if n := len(other["identity"].(map[string]any)["seen"].([]any)); n != 0 {
		t.Fatalf("a stranger sees %d identities", n)
	}
	// Own code, a used-up code and a dead viewer do not work.
	mine := g.mustOK("POST", "/api/t/show", f[0], map[string]any{})
	if code, _ := g.do("POST", "/api/scan", f[0], map[string]any{"code": mine["code"]}); code != 400 {
		t.Fatalf("own code: %d", code)
	}
	g.app.db.Exec("UPDATE tr_show_codes SET expires_at = 1")
	if _, out := g.do("POST", "/api/scan", f[2], map[string]any{"code": mine["code"]}); out["kind"] != "unknown" {
		t.Fatalf("expired code: %v", out)
	}
	g.app.db.Exec("UPDATE players SET dead_at = 1, death_kind = 'executed' WHERE id = ?", g.players[f[3]].ID)
	if code, _ := g.show(f[0], f[3]); code != 423 {
		t.Fatalf("dead viewer: %d", code)
	}
	if code, _ := g.do("POST", "/api/t/show", f[3], map[string]any{}); code != 423 {
		t.Fatalf("dead player shows identity: %d", code)
	}
}

func verifiedNames(g *testGame, who int) []string {
	var out []string
	st := g.mustOK("GET", "/api/t/state", who, nil)
	for _, x := range st["alive"].([]any) {
		if p := x.(map[string]any); p["verified"] == true {
			out = append(out, p["realName"].(string))
		}
	}
	return out
}

// seen records that viewers have seen a player's identity, past the per-round limit of the API.
func (g *testGame) seen(shower int, viewers ...int) {
	for _, v := range viewers {
		g.app.db.Exec("INSERT OR IGNORE INTO tr_shows(event_id, shower_id, viewer_id, at) VALUES(?, ?, ?, 1)", g.eventID, g.players[shower].ID, g.players[v].ID)
	}
}

func TestOneFaithfulIsVerifiedPerDawn(t *testing.T) {
	g := newTraitorGame(t, 12, 3) // 11 others, 50 % → 6 viewers
	f, tr := g.bySide(SideFaithful), g.bySide(SideTraitor)
	g.seen(f[0], f[1], f[2], f[3], f[4], f[5], f[6], f[7]) // 7 viewers
	g.seen(f[1], f[2], f[3], f[4], f[5], f[6], f[7])       // 6 viewers
	g.seen(tr[0], f[0], f[1], f[2], f[3], f[4], f[5], f[6], f[7], f[8])
	g.show(f[2], f[3]) // a live scan must not announce anybody either
	g.toPhase(PhaseNight)
	if v := verifiedNames(g, f[5]); len(v) != 0 {
		t.Fatalf("verified during the day: %v", v)
	}
	g.next() // dawn: the most seen faithful only
	if v := verifiedNames(g, f[5]); len(v) != 1 || v[0] != g.players[f[0]].RealName {
		t.Fatalf("first dawn: %v", v)
	}
	if post := g.lastPost("✅"); !strings.Contains(post, g.players[f[0]].RealName) || strings.Contains(post, g.players[f[0]].AgentName) {
		t.Fatalf("announcement = %q", post)
	}
	g.toPhase(PhaseNight)
	g.next()
	if v := verifiedNames(g, f[5]); len(v) != 2 {
		t.Fatalf("second dawn: %v (a traitor must never be verified)", v)
	}
}

func TestIdentityCanBeShownTwiceARound(t *testing.T) {
	g := newTraitorGame(t, 12, 3)
	f := g.bySide(SideFaithful)
	g.show(f[0], f[1])
	g.show(f[0], f[2])
	if left := g.mustOK("GET", "/api/t/state", f[0], nil)["identity"].(map[string]any)["showsLeft"]; left != float64(0) {
		t.Fatalf("showsLeft = %v", left)
	}
	if code, body := g.do("POST", "/api/t/show", f[0], map[string]any{}); code != http.StatusConflict || body["error"] != "show_limit" {
		t.Fatalf("third show = %d %v", code, body)
	}
	g.toPhase(PhaseNight)
	g.next() // round 2
	if code, _ := g.show(f[0], f[3]); code != http.StatusOK {
		t.Fatalf("show in the next round = %d", code)
	}
}

func TestLastTwoTraitorsAreNeverLeaked(t *testing.T) {
	leaks := func(g *testGame) (n int) {
		g.app.db.QueryRow("SELECT COUNT(*) FROM tr_leaks WHERE event_id = ?", g.eventID).Scan(&n)
		return n
	}
	g := newTraitorGame(t, 12, 3)
	for night := 1; night <= 3; night++ {
		g.toPhase(PhaseNight)
		g.next()
		if n := leaks(g); n != 1 {
			t.Fatalf("3 traitors, night %d: %d leaks", night, n)
		}
	}
	g = newTraitorGame(t, 10, 2)
	g.toPhase(PhaseNight)
	g.next()
	if n := leaks(g); n != 0 {
		t.Fatalf("2 traitors: %d leaks", n)
	}
}

func TestTraitorMayScanTheChainAgain(t *testing.T) {
	g := newTraitorGame(t, 12, 3) // 9 faithful → 3 in a row
	f, tr := g.bySide(SideFaithful), g.bySide(SideTraitor)
	g.scanCode(f[0], "chain1")
	g.scanCode(tr[0], "chain1")
	if code, _ := g.scanCode(tr[0], "chain1"); code != http.StatusConflict {
		t.Fatalf("traitor's instant second scan = %d", code)
	}
	g.scanCode(f[1], "chain1")
	g.scanCode(f[2], "chain1")
	g.app.db.Exec("UPDATE tr_chain_scans SET at = at - ? WHERE player_id = ?", trChainRescanSeconds, g.players[tr[0]].ID)
	if code, _ := g.scanCode(tr[0], "chain1"); code != http.StatusOK {
		t.Fatalf("traitor's scan after the pause = %d", code)
	}
	g.scanCode(f[3], "chain1")
	g.app.db.Exec("UPDATE tr_chain_scans SET at = at - ? WHERE player_id = ?", trChainRescanSeconds, g.players[f[0]].ID)
	if code, _ := g.scanCode(f[0], "chain1"); code != http.StatusConflict {
		t.Fatalf("faithful second scan = %d", code)
	}
	if g.app.trResult(g.eventID, 1, "chain") == "ok" {
		t.Fatal("the chain passed although the traitor broke it twice")
	}
	if st := g.mustOK("GET", "/api/t/state", f[4], nil)["task"].(map[string]any); st["rescanAt"] != nil || st["chain"] != nil {
		t.Fatalf("faithful task view leaks: %v", st)
	}
}

func TestTraitorWritesUnderPosedIdentity(t *testing.T) {
	g := newTraitorGame(t, 12, 3)
	f, tr := g.bySide(SideFaithful), g.bySide(SideTraitor)
	x, r, me := f[0], f[1], tr[0]
	g.mustOK("POST", "/api/t/pose", me, map[string]any{"ak": g.players[x].AgentCode})
	// The wall shows the posed name to everybody.
	g.mustOK("POST", "/api/public", me, map[string]any{"body": "banán", "signature": "agent", "delay": 0})
	for _, viewer := range []int{r, x, me} {
		m := g.mustOK("GET", "/api/public", viewer, nil)["messages"].([]any)[0].(map[string]any)
		if m["agentName"] != g.players[x].AgentName || (m["mine"] == true) != (viewer == me) {
			t.Fatalf("wall as seen by %d: %v", viewer, m)
		}
	}
	// A DM arrives in the thread of the posed agent; its real owner sees nothing.
	g.mustOK("POST", "/api/t/dm/"+g.players[r].AgentCode, me, map[string]any{"body": "to jsem já"})
	th := g.mustOK("GET", "/api/t/dm", r, nil)["threads"].([]any)
	if len(th) != 1 || th[0].(map[string]any)["agentName"] != g.players[x].AgentName {
		t.Fatalf("recipient's threads = %v", th)
	}
	if m := g.mustOK("GET", "/api/t/dm/"+g.players[x].AgentCode, r, nil)["messages"].([]any); len(m) != 1 || m[0].(map[string]any)["mine"] == true {
		t.Fatalf("recipient's thread with the posed agent = %v", m)
	}
	if m := g.mustOK("GET", "/api/t/dm/"+g.players[me].AgentCode, r, nil)["messages"].([]any); len(m) != 0 {
		t.Fatalf("the message also shows under the traitor's own name: %v", m)
	}
	if th := g.mustOK("GET", "/api/t/dm", x, nil)["threads"].([]any); len(th) != 0 {
		t.Fatalf("the real owner sees the forgery: %v", th)
	}
	mine := g.mustOK("GET", "/api/t/dm/"+g.players[r].AgentCode, me, nil)["messages"].([]any)
	if len(mine) != 1 || mine[0].(map[string]any)["mine"] != true || mine[0].(map[string]any)["as"] != g.players[x].AgentName {
		t.Fatalf("traitor's own view = %v", mine)
	}
	// The answer goes to the real owner of the name.
	g.mustOK("POST", "/api/t/dm/"+g.players[x].AgentCode, r, map[string]any{"body": "kdo jsi?"})
	if m := g.mustOK("GET", "/api/t/dm/"+g.players[r].AgentCode, x, nil)["messages"].([]any); len(m) != 1 {
		t.Fatalf("real owner's thread = %v", m)
	}
	if m := g.mustOK("GET", "/api/t/dm/"+g.players[r].AgentCode, me, nil)["messages"].([]any); len(m) != 1 {
		t.Fatalf("the traitor reads the answer: %v", m)
	}
	// Writing to the posed agent himself would need the traitor's own name: refused.
	if code, body := g.do("POST", "/api/t/dm/"+g.players[x].AgentCode, me, map[string]any{"body": "ahoj"}); code != http.StatusConflict || body["error"] != "pose_target" {
		t.Fatalf("writing to the posed agent = %d %v", code, body)
	}
}

func TestShowingIdentityToTraitorAllowsBonusMurder(t *testing.T) {
	g := newTraitorGame(t, 12, 2)
	f, tr := g.bySide(SideFaithful), g.bySide(SideTraitor)
	g.show(f[0], tr[0]) // f0 exposed himself to a traitor
	g.show(f[1], f[2])  // f1 only to a faithful
	g.toPhase(PhaseNight)
	if id := g.pollID(f[3], PollBonus); id != 0 {
		t.Fatal("the faithful see the bonus poll")
	}
	if id := g.pollID(tr[0], PollBonus); id == 0 {
		t.Fatal("the traitors do not see the bonus poll")
	}
	if code := g.vote(tr[0], PollBonus, f[1]); code == 200 {
		t.Fatal("bonus murder of a player who never showed himself to a traitor")
	}
	g.allVote(PollMurder, tr, f[4])
	g.allVote(PollBonus, tr, f[0])
	g.next()
	if !g.dead(f[4]) || !g.dead(f[0]) {
		t.Fatalf("dead: victim %v, bonus victim %v", g.dead(f[4]), g.dead(f[0]))
	}
	if g.dead(f[1]) {
		t.Fatal("wrong bonus victim")
	}
	// Next night nobody is exposed: there is nothing to vote on, but a poll row still exists
	// so that poll ids tell the faithful nothing.
	g.toPhase(PhaseNight)
	if id := g.pollID(g.bySide(SideTraitor)[0], PollBonus); id != 0 {
		t.Fatal("bonus poll open with nobody exposed")
	}
	var n int
	g.app.db.QueryRow("SELECT COUNT(*) FROM tr_polls WHERE event_id = ? AND kind = ?", g.eventID, PollBonus).Scan(&n)
	if n != 2 {
		t.Fatalf("bonus poll rows = %d", n)
	}
}

func TestBonusMurderNeedsVotesAndRespectsImmunity(t *testing.T) {
	g := newTraitorGame(t, 12, 2)
	f, tr := g.bySide(SideFaithful), g.bySide(SideTraitor)
	g.show(f[0], tr[0])
	g.toPhase(PhaseNight)
	g.allVote(PollMurder, tr, f[4])
	g.next() // nobody voted in the bonus poll
	if g.dead(f[0]) {
		t.Fatal("bonus murder without a vote")
	}
	g.toPhase(PhaseNight)
	st := g.app.trState(g.eventID)
	g.app.db.Exec("INSERT INTO tr_immunity(event_id, round, player_id, source) VALUES(?, ?, ?, 'puzzle')", g.eventID, st.Round, g.players[f[0]].ID)
	g.allVote(PollBonus, g.bySide(SideTraitor), f[0])
	g.next()
	if g.dead(f[0]) {
		t.Fatal("bonus murder of a protected player")
	}
}

func TestIdentityCodeIsSingleUseAndRevocable(t *testing.T) {
	g := newTraitorGame(t, 10, 2)
	f := g.bySide(SideFaithful)
	out := g.mustOK("POST", "/api/t/show", f[0], map[string]any{})
	if _, r := g.do("POST", "/api/scan", f[1], map[string]any{"code": out["code"]}); r["kind"] != "identity" {
		t.Fatalf("first scan: %v", r)
	}
	// A photographed or forwarded code is worthless after the first scan.
	if _, r := g.do("POST", "/api/scan", f[2], map[string]any{"code": out["code"]}); r["kind"] != "unknown" {
		t.Fatalf("second scan of the same code: %v", r)
	}
	// Hiding the QR kills the code at once.
	out = g.mustOK("POST", "/api/t/show", f[0], map[string]any{})
	g.mustOK("DELETE", "/api/t/show", f[0], nil)
	if _, r := g.do("POST", "/api/scan", f[2], map[string]any{"code": out["code"]}); r["kind"] != "unknown" {
		t.Fatalf("revoked code: %v", r)
	}
	var n int
	g.app.db.QueryRow("SELECT COUNT(*) FROM tr_shows WHERE shower_id = ?", g.players[f[0]].ID).Scan(&n)
	if n != 1 {
		t.Fatalf("views recorded = %d", n)
	}
}

// mixedTasks switches to the varied task plan (chain, puzzles, chain, toasts) for one test.
// allAbilities brings back all three abilities, which the game as played leaves out.
func allAbilities(t *testing.T) {
	old := trAbilities
	trAbilities = []string{RoleAssassin, RoleSeducer, RoleMedic}
	t.Cleanup(func() { trAbilities = old })
}

func TestNoAbilitiesAreDrawn(t *testing.T) {
	g := newTraitorGame(t, 20, 0)
	var n int
	g.app.db.QueryRow("SELECT COUNT(*) FROM player_roles pr JOIN players p ON p.id = pr.player_id WHERE p.event_id = ?", g.eventID).Scan(&n)
	if n != 0 {
		t.Fatalf("%d abilities drawn, want none", n)
	}
	if ab := g.mustOK("GET", "/api/t/state", 0, nil)["abilities"].([]any); len(ab) != 0 {
		t.Fatalf("abilities in the state = %v", ab)
	}
}

func mixedTasks(t *testing.T) {
	old := trTasks
	trTasks = map[int]string{1: "chain", 2: "puzzle", 3: "chain", 4: "toasts"}
	t.Cleanup(func() { trTasks = old })
}

func TestChainIsTheTaskOfEveryRound(t *testing.T) {
	g := newTraitorGame(t, 30, 1)
	seen := map[int]bool{}
	for range 60 {
		r, ph := g.phase()
		if ph == PhaseEnded {
			break
		}
		if ph == PhaseTask {
			task := g.mustOK("GET", "/api/t/state", 0, nil)["task"].(map[string]any)
			if task["kind"] != "chain" {
				t.Fatalf("round %d task = %v", r, task["kind"])
			}
			// Either poster works in any round, once per player and round.
			poster := "chain1"
			if r%2 == 0 {
				poster = "chain2"
			}
			who := g.living()[0]
			if code, out := g.scanCode(who, poster); code != 200 || out["kind"] != "chain" {
				t.Fatalf("round %d scan of %s: %d %v", r, poster, code, out)
			}
			if code, _ := g.scanCode(who, "chain1"); code != http.StatusConflict {
				t.Fatalf("round %d second scan: %d", r, code)
			}
			seen[r] = true
		}
		if ph == PhaseReward && g.pollID(g.living()[0], PollReveal) == 0 {
			t.Fatalf("round %d: no reveal vote after the chain", r)
		}
		g.next()
	}
	for r := 1; r <= trRounds; r++ {
		if !seen[r] {
			t.Fatalf("round %d had no chain task", r)
		}
	}
}

// ---- Who is who ------------------------------------------------------------------------------

// known returns a player's own "who is who" list as realName → "agentName/how" entries.
func (g *testGame) known(who int) map[string][]string {
	g.t.Helper()
	out := map[string][]string{}
	for _, x := range g.mustOK("GET", "/api/t/state", who, nil)["known"].([]any) {
		k := x.(map[string]any)
		out[k["realName"].(string)] = append(out[k["realName"].(string)], k["agentName"].(string)+"/"+k["how"].(string))
	}
	return out
}

func TestKnownIdentitiesByMechanism(t *testing.T) {
	g := newTraitorGame(t, 12, 3)
	f, tr := g.bySide(SideFaithful), g.bySide(SideTraitor)
	name := func(i int) string { return g.players[i].RealName }
	agent := func(i int) string { return g.players[i].AgentName }

	// A faithful player starts knowing only himself, a traitor also his fellows.
	if k := g.known(f[0]); len(k) != 1 || k[name(f[0])][0] != agent(f[0])+"/self" {
		t.Fatalf("faithful knows %v", k)
	}
	k := g.known(tr[0])
	if len(k) != 3 || k[name(tr[1])][0] != agent(tr[1])+"/fellow" || k[name(tr[2])][0] != agent(tr[2])+"/fellow" {
		t.Fatalf("traitor knows %v", k)
	}
	// Showing identity adds the shower to the viewer's list only.
	g.show(f[1], f[0])
	if k := g.known(f[0]); k[name(f[1])][0] != agent(f[1])+"/shown" {
		t.Fatalf("after show: %v", k)
	}
	if k := g.known(f[2]); len(k) != 1 {
		t.Fatalf("a stranger learned something: %v", k)
	}
	// What HQ declassifies after the chain is on everybody's list, marked as HQ's word.
	g.toPhase(PhaseReward)
	g.allVote(PollReveal, f, f[3])
	g.allVote(PollFake, tr, f[4]) // the chain failed: the traitors name somebody else than the viewer
	g.next()
	found := false
	for _, entries := range g.known(f[5]) {
		for _, e := range entries {
			found = found || e == agent(f[3])+"/reveal"
		}
	}
	if !found {
		t.Fatalf("the reveal is missing: %v", g.known(f[5]))
	}
	// The executed are known to all.
	g.allVote(PollTrial, f, f[4])
	g.next()
	if k := g.known(f[5]); k[name(f[4])][0] != agent(f[4])+"/dead" {
		t.Fatalf("after execution: %v", k)
	}
}

func TestTraitorMayShowFalseAgentName(t *testing.T) {
	g := newTraitorGame(t, 12, 2)
	f, tr := g.bySide(SideFaithful), g.bySide(SideTraitor)
	out := g.mustOK("POST", "/api/t/show", tr[0], map[string]any{"ak": g.players[f[3]].AgentCode})
	_, seen := g.do("POST", "/api/scan", f[0], map[string]any{"code": out["code"]})
	if seen["realName"] != g.players[tr[0]].RealName || seen["agentName"] != g.players[f[3]].AgentName {
		t.Fatalf("false identity: %v", seen)
	}
	if k := g.known(f[0]); k[g.players[tr[0]].RealName][0] != g.players[f[3]].AgentName+"/shown" {
		t.Fatalf("viewer's list: %v", k)
	}
	// The faithful cannot lie, and nobody can claim the name of somebody who is out.
	if code, _ := g.do("POST", "/api/t/show", f[1], map[string]any{"ak": g.players[f[3]].AgentCode}); code != 400 {
		t.Fatalf("faithful lies about identity: %d", code)
	}
	g.app.db.Exec("UPDATE players SET dead_at = 1, death_kind = 'murdered' WHERE id = ?", g.players[f[5]].ID)
	if code, _ := g.do("POST", "/api/t/show", tr[0], map[string]any{"ak": g.players[f[5]].AgentCode}); code != 400 {
		t.Fatalf("claiming a dead agent: %d", code)
	}
	// Without a choice a traitor shows his real agent name.
	out = g.mustOK("POST", "/api/t/show", tr[1], map[string]any{})
	if _, seen := g.do("POST", "/api/scan", f[0], map[string]any{"code": out["code"]}); seen["agentName"] != g.players[tr[1]].AgentName {
		t.Fatalf("default identity: %v", seen)
	}
}

func TestTraitorPoseIsSetInSecretAndUsedByDefault(t *testing.T) {
	g := newTraitorGame(t, 12, 2)
	f, tr := g.bySide(SideFaithful), g.bySide(SideTraitor)
	g.mustOK("POST", "/api/t/pose", tr[0], map[string]any{"ak": g.players[f[3]].AgentCode})
	if _, seen := g.show(tr[0], f[0]); seen["agentName"] != g.players[f[3]].AgentName {
		t.Fatalf("stored pose not used: %v", seen)
	}
	if pose := g.mustOK("GET", "/api/t/state", tr[0], nil)["identity"].(map[string]any)["pose"]; pose != g.players[f[3]].AgentCode {
		t.Fatalf("traitor's pose in state = %v", pose)
	}
	// Back to the truth.
	g.mustOK("POST", "/api/t/pose", tr[0], map[string]any{"ak": ""})
	if _, seen := g.show(tr[0], f[1]); seen["agentName"] != g.players[tr[0]].AgentName {
		t.Fatalf("pose not cleared: %v", seen)
	}
	// The faithful have no pose and their state does not even carry the field.
	if code, _ := g.do("POST", "/api/t/pose", f[1], map[string]any{"ak": g.players[f[3]].AgentCode}); code != 400 {
		t.Fatalf("faithful sets a pose: %d", code)
	}
	if _, has := g.mustOK("GET", "/api/t/state", f[1], nil)["identity"].(map[string]any)["pose"]; has {
		t.Fatal("faithful state carries a pose")
	}
	g.app.db.Exec("DELETE FROM tr_shows") // a new round as far as the limit of shows goes
	// A pose as somebody who has died meanwhile must not silently turn into the traitor's real
	// name: everything under an agent name is refused until he picks again.
	g.mustOK("POST", "/api/t/pose", tr[0], map[string]any{"ak": g.players[f[5]].AgentCode})
	g.app.db.Exec("UPDATE players SET dead_at = 1, death_kind = 'murdered' WHERE id = ?", g.players[f[5]].ID)
	for _, c := range []struct {
		path string
		body map[string]any
	}{
		{"/api/t/show", map[string]any{}},
		{"/api/t/dm/" + g.players[f[2]].AgentCode, map[string]any{"body": "ahoj"}},
		{"/api/public", map[string]any{"body": "ahoj", "signature": "agent", "delay": 0}},
	} {
		if code, body := g.do("POST", c.path, tr[0], c.body); code != http.StatusConflict || body["error"] != "pose_invalid" {
			t.Fatalf("%s with a dead pose = %d %v", c.path, code, body)
		}
	}
	g.mustOK("POST", "/api/public", tr[0], map[string]any{"body": "anonym", "signature": "anon", "delay": 0})
	if gone := g.mustOK("GET", "/api/t/state", tr[0], nil)["identity"].(map[string]any)["poseGone"]; gone != true {
		t.Fatalf("poseGone = %v", gone)
	}
	g.mustOK("POST", "/api/t/pose", tr[0], map[string]any{"ak": ""})
	g.mustOK("POST", "/api/t/dm/"+g.players[f[2]].AgentCode, tr[0], map[string]any{"body": "ahoj"})
}

func TestShowLimitHoldsAgainstParallelCodes(t *testing.T) {
	g := newTraitorGame(t, 12, 3)
	f := g.bySide(SideFaithful)
	// Three codes of one player alive at once, as parallel requests could leave them.
	for _, code := range []string{"TIRACE001", "TIRACE002", "TIRACE003"} {
		g.app.db.Exec("INSERT INTO tr_show_codes(code, event_id, player_id, expires_at, claim_id) VALUES(?, ?, ?, ?, ?)",
			code, g.eventID, g.players[f[0]].ID, now()+60, g.players[f[0]].ID)
	}
	for i, code := range []string{"TIRACE001", "TIRACE002", "TIRACE003"} {
		_, out := g.do("POST", "/api/scan", f[i+1], map[string]any{"code": code})
		if want := map[bool]string{true: "identity", false: "unknown"}[i < 2]; out["kind"] != want {
			t.Fatalf("scan %d = %v", i+1, out)
		}
	}
	var n int
	g.app.db.QueryRow("SELECT COUNT(*) FROM tr_shows WHERE shower_id = ?", g.players[f[0]].ID).Scan(&n)
	if n != 2 {
		t.Fatalf("shows = %d", n)
	}
}

// adminPlayer returns the organizer's view of one player.
func (g *testGame) adminPlayer(i int) map[string]any {
	g.t.Helper()
	for _, x := range g.mustOK("GET", fmt.Sprintf("/api/admin/events/%d/traitors", g.eventID), admin, nil)["players"].([]any) {
		if p := x.(map[string]any); int64(p["id"].(float64)) == g.players[i].ID {
			return p
		}
	}
	g.t.Fatal("player missing in the admin view")
	return nil
}

func TestManualRemovalIsRecordedAsSuch(t *testing.T) {
	g := newTraitorGame(t, 12, 3)
	tr := g.bySide(SideTraitor)
	g.mustOK("POST", fmt.Sprintf("/api/admin/players/%d/life", g.players[tr[0]].ID), admin, map[string]any{"alive": false})
	if k := g.adminPlayer(tr[0])["deathKind"]; k != "removed" {
		t.Fatalf("deathKind = %v", k)
	}
	// Unlike an execution it does not give away the side.
	for _, x := range g.mustOK("GET", "/api/t/state", 0, nil)["dead"].([]any) {
		d := x.(map[string]any)
		if d["kind"] != "removed" || d["side"] != nil {
			t.Fatalf("public record = %v", d)
		}
	}
}

func TestTrialAllowsVotingForOneself(t *testing.T) {
	g := newTraitorGame(t, 12, 3)
	g.toPhase(PhaseTrial)
	f := g.bySide(SideFaithful)
	if code := g.vote(f[0], PollTrial, f[0]); code != http.StatusOK {
		t.Fatalf("self vote = %d", code)
	}
	g.next()
	if !g.dead(f[0]) {
		t.Fatal("the only vote was for himself, he should be executed")
	}
}

func TestLoginMarksPlayerAsJoined(t *testing.T) {
	g := newTraitorSetup(t, 6)
	if p := g.adminPlayer(2); p["joined"] != false || p["token"] != g.players[2].Token {
		t.Fatalf("before login: %v", p)
	}
	g.mustOK("POST", "/api/login", -1, map[string]any{"token": g.players[2].Token})
	if g.adminPlayer(2)["joined"] != true || g.adminPlayer(3)["joined"] != false {
		t.Fatal("joined flag wrong after login")
	}
}
