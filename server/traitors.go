package main

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"sort"
	"strings"
)

// ---- Traitors mode ("Zrádci") ------------------------------------------------------------------
// Two secret sides. Players talk under agent names, but trials and murders aim at real people.
// Rules: docs/ZRADCI.md. Everything tunable is here.

const (
	ModeFactions = "factions"
	ModeTraitors = "traitors"

	SideTraitor  = "traitor"
	SideFaithful = "faithful"

	PhaseTask   = "task"
	PhaseReward = "reward"
	PhaseOracle = "oracle"
	PhaseTrial  = "trial"
	PhaseNight  = "night"
	PhaseEnded  = "ended"

	trRounds             = 5       // trials; the night after the last one is skipped
	trParalysisSeconds   = 20 * 60 // poison sticker
	trStickers           = 2       // per assassin, no way to buy more
	trAbilityPer         = 6       // one assassin, seducer and medic per this many players
	trToastsNeeded       = 3       // confirmed toasts per player in round 4
	trToastsQuorum       = 80      // percent of the living who must make it
	trUnleaked           = 2       // so many traitors are never named by a clue
	trChainRescanSeconds = 30      // a traitor may scan the chain again after this pause; the faithful only once
)

// Rounds in which the oracle answers; a successful round of toasts adds one answer in round 4.
var trOracleRounds = []int{2, 4}

// trAbilities are the abilities drawn at the start, each for one player in trAbilityPer.
// The game as played has none; RoleAssassin, RoleSeducer and RoleMedic still work when listed here.
var trAbilities = []string{}

// Advisory lengths of the phases (the organizer advances by hand; clients show a countdown).
var trPhaseSeconds = map[string]int64{
	PhaseTask: 15 * 60, PhaseReward: 3 * 60, PhaseOracle: 3 * 60, PhaseTrial: 15 * 60, PhaseNight: 5 * 60,
}

func defaultTraitors(players int) int {
	switch {
	case players >= 24:
		return 4
	case players >= 12:
		return 3
	case players >= 7:
		return 2
	}
	return 1
}

