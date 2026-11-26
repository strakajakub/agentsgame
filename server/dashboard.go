package main

import (
	"net/http"
	"sort"
	"strings"
)

// ---- HQ dashboard: how the game and its economy are going --------------------------------------

// flowCategory maps a ledger line that enters or leaves the game (bank ↔ players) to a category.
func flowCategory(fromBank bool, note string) string {
	if fromBank {
		switch {
		case note == "start":
			return "start"
		case strings.HasPrefix(note, "mise: "):
			return "missions"
		case note == "nahlášení jedu" || note == "dopadení vraha":
			return "bounties"
		case note == "léčba":
			return "medic"
		case note == "pomoc Ústředí":
			return "aid"
		case note == "prémie za fragmenty":
			return "final_bonus"
		}
		return "admin"
	}
	switch note {
	case "jed":
		return "stickers"
	case "křivé obvinění":
		return "false_accusations"
	case "hack":
		return "hacker"
	case "analýza":
		return "analyst"
	case "padělek":
		return "forger"
	case "prověrka":
		return "counterintel"
	}
	return "admin"
}

type dashFaction struct {
	ID            int64  `json:"id"`
	Key           string `json:"key"`
	NameCS        string `json:"nameCs"`
	NameEN        string `json:"nameEn"`
	Independent   bool   `json:"independent"`
	Members       int    `json:"members"`
	Treasury      int64  `json:"treasury"`
	Wallets       int64  `json:"wallets"`
	Total         int64  `json:"total"`
	MissionIncome int64  `json:"missionIncome"`
	MissionsDone  int    `json:"missionsDone"`
	Fragments     int    `json:"fragments"`
	Spent         int64  `json:"spent"`   // abilities and fines paid by members to the bank
	PaidOut       int64  `json:"paidOut"` // chief payouts from the treasury to wallets
	Paralyzed     int    `json:"paralyzed"`
	Convicted     int    `json:"convicted"`
}

type dashFlow struct {
	Category string `json:"category"`
	Dir      string `json:"dir"` // in = minted by HQ, out = burned
	Amount   int64  `json:"amount"`
	Count    int    `json:"count"`
}

type ledgerRow struct {
	fromKind, toKind string
	fromID, toID     int64
	amount           int64
	note             string
	at               int64
}

