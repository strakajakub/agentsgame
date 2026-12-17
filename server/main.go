package main

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"embed"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path"
	"strings"
	"sync"
	"time"
)

//go:embed all:static
var staticFS embed.FS

type App struct {
	db            *sql.DB
	hub           *Hub
	push          *Push
	mu            sync.Mutex // serializes game-state changes (money, locking)
	adminPassword string
	adminSessions sync.Map // token -> expiry (int64)
	wsOrigins     []string
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	addr := env("ADDR", ":8080")
	dbPath := env("DB_PATH", "agentgame.db")
	publicURL := env("PUBLIC_URL", "http://localhost:8080")
	adminPassword := os.Getenv("ADMIN_PASSWORD")
	if adminPassword == "" {
		adminPassword = "admin"
		log.Printf("WARNING: ADMIN_PASSWORD not set, using 'admin' (development only)")
	}

	db, err := openDB(dbPath)
	if err != nil {
		log.Fatalf("db: %v", err)
	}
	push, err := newPush(db, publicURL)
	if err != nil {
		log.Fatalf("push: %v", err)
	}
	origins := []string{"localhost:*", "127.0.0.1:*"}
	if host := strings.TrimPrefix(strings.TrimPrefix(publicURL, "https://"), "http://"); host != "" {
		origins = append(origins, strings.TrimSuffix(host, "/"))
	}
	app := &App{db: db, hub: newHub(), push: push, adminPassword: adminPassword, wsOrigins: origins}

	mux := http.NewServeMux()
	app.routes(mux)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	go app.scheduler(ctx)

	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	log.Printf("Agent game listening on %s (public URL %s)", addr, publicURL)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

func (a *App) routes(mux *http.ServeMux) {
	// Player
	mux.HandleFunc("POST /api/login", a.handleLogin)
	mux.HandleFunc("POST /api/logout", a.handleLogout)
	mux.HandleFunc("GET /api/me", a.withPlayer(a.handleMe))
	mux.HandleFunc("POST /api/me/lang", a.withPlayer(a.handleSetLang))
	mux.HandleFunc("GET /api/selection", a.withPlayer(a.handleSelection))
	mux.HandleFunc("POST /api/selection/apply", a.withPlayer(a.handleApply))
	mux.HandleFunc("POST /api/selection/vote", a.withPlayer(a.handleVote))
	mux.HandleFunc("GET /api/agents", a.withPlayer(a.handleAgents))
	mux.HandleFunc("GET /api/faction", a.withPlayer(a.handleFaction))
	mux.HandleFunc("GET /api/faction/{id}/messages", a.withPlayer(a.handleFactionMessages))
	mux.HandleFunc("POST /api/faction/{id}/messages", a.withPlayer(a.handlePostFactionMessage))
	mux.HandleFunc("GET /api/public", a.withPlayer(a.handlePlayerPublic))
	mux.HandleFunc("POST /api/public", a.withPlayer(a.handlePostPublic))
	mux.HandleFunc("GET /api/money", a.withPlayer(a.handleMoney))
	mux.HandleFunc("POST /api/money/transfer", a.withPlayer(a.handleTransfer))
	mux.HandleFunc("POST /api/chief/payout", a.withPlayer(a.handlePayout))
	mux.HandleFunc("POST /api/chief/plant", a.withPlayer(a.handlePlant))
	mux.HandleFunc("GET /api/players", a.withPlayer(a.handlePlayers))
	mux.HandleFunc("GET /api/abilities", a.withPlayer(a.handleAbilities))
	mux.HandleFunc("POST /api/scan", a.withPlayer(a.handleScan))
	mux.HandleFunc("POST /api/sticker/resolve", a.withPlayer(a.handleStickerResolve))
	mux.HandleFunc("POST /api/accuse", a.withPlayer(a.handleAccuse))
	mux.HandleFunc("POST /api/seduce", a.withPlayer(a.handleSeduce))
	mux.HandleFunc("POST /api/seduced", a.withPlayer(a.handleSeduced))
	mux.HandleFunc("POST /api/hack", a.withPlayer(a.handleHack))
	mux.HandleFunc("POST /api/analyze", a.withPlayer(a.handleAnalyze))
	mux.HandleFunc("POST /api/heal", a.withPlayer(a.handleHeal))
	mux.HandleFunc("POST /api/protect", a.withPlayer(a.handleProtect))
	mux.HandleFunc("POST /api/counterintel/reveal", a.withPlayer(a.handleReveal))
	mux.HandleFunc("POST /api/forge", a.withPlayer(a.handleForge))
	mux.HandleFunc("GET /api/missions", a.withPlayer(a.handleMissions))
	mux.HandleFunc("POST /api/missions/{id}/claim", a.withPlayer(a.handleClaimMission))
	mux.HandleFunc("GET /api/push/key", a.handlePushKey)
	mux.HandleFunc("POST /api/push/subscribe", a.withPlayer(a.handlePushSubscribe))

	// Public (no login): Veřejná and the projected screen
	mux.HandleFunc("GET /api/events/{id}/public", a.handleEventPublic)
	mux.HandleFunc("POST /api/events/{id}/public", a.handleGuestPost)
	mux.HandleFunc("GET /api/events/{id}/screen", a.handleScreen)

	// Admin (Řídicí)
	mux.HandleFunc("POST /api/admin/login", a.handleAdminLogin)
	mux.HandleFunc("GET /api/admin/events", a.withAdmin(a.handleAdminEvents))
	mux.HandleFunc("POST /api/admin/events", a.withAdmin(a.handleAdminCreateEvent))
	mux.HandleFunc("GET /api/admin/events/{id}", a.withAdmin(a.handleAdminEvent))
	mux.HandleFunc("POST /api/admin/events/{id}/players", a.withAdmin(a.handleAdminAddPlayers))
	mux.HandleFunc("POST /api/admin/events/{id}/phase", a.withAdmin(a.handleAdminPhase))
	mux.HandleFunc("POST /api/admin/events/{id}/lock", a.withAdmin(a.handleAdminLock))
	mux.HandleFunc("POST /api/admin/events/{id}/announce", a.withAdmin(a.handleAdminAnnounce))
	mux.HandleFunc("POST /api/admin/messages/{id}/moderate", a.withAdmin(a.handleAdminModerate))
	mux.HandleFunc("DELETE /api/admin/players/{id}", a.withAdmin(a.handleAdminDeletePlayer))
	mux.HandleFunc("POST /api/admin/players/{id}/money", a.withAdmin(a.handleAdminPlayerMoney))
	mux.HandleFunc("POST /api/admin/players/{id}/paralyze", a.withAdmin(a.handleAdminParalyze))
	mux.HandleFunc("POST /api/admin/factions/{id}/money", a.withAdmin(a.handleAdminFactionMoney))
	mux.HandleFunc("GET /api/admin/events/{id}/stickers", a.withAdmin(a.handleAdminStickers))
	mux.HandleFunc("POST /api/admin/events/{id}/stickers", a.withAdmin(a.handleAdminCreateStickers))
	mux.HandleFunc("GET /api/admin/events/{id}/story", a.withAdmin(a.handleAdminStory))
	mux.HandleFunc("GET /api/admin/events/{id}/config", a.withAdmin(a.handleAdminExportConfig))
	mux.HandleFunc("POST /api/admin/events/{id}/config", a.withAdmin(a.handleAdminImportConfig))
	mux.HandleFunc("POST /api/admin/events/{id}/act", a.withAdmin(a.handleAdminAct))
	mux.HandleFunc("POST /api/admin/events/{id}/beats", a.withAdmin(a.handleAdminSaveBeat))
	mux.HandleFunc("DELETE /api/admin/beats/{id}", a.withAdmin(a.handleAdminDeleteBeat))
	mux.HandleFunc("POST /api/admin/beats/{id}/fire", a.withAdmin(a.handleAdminFireBeat))
	mux.HandleFunc("POST /api/admin/events/{id}/missions", a.withAdmin(a.handleAdminSaveMission))
	mux.HandleFunc("DELETE /api/admin/missions/{id}", a.withAdmin(a.handleAdminDeleteMission))
	mux.HandleFunc("POST /api/admin/claims/{id}", a.withAdmin(a.handleAdminClaim))
	mux.HandleFunc("GET /api/admin/events/{id}/dashboard", a.withAdmin(a.handleAdminDashboard))

	// traitors mode
	mux.HandleFunc("GET /api/t/state", a.withPlayer(a.handleTrState))
	mux.HandleFunc("GET /api/t/polls", a.withPlayer(a.handleTrPolls))
	mux.HandleFunc("POST /api/t/polls/{id}/vote", a.withPlayer(a.handleTrVote))
	mux.HandleFunc("POST /api/t/show", a.withPlayer(a.handleShowCode))
	mux.HandleFunc("DELETE /api/t/show", a.withPlayer(a.handleShowRevoke))
	mux.HandleFunc("POST /api/t/pose", a.withPlayer(a.handlePose))
	mux.HandleFunc("POST /api/t/toast", a.withPlayer(a.handleTrToast))
	mux.HandleFunc("POST /api/t/shield", a.withPlayer(a.handleShield))
	mux.HandleFunc("GET /api/t/dm", a.withPlayer(a.handleDMThreads))
	mux.HandleFunc("GET /api/t/dm/{ak}", a.withPlayer(a.handleDMGet))
	mux.HandleFunc("POST /api/t/dm/{ak}", a.withPlayer(a.handleDMPost))
	mux.HandleFunc("GET /api/t/traitors/messages", a.withPlayer(a.handleTraitorBoard))
	mux.HandleFunc("POST /api/t/traitors/messages", a.withPlayer(a.handleTraitorBoardPost))
	mux.HandleFunc("POST /api/admin/events/{id}/traitors/start", a.withAdmin(a.handleAdminTraitorsStart))
	mux.HandleFunc("POST /api/admin/events/{id}/traitors/next", a.withAdmin(a.handleAdminTraitorsNext))
	mux.HandleFunc("GET /api/admin/events/{id}/traitors", a.withAdmin(a.handleAdminTraitors))
	mux.HandleFunc("POST /api/admin/players/{id}/life", a.withAdmin(a.handleAdminLife))
	mux.HandleFunc("POST /api/admin/players/{id}/pref", a.withAdmin(a.handleAdminPref))
	mux.HandleFunc("POST /api/admin/events/{id}/traitors/note", a.withAdmin(a.handleAdminTraitorsNote))

	mux.HandleFunc("GET /ws", a.handleWS)
	mux.Handle("/", spaHandler())
}

// ---- Auth ----------------------------------------------------------------------------------

const (
	playerCookie = "ag_player"
	adminCookie  = "ag_admin"
)

func setCookie(w http.ResponseWriter, r *http.Request, name, value string, maxAge int) {
	secure := r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode,
	})
}