var trTexts = map[string]Text{
	"task_chain":     {CS: "🔗 Kolo %d – ŘETĚZ. Naskenujte plakát s QR kódem. Každý smí skenovat jen jednou. Když ho těsně po sobě naskenuje dost věrných, Ústředí pravdivě odtajní, kdo se skrývá za jedním agentním jménem. Vloudí-li se mezi ně zrádce, dostanete lež.", EN: "🔗 Round %d – THE CHAIN. Scan the QR poster. Everyone may scan only once. If enough faithful scan it right after each other, HQ truthfully reveals who hides behind one agent name. If a traitor slips in, you get a lie."},
	"task_puzzle":    {CS: "🧩 Kolo %d – PUZZLE. Složte dvě puzzle a kód z každého opište do aplikace (Akce → Skener). Puzzle A: Ústředí pravdivě odtajní jednoho agenta. Puzzle B: jeden agent bude dnes v noci nedotknutelný.", EN: "🧩 Round %d – PUZZLES. Assemble two puzzles and type the code from each into the app (Actions → Scanner). Puzzle A: HQ truthfully reveals one agent. Puzzle B: one agent cannot be murdered tonight."},
	"task_toasts":    {CS: "🥂 Kolo %d – OPERACE PŘÍPITKY. Připijte si na Vánoce se třemi živými hráči a oba to potvrďte v aplikaci. Když to zvládne aspoň 80 %% živých, orákulum odpoví dvakrát.", EN: "🥂 Round %d – OPERATION TOASTS. Toast to Christmas with three living players and both confirm it in the app. If at least 80%% of the living make it, the oracle answers twice."},
	"puzzle":         {CS: "🧩 Puzzle %s je složené!", EN: "🧩 Puzzle %s is complete!"},
	"toasts_ok":      {CS: "🥂 Přípitky splněny. Orákulum dnes odpoví dvakrát.", EN: "🥂 Toasts done. The oracle answers twice today."},
	"toasts_fail":    {CS: "🥂 Přípitků bylo málo (%d %%). Orákulum odpoví jen jednou.", EN: "🥂 Too few toasts (%d%%). The oracle answers only once."},
	"reward":         {CS: "🗳 Hlasujte v aplikaci: %s", EN: "🗳 Vote in the app: %s"},
	"q_reveal":       {CS: "kterému agentovi má Ústředí odtajnit identitu?", EN: "which agent should HQ unmask?"},
	"q_immunity":     {CS: "který agent má být dnes v noci nedotknutelný?", EN: "which agent should be untouchable tonight?"},
	"reveal":         {CS: "📜 Ústředí odtajňuje: za agentem %s se skrývá %s.", EN: "📜 HQ declassifies: agent %s is %s."},
	"immunity":       {CS: "🛡 Agent %s je dnes v noci nedotknutelný.", EN: "🛡 Agent %s is untouchable tonight."},
	"oracle_open":    {CS: "🔮 Orákulum naslouchá. Hlasujte, o kterém agentovi má říct pravdu.", EN: "🔮 The oracle is listening. Vote for the agent it should tell the truth about."},
	"oracle":         {CS: "🔮 Orákulum: agent %s je %s.", EN: "🔮 Oracle: agent %s is %s."},
	"trial_open":     {CS: "⚖️ SOUD (kolo %d). Poraďte se a hlasujte v aplikaci, kdo bude popraven. Hlasuje se pro skutečné jméno.", EN: "⚖️ TRIAL (round %d). Discuss and vote in the app who gets executed. You vote for a real name."},
	"trial_tie":      {CS: "⚖️ Remíza (%s). Hlasujte znovu, jen mezi nimi. Další remízu rozhodne los.", EN: "⚖️ A tie (%s). Vote again, between them only. Another tie is decided by lot."},
	"trial_none":     {CS: "⚖️ Nikdo nehlasoval. Dnes se nepopravuje.", EN: "⚖️ Nobody voted. No execution today."},
	"executed":       {CS: "⚖️ Soud rozhodl (%s). Popraven(a): %s alias agent %s. Byl(a) to %s.", EN: "⚖️ The court has ruled (%s). Executed: %s alias agent %s. They were %s."},
	"night_open":     {CS: "🌙 NOC. Zrádci vybírají oběť. Ostatní se baví a nic netuší.", EN: "🌙 NIGHT. The traitors choose a victim. Everybody else parties on."},
	"night_quiet":    {CS: "🌅 Noc byla klidná. Nikdo nezemřel.", EN: "🌅 A quiet night. Nobody died."},
	"murdered":       {CS: "🗡 V noci byl(a) zavražděn(a) %s alias agent %s. Vyzvedněte si černou nálepku.", EN: "🗡 Murdered tonight: %s alias agent %s. Collect your black sticker."},
	"leak":           {CS: "🔎 Stopa z místa činu: jeden ze zrádců je agent %s.", EN: "🔎 A clue from the scene: one of the traitors is agent %s."},
	"end_faithful":   {CS: "🏁 KONEC HRY. Vyhráli VĚRNÍ, všichni zrádci jsou popraveni. Zrádci byli: %s.", EN: "🏁 GAME OVER. The FAITHFUL win, every traitor is executed. The traitors were: %s."},
	"end_traitors":   {CS: "🏁 KONEC HRY. Vyhráli ZRÁDCI. Byli to: %s.", EN: "🏁 GAME OVER. The TRAITORS win. They were: %s."},
	"w_traitor":      {CS: "zrádce", EN: "a traitor"},
	"w_faithful":     {CS: "věrný", EN: "faithful"},
	"W_traitor":      {CS: "ZRÁDCE", EN: "a TRAITOR"},
	"W_faithful":     {CS: "VĚRNÝ", EN: "FAITHFUL"},
	"murdered_bonus": {CS: "🗡 Druhá oběť noci: %s alias agent %s. Ukázal(a) svou identitu zrádci.", EN: "🗡 The second victim of the night: %s alias agent %s. They showed their identity to a traitor."},
	"verified":       {CS: "✅ PROVĚŘENO: %s je věrný. Svou identitu ukázal(a) dost hráčům.", EN: "✅ VERIFIED: %s is faithful. They showed their identity to enough players."},
	"board_bonus":    {CS: "Někdo z věrných vám ukázal identitu. Dnes v noci ho můžete zavraždit navíc: hlasujte ve druhém hlasování.", EN: "A faithful player showed you their identity. Tonight you may murder them on top: use the second vote."},
	"board_failed":   {CS: "Pokus o vraždu selhal: cíl byl chráněn.", EN: "The murder failed: the target was protected."},
	"board_chain":    {CS: "Řetěz %s. %s", EN: "Chain %s. %s"},
}

func trText(lang, key string, args ...any) string {
	return fmt.Sprintf(trTexts[key].In(lang), args...)
}

func (a *App) say(ev *Event, key string, args ...any) {
	a.hqPost(ev.ID, trText(ev.Lang, key, args...))
}

func sideWord(lang, side string, upper bool) string {
	k := "w_"
	if upper {
		k = "W_"
	}
	return trText(lang, k+side)
}

// ---- State -------------------------------------------------------------------------------------

type trStateRow struct {
	EventID   int64  `json:"-"`
	Round     int    `json:"round"`
	Phase     string `json:"phase"`
	StartedAt int64  `json:"phaseStartedAt"`
	Need      int    `json:"-"`
	Winner    string `json:"winner,omitempty"`
}

// trState returns the state of a traitors game; Phase is empty before the start.
func (a *App) trState(eventID int64) *trStateRow {
	st := &trStateRow{EventID: eventID}
	_ = a.db.QueryRow("SELECT round, phase, phase_started_at, need, winner FROM tr_state WHERE event_id = ?", eventID).
		Scan(&st.Round, &st.Phase, &st.StartedAt, &st.Need, &st.Winner)
	return st
}