func (a *App) handleAdminDashboard(w http.ResponseWriter, r *http.Request) {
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
	t := now()
	factions, _ := loadFactions(a.db, id)
	players, _ := loadPlayers(a.db, id)

	// Factions and independents ("team" key = faction id; independents share the independent faction's id).
	dfs := map[int64]*dashFaction{}
	order := []int64{}
	for _, f := range factions {
		dfs[f.ID] = &dashFaction{ID: f.ID, Key: f.Key, NameCS: f.NameCS, NameEN: f.NameEN, Independent: f.Independent}
		if !f.Independent {
			dfs[f.ID].Treasury = f.Treasury
		}
		order = append(order, f.ID)
	}
	playerFaction := map[int64]int64{}
	names := map[int64]*Player{}
	var convicted = map[int64]bool{}
	if rows, err := a.db.Query("SELECT id FROM players WHERE event_id = ? AND convicted_assassin = 1", id); err == nil {
		for rows.Next() {
			var pid int64
			if rows.Scan(&pid) == nil {
				convicted[pid] = true
			}
		}
		rows.Close()
	}
	paralyzedNow := 0
	for _, p := range players {
		names[p.ID] = p
		playerFaction[p.ID] = p.FactionID
		if df := dfs[p.FactionID]; df != nil {
			df.Members++
			df.Wallets += p.Wallet
			if p.Paralyzed() {
				df.Paralyzed++
			}
			if convicted[p.ID] {
				df.Convicted++
			}
		}
		if p.Paralyzed() {
			paralyzedNow++
		}
	}
	for _, df := range dfs {
		df.Total = df.Treasury + df.Wallets
	}

	// Ledger: flows, per-faction income and spending, and the score timeline.
	var ledger []ledgerRow
	if rows, err := a.db.Query(`SELECT from_kind, COALESCE(from_id, 0), to_kind, COALESCE(to_id, 0), amount, note, created_at
		FROM ledger WHERE event_id = ? ORDER BY id`, id); err == nil {
		for rows.Next() {
			var l ledgerRow
			if rows.Scan(&l.fromKind, &l.fromID, &l.toKind, &l.toID, &l.amount, &l.note, &l.at) == nil {
				ledger = append(ledger, l)
			}
		}
		rows.Close()
	}
	flows := map[string]*dashFlow{}
	var minted, burned, payouts, p2p int64
	var p2pCount int
	teamOf := func(kind string, kid int64) int64 {
		if kind == "treasury" {
			return kid
		}
		if kind == "wallet" {
			return playerFaction[kid]
		}
		return 0
	}
	for _, l := range ledger {
		switch {
		case l.fromKind == "bank":
			minted += l.amount
			cat := flowCategory(true, l.note)
			key := "in:" + cat
			if flows[key] == nil {
				flows[key] = &dashFlow{Category: cat, Dir: "in"}
			}
			flows[key].Amount += l.amount
			flows[key].Count++
			if cat == "missions" {
				if df := dfs[teamOf(l.toKind, l.toID)]; df != nil {
					df.MissionIncome += l.amount
				}
			}
		case l.toKind == "bank":
			burned += l.amount
			cat := flowCategory(false, l.note)
			key := "out:" + cat
			if flows[key] == nil {
				flows[key] = &dashFlow{Category: cat, Dir: "out"}
			}
			flows[key].Amount += l.amount
			flows[key].Count++
			if df := dfs[teamOf(l.fromKind, l.fromID)]; df != nil && cat != "admin" {
				df.Spent += l.amount
			}
		case l.fromKind == "treasury" && l.toKind == "wallet":
			payouts += l.amount
			if df := dfs[l.fromID]; df != nil {
				df.PaidOut += l.amount
			}
		case l.fromKind == "wallet" && l.toKind == "wallet":
			p2p += l.amount
			p2pCount++
		}
	}
	flowList := []dashFlow{}
	for _, f := range flows {
		flowList = append(flowList, *f)
	}
	sort.Slice(flowList, func(i, j int) bool {
		if flowList[i].Dir != flowList[j].Dir {
			return flowList[i].Dir == "in"
		}
		return flowList[i].Amount > flowList[j].Amount
	})

	// Timeline: replay the ledger and sample every team's fortune.
	type point struct {
		T      int64           `json:"t"`
		Totals map[int64]int64 `json:"totals"`
	}
	timeline := []point{}
	if len(ledger) > 0 {
		start := ledger[0].at
		span := t - start
		step := int64(60)
		if span/step > 150 {
			step = span / 150
		}
		totals := map[int64]int64{}
		i := 0
		for tt := start; ; {
			for ; i < len(ledger) && ledger[i].at <= tt; i++ {
				l := ledger[i]
				if team := teamOf(l.fromKind, l.fromID); team != 0 {
					totals[team] -= l.amount
				}
				if team := teamOf(l.toKind, l.toID); team != 0 {
					totals[team] += l.amount
				}
			}
			c := map[int64]int64{}
			for _, fid := range order {
				c[fid] = totals[fid]
			}
			timeline = append(timeline, point{T: tt, Totals: c})
			if tt >= t {
				break
			}
			tt = min(tt+step, t)
		}
	}

	// Missions.
	var missionsTotal, missionsReleased, claimsPending, claimsDone int
	_ = a.db.QueryRow("SELECT COUNT(*), COALESCE(SUM(hidden = 0 AND act <= ?), 0) FROM missions WHERE event_id = ?", ev.Act, id).Scan(&missionsTotal, &missionsReleased)
	_ = a.db.QueryRow("SELECT COALESCE(SUM(status = 'pending'), 0), COALESCE(SUM(status = 'approved'), 0) FROM mission_claims WHERE event_id = ?", id).Scan(&claimsPending, &claimsDone)
	if rows, err := a.db.Query(`SELECT COALESCE(c.faction_id, p.faction_id), m.tag FROM mission_claims c
		JOIN missions m ON m.id = c.mission_id JOIN players p ON p.id = c.player_id
		WHERE c.event_id = ? AND c.status = 'approved'`, id); err == nil {
		for rows.Next() {
			var fid int64
			var tag string
			if rows.Scan(&fid, &tag) == nil {
				if df := dfs[fid]; df != nil {
					df.MissionsDone++
					if tag == "fragment" {
						df.Fragments++
					}
				}
			}
		}
		rows.Close()
	}

	// Abilities.
	type abilityStat struct {
		Ability string         `json:"ability"`
		Count   int            `json:"count"`
		Results map[string]int `json:"results"`
	}
	abilityMap := map[string]*abilityStat{}
	var uses15 int
	if rows, err := a.db.Query("SELECT ability, result, created_at FROM ability_uses WHERE event_id = ?", id); err == nil {
		for rows.Next() {
			var ab, res string
			var at int64
			if rows.Scan(&ab, &res, &at) == nil {
				s := abilityMap[ab]
				if s == nil {
					s = &abilityStat{Ability: ab, Results: map[string]int{}}
					abilityMap[ab] = s
				}
				s.Count++
				if res != "" {
					s.Results[res]++
				}
				if at > t-15*60 {
					uses15++
				}
			}
		}
		rows.Close()
	}
	abilities := []abilityStat{}
	usesTotal := 0
	for _, s := range abilityMap {
		abilities = append(abilities, *s)
		usesTotal += s.Count
	}
	sort.Slice(abilities, func(i, j int) bool { return abilities[i].Count > abilities[j].Count })

	// Recent activity (HQ sees everything, with names).
	type activity struct {
		At            int64  `json:"at"`
		Ability       string `json:"ability"`
		Result        string `json:"result"`
		Actor         string `json:"actor"`
		ActorFaction  int64  `json:"actorFactionId"`
		Target        string `json:"target,omitempty"`
		TargetFaction int64  `json:"targetFactionId,omitempty"`
	}
	recent := []activity{}
	if rows, err := a.db.Query(`SELECT created_at, ability, result, actor_id, COALESCE(target_id, 0), COALESCE(target_faction_id, 0)
		FROM ability_uses WHERE event_id = ? ORDER BY id DESC LIMIT 40`, id); err == nil {
		for rows.Next() {
			var x activity
			var actor, target int64
			if rows.Scan(&x.At, &x.Ability, &x.Result, &actor, &target, &x.TargetFaction) == nil {
				if p := names[actor]; p != nil {
					x.Actor, x.ActorFaction = p.AgentName, p.FactionID
				}
				if p := names[target]; p != nil {
					x.Target = p.AgentName
				}
				recent = append(recent, x)
			}
		}
		rows.Close()
	}

	// HQ log: fired beats and triggers.
	type hqItem struct {
		At   int64  `json:"at"`
		Kind string `json:"kind"` // beat | trigger
		Text string `json:"text"`
	}
	hq := []hqItem{}
	if rows, err := a.db.Query("SELECT fired_at, body FROM story_beats WHERE event_id = ? AND fired_at IS NOT NULL", id); err == nil {
		for rows.Next() {
			var x hqItem
			if rows.Scan(&x.At, &x.Text) == nil {
				x.Kind = "beat"
				hq = append(hq, x)
			}
		}
		rows.Close()
	}
	if rows, err := a.db.Query("SELECT fired_at, key FROM triggers_fired WHERE event_id = ?", id); err == nil {
		for rows.Next() {
			var x hqItem
			if rows.Scan(&x.At, &x.Text) == nil {
				x.Kind = "trigger"
				hq = append(hq, x)
			}
		}
		rows.Close()
	}
	sort.Slice(hq, func(i, j int) bool { return hq[i].At > hq[j].At })

	// Wallet extremes.
	type walletRow struct {
		AgentName string `json:"agentName"`
		RealName  string `json:"realName"`
		FactionID int64  `json:"factionId"`
		Wallet    int64  `json:"wallet"`
	}
	ws := []walletRow{}
	for _, p := range players {
		ws = append(ws, walletRow{p.AgentName, p.RealName, p.FactionID, p.Wallet})
	}
	sort.Slice(ws, func(i, j int) bool { return ws[i].Wallet > ws[j].Wallet })
	richest := ws[:min(5, len(ws))]
	poorest := []walletRow{}
	for i := len(ws) - 1; i >= 0 && len(poorest) < 5; i-- {
		poorest = append(poorest, ws[i])
	}

	var wallets, treasuries int64
	fl := []*dashFaction{}
	for _, fid := range order {
		df := dfs[fid]
		wallets += df.Wallets
		treasuries += df.Treasury
		fl = append(fl, df)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"event": ev, "actNames": ev.ActNames(), "now": t,
		"kpis": map[string]any{
			"supply": wallets + treasuries, "wallets": wallets, "treasuries": treasuries,
			"minted": minted, "burned": burned, "payouts": payouts, "transfers": p2p, "transferCount": p2pCount,
			"players": len(players), "paralyzed": paralyzedNow,
			"missionsTotal": missionsTotal, "missionsReleased": missionsReleased, "claimsPending": claimsPending, "claimsDone": claimsDone,
			"abilityUses": usesTotal, "abilityUses15m": uses15,
		},
		"factions": fl, "flows": flowList, "timeline": timeline, "abilities": abilities,
		"recent": recent, "hq": hq, "richest": richest, "poorest": poorest,
	})
}
