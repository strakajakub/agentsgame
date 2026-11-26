package main

import (
	"database/sql"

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
	} {
		_, _ = db.Exec(m)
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