func (a *App) isTraitors(eventID int64) bool {
	var mode string
	_ = a.db.QueryRow("SELECT mode FROM events WHERE id = ?", eventID).Scan(&mode)
	return mode == ModeTraitors
}

func (a *App) trResult(eventID int64, round int, key string) string {
	var v string
	_ = a.db.QueryRow("SELECT value FROM tr_results WHERE event_id = ? AND round = ? AND key = ?", eventID, round, key).Scan(&v)
	return v
}

func (a *App) setTrResult(eventID int64, round int, key, value string) {
	_, _ = a.db.Exec(`INSERT INTO tr_results(event_id, round, key, value) VALUES(?, ?, ?, ?)
		ON CONFLICT(event_id, round, key) DO UPDATE SET value = excluded.value`, eventID, round, key, value)
}

// living returns the living players of an event, optionally of one side.
func (a *App) living(eventID int64, side string) []*Player {
	all, _ := loadPlayers(a.db, eventID)
	var out []*Player
	for _, p := range all {
		if p.Alive() && (side == "" || p.Side == side) {
			out = append(out, p)
		}
	}
	return out
}

func playerIDs(ps []*Player) []int64 {
	out := make([]int64, 0, len(ps))
	for _, p := range ps {
		out = append(out, p.ID)
	}
	return out
}

func (a *App) trPublish(eventID int64) {
	a.hub.publish(eventID, "tr", nil)
	a.hub.publish(eventID, "poll", nil)
}

// ---- Start -------------------------------------------------------------------------------------

var errFewPlayers = errors.New("few_players")

