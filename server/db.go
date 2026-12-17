package main

import (
	"database/sql"
	"strings"

	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE IF NOT EXISTS settings (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS events (
	id                 INTEGER PRIMARY KEY,
	name               TEXT NOT NULL,
	starts_at          TEXT NOT NULL DEFAULT '',
	phase              TEXT NOT NULL DEFAULT 'setup', -- setup | selection | game | ended
	lang               TEXT NOT NULL DEFAULT 'cs',
	min_faction_size   INTEGER NOT NULL DEFAULT 3,
	selection_deadline INTEGER,
	created_at         INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS factions (
	id          INTEGER PRIMARY KEY,
	event_id    INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
	key         TEXT NOT NULL,
	name_cs     TEXT NOT NULL,
	name_en     TEXT NOT NULL,
	independent INTEGER NOT NULL DEFAULT 0,
	treasury    INTEGER NOT NULL DEFAULT 0,
	UNIQUE(event_id, key)
);

CREATE TABLE IF NOT EXISTS players (
	id               INTEGER PRIMARY KEY,
	event_id         INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
	real_name        TEXT NOT NULL,
	token            TEXT NOT NULL UNIQUE,
	agent_name       TEXT NOT NULL,
	agent_code       TEXT NOT NULL,
	lang             TEXT NOT NULL DEFAULT 'cs',
	faction_id       INTEGER REFERENCES factions(id),          -- real faction
	shown_faction_id INTEGER REFERENCES factions(id),          -- faction a double agent is planted into
	chief            INTEGER NOT NULL DEFAULT 0,
	wallet           INTEGER NOT NULL DEFAULT 0,
	paralyzed_until  INTEGER,
	created_at       INTEGER NOT NULL,
	UNIQUE(event_id, agent_name)
);

CREATE TABLE IF NOT EXISTS player_roles (
	player_id  INTEGER NOT NULL REFERENCES players(id) ON DELETE CASCADE,
	role       TEXT NOT NULL,
	cover_role TEXT,
	PRIMARY KEY (player_id, role)
);

CREATE TABLE IF NOT EXISTS applications (
	player_id  INTEGER PRIMARY KEY REFERENCES players(id) ON DELETE CASCADE,
	faction_id INTEGER NOT NULL REFERENCES factions(id),
	role1      TEXT NOT NULL,
	role2      TEXT NOT NULL,
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS votes (
	player_id  INTEGER PRIMARY KEY REFERENCES players(id) ON DELETE CASCADE,
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS messages (
	id               INTEGER PRIMARY KEY,
	event_id         INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
	channel          TEXT NOT NULL,            -- public | faction
	faction_id       INTEGER,                  -- for channel = faction
	author_player_id INTEGER,                  -- never exposed for public messages
	signature        TEXT NOT NULL,            -- anon | agent | faction | chief | hq | guest
	sig_faction_id   INTEGER,
	body             TEXT NOT NULL,
	created_at       INTEGER NOT NULL,
	deliver_at       INTEGER NOT NULL,
	delivered        INTEGER NOT NULL DEFAULT 0,
	needs_approval   INTEGER NOT NULL DEFAULT 0,
	hidden           INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS messages_feed ON messages(event_id, channel, delivered, deliver_at);

CREATE TABLE IF NOT EXISTS ledger (
	id         INTEGER PRIMARY KEY,
	event_id   INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
	from_kind  TEXT NOT NULL,   -- bank | wallet | treasury
	from_id    INTEGER,
	to_kind    TEXT NOT NULL,   -- bank | wallet | treasury
	to_id      INTEGER,
	amount     INTEGER NOT NULL,
	note       TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);

-- Poison stickers of the assassin. Physical stickers carry a QR with the code.
CREATE TABLE IF NOT EXISTS stickers (
	id          INTEGER PRIMARY KEY,
	event_id    INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
	code        TEXT NOT NULL UNIQUE,
	assassin_id INTEGER REFERENCES players(id) ON DELETE SET NULL,
	status      TEXT NOT NULL DEFAULT 'free', -- free | armed | reported | used | void
	reporter_id INTEGER,
	victim_id   INTEGER,
	claimed_at  INTEGER,
	used_at     INTEGER
);

-- Seductions: both sides record each other; a match within the window succeeds.
CREATE TABLE IF NOT EXISTS seductions (
	id          INTEGER PRIMARY KEY,
	event_id    INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
	seducer_id  INTEGER NOT NULL REFERENCES players(id) ON DELETE CASCADE,
	victim_id   INTEGER NOT NULL REFERENCES players(id) ON DELETE CASCADE,
	by_seducer  INTEGER NOT NULL DEFAULT 0,
	by_victim   INTEGER NOT NULL DEFAULT 0,
	created_at  INTEGER NOT NULL,
	matched_at  INTEGER
);

-- Every use of an ability (cooldowns, counterintelligence later).
CREATE TABLE IF NOT EXISTS ability_uses (
	id         INTEGER PRIMARY KEY,
	event_id   INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
	actor_id   INTEGER NOT NULL,
	ability    TEXT NOT NULL,
	target_id  INTEGER,
	result     TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);

-- Hacker: read access to another faction's channel until a time.
CREATE TABLE IF NOT EXISTS hacks (
	id         INTEGER PRIMARY KEY,
	event_id   INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
	hacker_id  INTEGER NOT NULL REFERENCES players(id) ON DELETE CASCADE,
	faction_id INTEGER NOT NULL REFERENCES factions(id) ON DELETE CASCADE,
	until      INTEGER NOT NULL
);

-- Bodyguard: one protected player per bodyguard.
CREATE TABLE IF NOT EXISTS protections (
	bodyguard_id INTEGER PRIMARY KEY REFERENCES players(id) ON DELETE CASCADE,
	event_id     INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
	protege_id   INTEGER NOT NULL REFERENCES players(id) ON DELETE CASCADE,
	since        INTEGER NOT NULL
);

-- Forger: fake identity codes, valid for a while.
CREATE TABLE IF NOT EXISTS forgeries (
	id         INTEGER PRIMARY KEY,
	event_id   INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
	forger_id  INTEGER NOT NULL REFERENCES players(id) ON DELETE CASCADE,
	code       TEXT NOT NULL UNIQUE,
	agent_name TEXT NOT NULL,
	faction_id INTEGER NOT NULL,
	until      INTEGER NOT NULL
);

-- Counterintelligence: alerts whose actor was revealed (paid).
CREATE TABLE IF NOT EXISTS ci_reveals (
	player_id INTEGER NOT NULL REFERENCES players(id) ON DELETE CASCADE,
	use_id    INTEGER NOT NULL,
	PRIMARY KEY (player_id, use_id)
);

-- Story: HQ announcements scheduled relative to the start of an act.
CREATE TABLE IF NOT EXISTS story_beats (
	id         INTEGER PRIMARY KEY,
	event_id   INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
	act        INTEGER NOT NULL,
	offset_min INTEGER NOT NULL DEFAULT 0,
	body       TEXT NOT NULL,
	push       INTEGER NOT NULL DEFAULT 0,
	fired_at   INTEGER
);

-- Missions released per act. kind: manual (HQ approves) | code (secret code) | mole (name the planted double agent).
-- scope: all | factions (regular factions only) | independent.
CREATE TABLE IF NOT EXISTS missions (
	id        INTEGER PRIMARY KEY,
	event_id  INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
	act       INTEGER NOT NULL,
	kind      TEXT NOT NULL DEFAULT 'manual',
	scope     TEXT NOT NULL DEFAULT 'all',
	tag       TEXT NOT NULL DEFAULT '',
	title     TEXT NOT NULL,
	body      TEXT NOT NULL DEFAULT '',
	code      TEXT UNIQUE,
	reward    INTEGER NOT NULL DEFAULT 0,
	exclusive INTEGER NOT NULL DEFAULT 0, -- only the first team completes it
	hidden    INTEGER NOT NULL DEFAULT 0,
	sort      INTEGER NOT NULL DEFAULT 0
);

-- A claim belongs to a team: the real faction of the player, or the player himself when independent.
CREATE TABLE IF NOT EXISTS mission_claims (
	id          INTEGER PRIMARY KEY,
	mission_id  INTEGER NOT NULL REFERENCES missions(id) ON DELETE CASCADE,
	event_id    INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
	player_id   INTEGER NOT NULL REFERENCES players(id) ON DELETE CASCADE,
	faction_id  INTEGER,             -- NULL for an independent player
	answer      TEXT NOT NULL DEFAULT '',
	status      TEXT NOT NULL,       -- pending | approved | rejected
	created_at  INTEGER NOT NULL,
	resolved_at INTEGER
);

-- Automatic story triggers fire once per key.
CREATE TABLE IF NOT EXISTS triggers_fired (
	event_id INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
	key      TEXT NOT NULL,
	fired_at INTEGER NOT NULL,
	PRIMARY KEY (event_id, key)
);

-- ---- Traitors mode --------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS tr_state (
	event_id         INTEGER PRIMARY KEY REFERENCES events(id) ON DELETE CASCADE,
	round            INTEGER NOT NULL DEFAULT 1,
	phase            TEXT NOT NULL,          -- task | reward | oracle | trial | night | ended
	phase_started_at INTEGER NOT NULL,
	need             INTEGER NOT NULL DEFAULT 0, -- chain: faithful scans in a row needed this round
	winner           TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS tr_codes (
	event_id INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
	kind     TEXT NOT NULL,                  -- chain1 | chain2 | puzzleA | puzzleB
	code     TEXT NOT NULL UNIQUE,
	PRIMARY KEY (event_id, kind)
);
-- Organizer's private notes: where the posters, puzzles and the sticker box are placed.
CREATE TABLE IF NOT EXISTS tr_notes (
	event_id INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
	kind     TEXT NOT NULL,
	note     TEXT NOT NULL,
	PRIMARY KEY (event_id, kind)
);
CREATE TABLE IF NOT EXISTS tr_polls (
	id         INTEGER PRIMARY KEY,
	event_id   INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
	round      INTEGER NOT NULL,
	kind       TEXT NOT NULL,
	status     TEXT NOT NULL DEFAULT 'open',
	candidates TEXT NOT NULL DEFAULT '',     -- comma separated player ids; empty = default for the kind
	runoff     INTEGER NOT NULL DEFAULT 0,
	result_id  INTEGER,
	created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS tr_votes (
	poll_id   INTEGER NOT NULL REFERENCES tr_polls(id) ON DELETE CASCADE,
	voter_id  INTEGER NOT NULL REFERENCES players(id) ON DELETE CASCADE,
	target_id INTEGER NOT NULL,
	PRIMARY KEY (poll_id, voter_id)
);
CREATE TABLE IF NOT EXISTS tr_chain_scans (
	id        INTEGER PRIMARY KEY,
	event_id  INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
	round     INTEGER NOT NULL,
	player_id INTEGER NOT NULL REFERENCES players(id) ON DELETE CASCADE,
	at        INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS tr_results (
	event_id INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
	round    INTEGER NOT NULL,
	key      TEXT NOT NULL,
	value    TEXT NOT NULL,
	PRIMARY KEY (event_id, round, key)
);
CREATE TABLE IF NOT EXISTS tr_toasts (
	event_id INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
	a_id     INTEGER NOT NULL REFERENCES players(id) ON DELETE CASCADE,
	b_id     INTEGER NOT NULL REFERENCES players(id) ON DELETE CASCADE,
	PRIMARY KEY (event_id, a_id, b_id)
);
-- Showing identity: codes on display and who has seen whom.
CREATE TABLE IF NOT EXISTS tr_show_codes (
	code       TEXT PRIMARY KEY,
	event_id   INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
	player_id  INTEGER NOT NULL REFERENCES players(id) ON DELETE CASCADE,
	expires_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS tr_shows (
	event_id  INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
	shower_id INTEGER NOT NULL REFERENCES players(id) ON DELETE CASCADE,
	viewer_id INTEGER NOT NULL REFERENCES players(id) ON DELETE CASCADE,
	at        INTEGER NOT NULL,
	PRIMARY KEY (shower_id, viewer_id)
);
-- What HQ declassified after a task: agent X "is" player Y (true or, after a sabotage, a lie).
CREATE TABLE IF NOT EXISTS tr_reveals (
	event_id INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
	round    INTEGER NOT NULL,
	agent_id INTEGER NOT NULL REFERENCES players(id) ON DELETE CASCADE,
	named_id INTEGER NOT NULL REFERENCES players(id) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS tr_immunity (
	event_id  INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
	round     INTEGER NOT NULL,
	player_id INTEGER NOT NULL REFERENCES players(id) ON DELETE CASCADE,
	source    TEXT NOT NULL,                 -- puzzle | medic
	PRIMARY KEY (event_id, round, player_id)
);
CREATE TABLE IF NOT EXISTS tr_leaks (
	event_id  INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
	player_id INTEGER NOT NULL REFERENCES players(id) ON DELETE CASCADE,
	PRIMARY KEY (event_id, player_id)
);
CREATE TABLE IF NOT EXISTS dm_messages (
	id         INTEGER PRIMARY KEY,
	event_id   INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
	from_id    INTEGER NOT NULL REFERENCES players(id) ON DELETE CASCADE,
	to_id      INTEGER NOT NULL REFERENCES players(id) ON DELETE CASCADE,
	body       TEXT NOT NULL,
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS push_subs (
	id        INTEGER PRIMARY KEY,
	player_id INTEGER NOT NULL REFERENCES players(id) ON DELETE CASCADE,
	endpoint  TEXT NOT NULL UNIQUE,
	p256dh    TEXT NOT NULL,
	auth      TEXT NOT NULL
);
`

func openDB(path string) (*sql.DB, error) {
	dsn := "file:" + path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// One connection keeps SQLite writes serialized and transactions simple.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		return nil, err
	}
	// Columns added after the first release; "duplicate column" errors are expected on new databases.
	for _, m := range []string{
		"ALTER TABLE players ADD COLUMN convicted_assassin INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE events ADD COLUMN act INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE events ADD COLUMN act_started_at INTEGER",
		"ALTER TABLE ability_uses ADD COLUMN target_faction_id INTEGER",
		"ALTER TABLE events ADD COLUMN config TEXT",                           // game settings (JSON): act names, code names, trigger texts
		"ALTER TABLE events ADD COLUMN mode TEXT NOT NULL DEFAULT 'factions'", // factions | traitors
		"ALTER TABLE players ADD COLUMN side TEXT",                            // traitors mode: traitor | faithful
		"ALTER TABLE players ADD COLUMN dead_at INTEGER",
		"ALTER TABLE players ADD COLUMN death_kind TEXT", // executed | murdered
		"ALTER TABLE players ADD COLUMN medic_shield_used INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE players ADD COLUMN side_pref TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE players ADD COLUMN verified_at INTEGER",
		"ALTER TABLE players ADD COLUMN pose_id INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE players ADD COLUMN joined_at INTEGER",
		"ALTER TABLE tr_shows ADD COLUMN round INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE dm_messages ADD COLUMN as_id INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE messages ADD COLUMN as_player_id INTEGER",
		"ALTER TABLE tr_show_codes ADD COLUMN claim_id INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE tr_shows ADD COLUMN claim_id INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE tr_state ADD COLUMN show_percent INTEGER NOT NULL DEFAULT 0",
	} {
		_, _ = db.Exec(m)
	}
	// Traitors may scan the chain more than once: older databases have a UNIQUE that forbids it.
	var chainSQL string
	_ = db.QueryRow("SELECT sql FROM sqlite_master WHERE name = 'tr_chain_scans'").Scan(&chainSQL)
	if strings.Contains(chainSQL, "UNIQUE") {
		for _, m := range []string{
			"ALTER TABLE tr_chain_scans RENAME TO tr_chain_scans_old",
			`CREATE TABLE tr_chain_scans (
				id        INTEGER PRIMARY KEY,
				event_id  INTEGER NOT NULL REFERENCES events(id) ON DELETE CASCADE,
				round     INTEGER NOT NULL,
				player_id INTEGER NOT NULL REFERENCES players(id) ON DELETE CASCADE,
				at        INTEGER NOT NULL
			)`,
			"INSERT INTO tr_chain_scans(id, event_id, round, player_id, at) SELECT id, event_id, round, player_id, at FROM tr_chain_scans_old",
			"DROP TABLE tr_chain_scans_old",
		} {
			if _, err := db.Exec(m); err != nil {
				return nil, err
			}
		}
	}
	return db, nil
}

func getSetting(db *sql.DB, key string) (string, bool) {
	var v string
	if err := db.QueryRow("SELECT value FROM settings WHERE key = ?", key).Scan(&v); err != nil {
		return "", false
	}
	return v, true
}

func setSetting(db *sql.DB, key, value string) error {
	_, err := db.Exec("INSERT INTO settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value", key, value)
	return err
}