func (a *App) playerFromRequest(r *http.Request) (*Player, bool) {
	c, err := r.Cookie(playerCookie)
	if err != nil || c.Value == "" {
		return nil, false
	}
	p, err := loadPlayer(a.db, "token = ?", c.Value)
	if err != nil {
		return nil, false
	}
	return p, true
}

func (a *App) withPlayer(h func(http.ResponseWriter, *http.Request, *Player)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := a.playerFromRequest(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "not_logged_in")
			return
		}
		h(w, r, p)
	}
}

func (a *App) withAdmin(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(adminCookie)
		if err == nil {
			if exp, ok := a.adminSessions.Load(c.Value); ok && exp.(int64) > now() {
				h(w, r)
				return
			}
		}
		writeErr(w, http.StatusUnauthorized, "admin_required")
	}
}

func (a *App) handleAdminLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Password string `json:"password"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request")
		return
	}
	if subtle.ConstantTimeCompare([]byte(body.Password), []byte(a.adminPassword)) != 1 {
		time.Sleep(500 * time.Millisecond)
		writeErr(w, http.StatusUnauthorized, "wrong_password")
		return
	}
	token := randToken(24)
	a.adminSessions.Store(token, now()+24*3600)
	setCookie(w, r, adminCookie, token, 24*3600)
	ok(w)
}

// ---- SPA -----------------------------------------------------------------------------------

func spaHandler() http.Handler {
	sub, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic(err)
	}
	files := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p != "" {
			if st, err := fs.Stat(sub, p); err == nil && !st.IsDir() {
				if p == "sw.js" {
					w.Header().Set("Cache-Control", "no-cache")
					w.Header().Set("Service-Worker-Allowed", "/")
				} else if strings.HasPrefix(p, "_app/immutable/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		index, err := fs.ReadFile(sub, "index.html")
		if err != nil {
			http.Error(w, "Frontend is not built. Run `npm run build` in web/.", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(index)
	})
}

// ---- Scheduler -----------------------------------------------------------------------------

// scheduler delivers delayed messages, ends paralysis, closes the selection at its deadline
// and runs the story (scheduled HQ posts, automatic triggers).
// All timing lives on the server, never on a player's phone.
func (a *App) scheduler(ctx context.Context) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	last := now()
	ticks := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		t := now()

		rows, err := a.db.Query(`SELECT DISTINCT event_id FROM messages
			WHERE delivered = 0 AND needs_approval = 0 AND hidden = 0 AND deliver_at <= ?`, t)
		if err == nil {
			var events []int64
			for rows.Next() {
				var id int64
				if rows.Scan(&id) == nil {
					events = append(events, id)
				}
			}
			rows.Close()
			if len(events) > 0 {
				_, _ = a.db.Exec("UPDATE messages SET delivered = 1 WHERE delivered = 0 AND needs_approval = 0 AND hidden = 0 AND deliver_at <= ?", t)
				for _, id := range events {
					a.hub.publish(id, "public", nil)
				}
			}
		}

		rows, err = a.db.Query("SELECT id, event_id FROM players WHERE paralyzed_until > ? AND paralyzed_until <= ?", last, t)
		if err == nil {
			type pe struct{ id, ev int64 }
			var woke []pe
			for rows.Next() {
				var x pe
				if rows.Scan(&x.id, &x.ev) == nil {
					woke = append(woke, x)
				}
			}
			rows.Close()
			for _, x := range woke {
				a.hub.publishTo(x.ev, "me", x.id)
			}
		}

		rows, err = a.db.Query("SELECT id FROM events WHERE phase = 'selection' AND selection_deadline IS NOT NULL AND selection_deadline <= ?", t)
		if err == nil {
			var due []int64
			for rows.Next() {
				var id int64
				if rows.Scan(&id) == nil {
					due = append(due, id)
				}
			}
			rows.Close()
			for _, id := range due {
				if err := a.lockSelection(id); err != nil {
					log.Printf("auto lock %d: %v", id, err)
				}
			}
		}

		// Story: scheduled HQ posts every tick, automatic triggers every 10 seconds.
		ticks++
		a.storyTick(ticks%5 == 0)
		last = t
	}
}