// startTraitors draws the sides and abilities and opens round 1. traitors <= 0 picks the default.
func (a *App) startTraitors(eventID int64, traitors int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	ev, err := loadEvent(a.db, eventID)
	if err != nil {
		return err
	}
	if ev.Mode != ModeTraitors || ev.Phase != "setup" {
		return errWrongPhase
	}
	players, err := loadPlayers(a.db, eventID)
	if err != nil {
		return err
	}
	n := len(players)
	if n < 4 {
		return errFewPlayers
	}
	if traitors <= 0 {
		traitors = defaultTraitors(n)
	}
	if traitors*2 >= n {
		return errFewPlayers
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Wishes first: volunteers fill the traitor seats, those who refused come last. Ties are drawn by lot.
	prefs := map[int64]string{}
	if rows, err := tx.Query("SELECT id, side_pref FROM players WHERE event_id = ?", eventID); err == nil {
		for rows.Next() {
			var pid int64
			var pref string
			if rows.Scan(&pid, &pref) == nil {
				prefs[pid] = pref
			}
		}
		rows.Close()
	}
	rank := func(idx int) int {
		switch prefs[players[idx].ID] {
		case SideTraitor:
			return 0
		case SideFaithful:
			return 2
		}
		return 1
	}
	order := rand.Perm(n)
	sort.SliceStable(order, func(i, j int) bool { return rank(order[i]) < rank(order[j]) })
	for i, idx := range order {
		side := SideFaithful
		if i < traitors {
			side = SideTraitor
		}
		if _, err := tx.Exec(`UPDATE players SET side = ?, dead_at = NULL, death_kind = NULL, paralyzed_until = NULL,
			medic_shield_used = 0, wallet = 0, faction_id = NULL, shown_faction_id = NULL, chief = 0 WHERE id = ?`, side, players[idx].ID); err != nil {
			return err
		}
	}
	// Abilities are drawn independently of the side, each for a different player.
	if _, err := tx.Exec("DELETE FROM player_roles WHERE player_id IN (SELECT id FROM players WHERE event_id = ?)", eventID); err != nil {
		return err
	}
	per := max(1, n/trAbilityPer)
	abilities := trAbilities
	for i, idx := range rand.Perm(n) {
		if i >= per*len(abilities) {
			break
		}
		if _, err := tx.Exec("INSERT INTO player_roles(player_id, role) VALUES(?, ?)", players[idx].ID, abilities[i%len(abilities)]); err != nil {
			return err
		}
	}
	for _, kind := range []string{"chain1", "chain2", "puzzleA", "puzzleB"} {
		for {
			if _, err := tx.Exec("INSERT INTO tr_codes(event_id, kind, code) VALUES(?, ?, ?) ON CONFLICT(event_id, kind) DO NOTHING",
				eventID, kind, "T"+randCode(7)); err == nil {
				break
			}
		}
	}
	if _, err := tx.Exec(`INSERT INTO tr_state(event_id, round, phase, phase_started_at) VALUES(?, 0, '', ?)
		ON CONFLICT(event_id) DO UPDATE SET round = 0, phase = '', winner = ''`, eventID, now()); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE events SET phase = 'game' WHERE id = ?", eventID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	ev.Phase = "game"
	a.enter(ev, &trStateRow{EventID: eventID, Round: 1}, PhaseTask)
	a.hub.publish(eventID, "event", nil)
	a.hub.publish(eventID, "me", nil)
	a.push.notify(playerIDs(players), "notify.locked")
	return nil
}

// ensureCodes creates the task codes ahead of the start, so the posters can be printed early.
func (a *App) ensureCodes(eventID int64) {
	for _, kind := range []string{"chain1", "chain2", "puzzleA", "puzzleB"} {
		var n int
		_ = a.db.QueryRow("SELECT COUNT(*) FROM tr_codes WHERE event_id = ? AND kind = ?", eventID, kind).Scan(&n)
		for n == 0 {
			if _, err := a.db.Exec("INSERT INTO tr_codes(event_id, kind, code) VALUES(?, ?, ?)", eventID, kind, "T"+randCode(7)); err == nil {
				n = 1
			}
		}
	}
}

// ---- Phase machine -----------------------------------------------------------------------------

// trTasks is the task of each round: "chain" (scan the poster in a row), "puzzle" or "toasts".
// A round that is not listed has no task. The game as played: the Chain every round.
var trTasks = map[int]string{1: "chain", 2: "chain", 3: "chain", 4: "chain", 5: "chain"}

func taskKind(round int) string { return trTasks[round] }

func hasTask(round int) bool { return taskKind(round) != "" }

func (a *App) rewardDue(st *trStateRow) bool {
	switch taskKind(st.Round) {
	case "chain":
		return true
	case "puzzle":
		return a.trResult(st.EventID, st.Round, "puzzleA") == "ok" || a.trResult(st.EventID, st.Round, "puzzleB") == "ok"
	}
	return false
}

func (a *App) oracleAnswers(st *trStateRow) int {
	n := 0
	for _, r := range trOracleRounds {
		if r == st.Round {
			n++
		}
	}
	if n > 0 && a.trResult(st.EventID, st.Round, "toasts") == "ok" {
		n++
	}
	return n
}

// afterTask is the phase that follows the task (or the start of a round without one).
func (a *App) afterTask(st *trStateRow) string {
	if a.rewardDue(st) {
		return PhaseReward
	}
	if a.oracleAnswers(st) > 0 {
		return PhaseOracle
	}
	return PhaseTrial
}

// nextPhase names what the organizer's button leads to (ties and the end of the game aside).
func (a *App) nextPhase(st *trStateRow) (int, string) {
	switch st.Phase {
	case PhaseTask:
		return st.Round, a.afterTask(st)
	case PhaseReward:
		if a.oracleAnswers(st) > 0 {
			return st.Round, PhaseOracle
		}
		return st.Round, PhaseTrial
	case PhaseOracle:
		return st.Round, PhaseTrial
	case PhaseTrial:
		if st.Round >= trRounds {
			return st.Round, PhaseEnded
		}
		return st.Round, PhaseNight
	case PhaseNight:
		if hasTask(st.Round + 1) {
			return st.Round + 1, PhaseTask
		}
		return st.Round + 1, PhaseTrial
	}
	return st.Round, PhaseEnded
}

// enter switches to a phase: stores it, opens its polls and announces it. Callers hold a.mu.
func (a *App) enter(ev *Event, st *trStateRow, phase string) {
	st.Phase, st.StartedAt = phase, now()
	if phase == PhaseTask && taskKind(st.Round) == "chain" {
		st.Need = (len(a.living(ev.ID, SideFaithful)) + 2) / 3
	}
	_, _ = a.db.Exec("UPDATE tr_state SET round = ?, phase = ?, phase_started_at = ?, need = ? WHERE event_id = ?",
		st.Round, st.Phase, st.StartedAt, st.Need, ev.ID)
	switch phase {
	case PhaseTask:
		a.say(ev, "task_"+taskKind(st.Round), st.Round)
	case PhaseReward:
		switch taskKind(st.Round) {
		case "chain":
			a.openPoll(ev.ID, st.Round, PollReveal, nil, false)
			// The fake poll row is always created, so poll ids do not betray a sabotage;
			// after a successful chain it is closed at once.
			status := "✘"
			fake := a.openPoll(ev.ID, st.Round, PollFake, nil, false)
			if a.trResult(ev.ID, st.Round, "chain") == "ok" {
				a.closePoll(&trPoll{ID: fake}, 0)
				status = "✔"
			}
			a.traitorNote(ev, trText(ev.Lang, "board_chain", status, ""))
			a.say(ev, "reward", trText(ev.Lang, "q_reveal"))
		case "puzzle":
			if a.trResult(ev.ID, st.Round, "puzzleA") == "ok" {
				a.openPoll(ev.ID, st.Round, PollRevealTrue, nil, false)
				a.say(ev, "reward", trText(ev.Lang, "q_reveal"))
			}
			if a.trResult(ev.ID, st.Round, "puzzleB") == "ok" {
				a.openPoll(ev.ID, st.Round, PollImmunity, nil, false)
				a.say(ev, "reward", trText(ev.Lang, "q_immunity"))
			}
		}
	case PhaseOracle:
		a.openPoll(ev.ID, st.Round, PollOracle, nil, false)
		a.say(ev, "oracle_open")
	case PhaseTrial:
		a.openPoll(ev.ID, st.Round, PollTrial, nil, false)
		a.say(ev, "trial_open", st.Round)
	case PhaseNight:
		a.openPoll(ev.ID, st.Round, PollMurder, nil, false)
		// The bonus poll row is always created, so poll ids do not betray that somebody is exposed.
		exposed := a.exposed(ev.ID)
		bonus := a.openPoll(ev.ID, st.Round, PollBonus, exposed, false)
		if len(exposed) == 0 {
			a.closePoll(&trPoll{ID: bonus}, 0)
		} else {
			a.traitorNote(ev, trText(ev.Lang, "board_bonus"))
		}
		a.say(ev, "night_open")
	}
	a.trPublish(ev.ID)
	a.push.notify(playerIDs(a.living(ev.ID, "")), "notify.tr")
}

// advance closes the current phase and opens the next one. It returns the new phase.
func (a *App) advance(eventID int64) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	ev, err := loadEvent(a.db, eventID)
	if err != nil {
		return "", err
	}
	st := a.trState(eventID)
	if ev.Mode != ModeTraitors || st.Phase == "" || st.Phase == PhaseEnded {
		return "", errWrongPhase
	}
	switch st.Phase {
	case PhaseTask:
		a.finishTask(ev, st)
		a.enter(ev, st, a.afterTask(st))
	case PhaseReward:
		a.resolveReward(ev, st)
		_, next := a.nextPhase(st)
		a.enter(ev, st, next)
	case PhaseOracle:
		a.resolveOracle(ev, st)
		a.enter(ev, st, PhaseTrial)
	case PhaseTrial:
		if !a.resolveTrial(ev, st) {
			// A runoff was opened: the countdown starts again.
			_, _ = a.db.Exec("UPDATE tr_state SET phase_started_at = ? WHERE event_id = ?", now(), eventID)
			a.trPublish(eventID)
			return PhaseTrial, nil
		}
		if a.checkEnd(ev, st, st.Round >= trRounds) {
			return PhaseEnded, nil
		}
		a.enter(ev, st, PhaseNight)
	case PhaseNight:
		a.resolveNight(ev, st)
		if a.checkEnd(ev, st, false) {
			return PhaseEnded, nil
		}
		a.leak(ev)
		a.verifyAtDawn(ev)
		st.Round++
		if hasTask(st.Round) {
			a.enter(ev, st, PhaseTask)
		} else {
			a.enter(ev, st, a.afterTask(st))
		}
	}
	return st.Phase, nil
}

func (a *App) kill(ev *Event, p *Player, kind string) {
	_, _ = a.db.Exec("UPDATE players SET dead_at = ?, death_kind = ?, paralyzed_until = NULL WHERE id = ?", now(), kind, p.ID)
	a.hub.publishTo(ev.ID, "me", p.ID)
	a.push.notify([]int64{p.ID}, "notify.dead")
}

// resolveTrial closes the trial poll. It returns false when a tie opened a runoff.
func (a *App) resolveTrial(ev *Event, st *trStateRow) bool {
	p := a.openPollOf(ev.ID, PollTrial)
	if p == nil {
		return true
	}
	ranked, counts := a.tally(p)
	if len(ranked) == 0 {
		a.closePoll(p, 0)
		a.say(ev, "trial_none")
		return true
	}
	var tied []int64
	for _, id := range ranked {
		if counts[id] == counts[ranked[0]] {
			tied = append(tied, id)
		}
	}
	if len(tied) > 1 && !p.Runoff {
		a.closePoll(p, 0)
		a.openPoll(ev.ID, st.Round, PollTrial, tied, true)
		a.say(ev, "trial_tie", a.tallyText(ranked, counts))
		return false
	}
	a.closePoll(p, ranked[0])
	victim, err := loadPlayer(a.db, "id = ?", ranked[0])
	if err != nil {
		return true
	}
	a.kill(ev, victim, "executed")
	a.say(ev, "executed", a.tallyText(ranked, counts), victim.RealName, victim.AgentName, sideWord(ev.Lang, victim.Side, false))
	return true
}

func (a *App) tallyText(ranked []int64, counts map[int64]int) string {
	var parts []string
	for _, id := range ranked {
		var name string
		_ = a.db.QueryRow("SELECT real_name FROM players WHERE id = ?", id).Scan(&name)
		parts = append(parts, fmt.Sprintf("%s %d", name, counts[id]))
	}
	return strings.Join(parts, ", ")
}

func (a *App) immune(eventID int64, round int, playerID int64) bool {
	var n int
	_ = a.db.QueryRow("SELECT COUNT(*) FROM tr_immunity WHERE event_id = ? AND round = ? AND player_id = ?", eventID, round, playerID).Scan(&n)
	return n > 0
}

func (a *App) resolveNight(ev *Event, st *trStateRow) {
	a.resolveMurder(ev, st)
	a.resolveBonus(ev, st)
}

// resolveBonus kills the faithful the traitors picked among those who showed them their identity.
// Without a vote nobody dies.
func (a *App) resolveBonus(ev *Event, st *trStateRow) {
	p := a.openPollOf(ev.ID, PollBonus)
	if p == nil {
		return
	}
	ranked, _ := a.tally(p)
	if len(ranked) == 0 {
		a.closePoll(p, 0)
		return
	}
	a.closePoll(p, ranked[0])
	victim, err := loadPlayer(a.db, "id = ?", ranked[0])
	if err != nil || !victim.Alive() {
		return
	}
	if a.immune(ev.ID, st.Round, victim.ID) {
		a.traitorNote(ev, trText(ev.Lang, "board_failed"))
		return
	}
	a.kill(ev, victim, "murdered")
	a.say(ev, "murdered_bonus", victim.RealName, victim.AgentName)
}

func (a *App) resolveMurder(ev *Event, st *trStateRow) {
	p := a.openPollOf(ev.ID, PollMurder)
	if p == nil {
		return
	}
	ranked, _ := a.tally(p)
	if len(ranked) == 0 {
		a.closePoll(p, 0)
		a.say(ev, "night_quiet")
		return
	}
	a.closePoll(p, ranked[0])
	victim, err := loadPlayer(a.db, "id = ?", ranked[0])
	if err != nil || !victim.Alive() {
		a.say(ev, "night_quiet")
		return
	}
	if a.immune(ev.ID, st.Round, victim.ID) {
		a.say(ev, "night_quiet")
		a.traitorNote(ev, trText(ev.Lang, "board_failed"))
		return
	}
	a.kill(ev, victim, "murdered")
	a.say(ev, "murdered", victim.RealName, victim.AgentName)
}

// leak publishes the agent name of one living traitor that has not been named yet. Only so many
// clues come that trUnleaked traitors stay unnamed for the whole game.
func (a *App) leak(ev *Event) {
	var done int
	_ = a.db.QueryRow("SELECT COUNT(*) FROM tr_leaks WHERE event_id = ?", ev.ID).Scan(&done)
	if done >= len(a.allTraitors(ev.ID))-trUnleaked {
		return
	}
	var pool []*Player
	for _, p := range a.living(ev.ID, SideTraitor) {
		var n int
		_ = a.db.QueryRow("SELECT COUNT(*) FROM tr_leaks WHERE event_id = ? AND player_id = ?", ev.ID, p.ID).Scan(&n)
		if n == 0 {
			pool = append(pool, p)
		}
	}
	if len(pool) == 0 {
		return
	}
	p := pool[rand.IntN(len(pool))]
	_, _ = a.db.Exec("INSERT INTO tr_leaks(event_id, player_id) VALUES(?, ?)", ev.ID, p.ID)
	a.say(ev, "leak", p.AgentName)
}

// checkEnd ends the game when one side has won; final is true after the last trial.
func (a *App) checkEnd(ev *Event, st *trStateRow, final bool) bool {
	tr, fa := len(a.living(ev.ID, SideTraitor)), len(a.living(ev.ID, SideFaithful))
	winner := ""
	switch {
	case tr == 0:
		winner = SideFaithful
	case tr >= fa || final:
		winner = SideTraitor
	}
	if winner == "" {
		return false
	}
	a.endTraitors(ev, st, winner)
	return true
}

func (a *App) endTraitors(ev *Event, st *trStateRow, winner string) {
	st.Phase, st.Winner = PhaseEnded, winner
	_, _ = a.db.Exec("UPDATE tr_state SET phase = ?, winner = ?, phase_started_at = ? WHERE event_id = ?", PhaseEnded, winner, now(), ev.ID)
	_, _ = a.db.Exec("UPDATE tr_polls SET status = 'closed' WHERE event_id = ? AND status = 'open'", ev.ID)
	_, _ = a.db.Exec("UPDATE events SET phase = 'ended' WHERE id = ?", ev.ID)
	var names []string
	for _, t := range a.allTraitors(ev.ID) {
		names = append(names, fmt.Sprintf("%s (%s)", t.RealName, t.AgentName))
	}
	key := "end_faithful"
	if winner == SideTraitor {
		key = "end_traitors"
	}
	a.say(ev, key, strings.Join(names, ", "))
	a.trPublish(ev.ID)
	a.hub.publish(ev.ID, "event", nil)
	a.hub.publish(ev.ID, "me", nil)
	a.notifyAll(ev.ID, "notify.phase")
}

func (a *App) allTraitors(eventID int64) []*Player {
	all, _ := loadPlayers(a.db, eventID)
	var out []*Player
	for _, p := range all {
		if p.Side == SideTraitor {
			out = append(out, p)
		}
	}
	return out
}

// ---- Player API: state -------------------------------------------------------------------------

func (a *App) handleTrState(w http.ResponseWriter, r *http.Request, p *Player) {
	ev, err := loadEvent(a.db, p.EventID)
	if err != nil || ev.Mode != ModeTraitors {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	resp := a.publicState(ev)
	st := a.trState(ev.ID)
	resp["task"] = a.taskView(st, p)
	var shieldUsed bool
	_ = a.db.QueryRow("SELECT medic_shield_used FROM players WHERE id = ?", p.ID).Scan(&shieldUsed)
	resp["shieldUsed"] = shieldUsed
	resp["identity"] = a.identityView(p)
	resp["known"] = a.knownView(p)
	writeJSON(w, http.StatusOK, resp)
}

// publicState is what everybody (and the projector) may know. The living are listed by real name,
// the agents by agent name; the two lists are sorted independently so they cannot be matched.
func (a *App) publicState(ev *Event) map[string]any {
	st := a.trState(ev.ID)
	players, _ := loadPlayers(a.db, ev.ID)
	type liveP struct {
		ID       int64  `json:"id"`
		RealName string `json:"realName"`
		Verified bool   `json:"verified,omitempty"`
	}
	type agentV struct {
		Key       string `json:"ak"`
		AgentName string `json:"agentName"`
		Alive     bool   `json:"alive"`
	}
	alive, agents, dead := []liveP{}, []agentV{}, []map[string]any{}
	sorted := append([]*Player{}, players...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].RealName < sorted[j].RealName })
	for _, p := range sorted {
		if p.Alive() {
			alive = append(alive, liveP{p.ID, p.RealName, a.verified(p.ID)})
			continue
		}
		d := map[string]any{"id": p.ID, "realName": p.RealName, "agentName": p.AgentName, "kind": p.DeathKind, "at": p.DeadAt}
		if p.DeathKind == "executed" || st.Phase == PhaseEnded {
			d["side"] = p.Side
		}
		dead = append(dead, d)
	}
	sort.Slice(dead, func(i, j int) bool { return dead[i]["at"].(int64) < dead[j]["at"].(int64) })
	for _, p := range players {
		agents = append(agents, agentV{p.AgentCode, p.AgentName, p.Alive()})
	}
	sort.Slice(agents, func(i, j int) bool { return agents[i].AgentName < agents[j].AgentName })

	leaks := []string{}
	rows, err := a.db.Query("SELECT p.agent_name FROM tr_leaks l JOIN players p ON p.id = l.player_id WHERE l.event_id = ? ORDER BY p.agent_name", ev.ID)
	if err == nil {
		for rows.Next() {
			var n string
			if rows.Scan(&n) == nil {
				leaks = append(leaks, n)
			}
		}
		rows.Close()
	}
	resp := map[string]any{
		"round": st.Round, "rounds": trRounds, "phase": st.Phase, "phaseStartedAt": st.StartedAt,
		"phaseSeconds": trPhaseSeconds[st.Phase], "alive": alive, "dead": dead, "agents": agents, "leaks": leaks, "abilities": trAbilities, "now": now(),
	}
	if st.Phase == PhaseEnded {
		resp["winner"] = st.Winner
		list := []map[string]string{}
		for _, t := range a.allTraitors(ev.ID) {
			list = append(list, map[string]string{"realName": t.RealName, "agentName": t.AgentName})
		}
		resp["traitors"] = list
	}
	return resp
}

// ---- Admin -------------------------------------------------------------------------------------

func (a *App) handleAdminTraitorsStart(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	if !okID {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	var body struct {
		Traitors    int `json:"traitors"`
		ShowPercent int `json:"showPercent"`
	}
	_ = readJSON(r, &body)
	err := a.startTraitors(id, body.Traitors)
	if err == nil && body.ShowPercent > 0 && body.ShowPercent <= 100 {
		_, _ = a.db.Exec("UPDATE tr_state SET show_percent = ? WHERE event_id = ?", body.ShowPercent, id)
	}
	switch {
	case errors.Is(err, errWrongPhase):
		writeErr(w, http.StatusConflict, "wrong_phase")
	case errors.Is(err, errFewPlayers):
		writeErr(w, http.StatusBadRequest, "few_players")
	case err != nil:
		writeErr(w, http.StatusInternalServerError, err.Error())
	default:
		ok(w)
	}
}

func (a *App) handleAdminTraitorsNext(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	if !okID {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	phase, err := a.advance(id)
	if errors.Is(err, errWrongPhase) {
		writeErr(w, http.StatusConflict, "wrong_phase")
		return
	} else if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"phase": phase})
}

// handleAdminTraitors returns the whole truth for the organizer's control page.
func (a *App) handleAdminTraitors(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	if !okID {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	ev, err := loadEvent(a.db, id)
	if err != nil || ev.Mode != ModeTraitors {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	a.ensureCodes(id)
	st := a.trState(id)
	players, _ := loadPlayers(a.db, id)
	list := []map[string]any{}
	for _, p := range players {
		roles, _ := loadRoles(a.db, p.ID)
		var role string
		if len(roles) > 0 {
			role = roles[0].Role
		}
		var shield, joined bool
		var pref string
		_ = a.db.QueryRow("SELECT medic_shield_used, side_pref, joined_at IS NOT NULL FROM players WHERE id = ?", p.ID).Scan(&shield, &pref, &joined)
		list = append(list, map[string]any{
			"id": p.ID, "realName": p.RealName, "agentName": p.AgentName, "side": p.Side, "ability": role,
			"alive": p.Alive(), "deathKind": p.DeathKind, "paralyzedUntil": p.ParalyzedUntil, "shieldUsed": shield,
			"immune": a.immune(id, st.Round, p.ID), "pref": pref, "token": p.Token, "joined": joined,
			"seenBy": a.seenBy(p.ID), "verified": a.verified(p.ID),
		})
	}
	codes := map[string]string{}
	rows, err := a.db.Query("SELECT kind, code FROM tr_codes WHERE event_id = ?", id)
	if err == nil {
		for rows.Next() {
			var k, c string
			if rows.Scan(&k, &c) == nil {
				codes[k] = c
			}
		}
		rows.Close()
	}
	results := []map[string]any{}
	rows, err = a.db.Query("SELECT round, key, value FROM tr_results WHERE event_id = ? ORDER BY round, key", id)
	if err == nil {
		for rows.Next() {
			var round int
			var k, v string
			if rows.Scan(&round, &k, &v) == nil {
				results = append(results, map[string]any{"round": round, "key": k, "value": v})
			}
		}
		rows.Close()
	}
	notes := map[string]string{}
	rows, err = a.db.Query("SELECT kind, note FROM tr_notes WHERE event_id = ?", id)
	if err == nil {
		for rows.Next() {
			var k, v string
			if rows.Scan(&k, &v) == nil {
				notes[k] = v
			}
		}
		rows.Close()
	}
	nr, np := a.nextPhase(st)
	writeJSON(w, http.StatusOK, map[string]any{
		"event": ev, "state": st, "players": list, "codes": codes, "notes": notes, "results": results,
		"polls": a.adminPolls(id), "task": a.adminTask(st), "next": map[string]any{"round": nr, "phase": np},
		"defaultTraitors": defaultTraitors(len(players)), "tasks": trTasks, "abilities": trAbilities, "showPercent": a.showPercent(id), "showNeeded": a.showNeeded(id), "exposed": a.exposed(id), "phaseSeconds": trPhaseSeconds[st.Phase], "now": now(),
	})
}

// handleAdminPref records which side a player would like to play. Only the organizer ever sees it.
func (a *App) handleAdminPref(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	var body struct {
		Pref string `json:"pref"`
	}
	if !okID || readJSON(r, &body) != nil || (body.Pref != "" && body.Pref != SideTraitor && body.Pref != SideFaithful) {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	if _, err := a.db.Exec("UPDATE players SET side_pref = ? WHERE id = ?", body.Pref, id); err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	ok(w)
}

func (a *App) handleAdminTraitorsNote(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	var body struct {
		Kind string `json:"kind"`
		Note string `json:"note"`
	}
	if !okID || readJSON(r, &body) != nil || body.Kind == "" || len(body.Kind) > 20 || len(body.Note) > 300 {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	if _, err := a.db.Exec(`INSERT INTO tr_notes(event_id, kind, note) VALUES(?, ?, ?)
		ON CONFLICT(event_id, kind) DO UPDATE SET note = excluded.note`, id, body.Kind, strings.TrimSpace(body.Note)); err != nil {
		writeErr(w, http.StatusInternalServerError, "db")
		return
	}
	ok(w)
}

// handleAdminLife lets the organizer fix mistakes: kill or revive a player by hand.
func (a *App) handleAdminLife(w http.ResponseWriter, r *http.Request) {
	id, okID := pathID(r, "id")
	if !okID {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	var body struct {
		Alive bool   `json:"alive"`
		Kind  string `json:"kind"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	p, err := loadPlayer(a.db, "id = ?", id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	if body.Alive {
		_, _ = a.db.Exec("UPDATE players SET dead_at = NULL, death_kind = NULL WHERE id = ?", id)
	} else {
		// Taken out by the organizer: recorded as such, the side stays secret until the end.
		kind := "removed"
		if body.Kind == "murdered" || body.Kind == "executed" {
			kind = body.Kind
		}
		_, _ = a.db.Exec("UPDATE players SET dead_at = ?, death_kind = ? WHERE id = ?", now(), kind, id)
	}
	a.hub.publishTo(p.EventID, "me", p.ID)
	a.trPublish(p.EventID)
	ok(w)
}
