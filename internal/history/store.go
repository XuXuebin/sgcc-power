// Package history persists household usage, bills, payments and balance
// snapshots into a local SQLite database so that data survives restarts and
// can be queried over long periods.
package history

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	// Pure-Go SQLite driver: keeps CGO_ENABLED=0 builds working.
	_ "modernc.org/sqlite"

	"sgcc-power/internal/sgcc"
)

// ErrNotFound is returned when no household matches the requested key.
var ErrNotFound = errors.New("未找到对应户号")

// ErrInvalid is returned for malformed query parameters.
var ErrInvalid = errors.New("参数非法")

// DBFile is the database file name inside the data directory.
const DBFile = "history.db"

// schemaVersion is the target PRAGMA user_version. migrations[i] upgrades
// the schema from version i to version i+1.
const schemaVersion = 2

var migrations = []string{`
CREATE TABLE IF NOT EXISTS households (
    household_key         TEXT PRIMARY KEY,
    account_name          TEXT NOT NULL DEFAULT '',
    cons_name             TEXT NOT NULL DEFAULT '',
    cons_no_tail          TEXT NOT NULL DEFAULT '',
    pro_no                TEXT NOT NULL DEFAULT '',
    elec_type             TEXT NOT NULL DEFAULT '',
    cons_type             TEXT NOT NULL DEFAULT '',
    monthly_backfill_year INTEGER NOT NULL DEFAULT 0,
    first_seen_at         TEXT NOT NULL,
    updated_at            TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS daily_usage (
    household_key TEXT NOT NULL,
    date          TEXT NOT NULL,
    total         REAL NOT NULL DEFAULT 0,
    valley        REAL NOT NULL DEFAULT 0,
    flat          REAL NOT NULL DEFAULT 0,
    peak          REAL NOT NULL DEFAULT 0,
    tip           REAL NOT NULL DEFAULT 0,
    updated_at    TEXT NOT NULL,
    PRIMARY KEY (household_key, date),
    FOREIGN KEY (household_key) REFERENCES households(household_key) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS monthly_bills (
    household_key TEXT NOT NULL,
    ym            TEXT NOT NULL,
    fee           REAL NOT NULL DEFAULT 0,
    pq            REAL NOT NULL DEFAULT 0,
    avg_price     REAL NOT NULL DEFAULT 0,
    updated_at    TEXT NOT NULL,
    PRIMARY KEY (household_key, ym),
    FOREIGN KEY (household_key) REFERENCES households(household_key) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS payment_records (
    record_id     TEXT PRIMARY KEY,
    household_key TEXT NOT NULL,
    pay_date      TEXT NOT NULL,
    amount        REAL NOT NULL DEFAULT 0,
    mode          TEXT NOT NULL DEFAULT '',
    type_name     TEXT NOT NULL DEFAULT '',
    penalty       REAL NOT NULL DEFAULT 0,
    rep_amt       REAL NOT NULL DEFAULT 0,
    ded_amt       REAL NOT NULL DEFAULT 0,
    meter_amt     REAL NOT NULL DEFAULT 0,
    first_seen_at TEXT NOT NULL,
    FOREIGN KEY (household_key) REFERENCES households(household_key) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_payment_records_hh_date
    ON payment_records (household_key, pay_date DESC, first_seen_at DESC);

CREATE TABLE IF NOT EXISTS balance_snapshots (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    household_key TEXT NOT NULL,
    recorded_at   TEXT NOT NULL,
    recorded_date TEXT NOT NULL,
    balance_mode  TEXT NOT NULL DEFAULT 'balance',
    balance       REAL NOT NULL DEFAULT 0,
    prepay_bal    REAL NOT NULL DEFAULT 0,
    payable       REAL NOT NULL DEFAULT 0,
    settled_amt   REAL NOT NULL DEFAULT 0,
    month_pq      REAL NOT NULL DEFAULT 0,
    esti_amt      REAL NOT NULL DEFAULT 0,
    day_num       TEXT NOT NULL DEFAULT '',
    FOREIGN KEY (household_key) REFERENCES households(household_key) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_balance_snapshots_hh_time
    ON balance_snapshots (household_key, recorded_at DESC);
`,
	`
ALTER TABLE households ADD COLUMN daily_backfill_days INTEGER NOT NULL DEFAULT 0
`}

// Store wraps the SQLite database. All writes are serialized through a single
// connection (SetMaxOpenConns(1)) so no SQLITE_BUSY can arise between writers.
type Store struct {
	db        *sql.DB
	now       func() time.Time
	closeOnce sync.Once
	closeErr  error
}

// HouseholdKey derives the privacy-friendly deterministic id of a household.
// Only the truncated cons_no_tail is ever exposed, so the full 户号 never
// needs to be stored or sent to browsers.
//
//	raw_id        = FirstNonEmpty(consNoDst, consNo)
//	household_key = hex(sha256(proNo + ":" + raw_id))[:16]
func HouseholdKey(proNo, consNoDst, consNo string) string {
	raw := sgcc.FirstNonEmpty(consNoDst, consNo)
	sum := sha256.Sum256([]byte(proNo + ":" + raw))
	return hex.EncodeToString(sum[:])[:16]
}

// Open opens (creating if needed) <dir>/history.db and applies migrations.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("history: create data dir: %w", err)
	}
	path := filepath.Join(dir, DBFile)
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	// Pre-create with 0600 so personal usage/billing data stays private.
	if f, err := os.OpenFile(abs, os.O_CREATE|os.O_RDWR, 0o600); err == nil {
		_ = f.Close()
	} else if !errors.Is(err, os.ErrExist) {
		return nil, fmt.Errorf("history: create db file: %w", err)
	}

	// PRAGMAs are carried in the DSN so every (re)opened connection gets them.
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
	q := u.Query()
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "synchronous(NORMAL)")
	q.Add("_pragma", "foreign_keys(1)")
	u.RawQuery = q.Encode()

	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, fmt.Errorf("history: open: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetConnMaxIdleTime(0)
	db.SetConnMaxLifetime(0)
	s := &Store{db: db, now: func() time.Time { return time.Now().In(sgcc.Shanghai) }}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	// SQLite creates the sidecar files with 0644 & umask; keep them as private
	// as the main database.
	for _, p := range []string{abs, abs + "-wal", abs + "-shm"} {
		_ = os.Chmod(p, 0o600)
	}
	return s, nil
}

// Close closes the database, letting SQLite checkpoint and remove the WAL.
// Safe to call concurrently and multiple times; s.db is intentionally kept
// non-nil so any in-flight goroutines observe sql.ErrConnDone cleanly.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	s.closeOnce.Do(func() {
		s.closeErr = s.db.Close()
	})
	return s.closeErr
}

func (s *Store) migrate() error {
	var ver int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&ver); err != nil {
		return fmt.Errorf("history: read user_version: %w", err)
	}
	if ver > schemaVersion {
		return fmt.Errorf("history: schema version %d is newer than supported %d", ver, schemaVersion)
	}
	for v := ver; v < schemaVersion; v++ {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[v]); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("history: migrate to v%d: %w", v+1, err)
		}
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, v+1)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("history: set user_version %d: %w", v+1, err)
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// nowAt returns the current Shanghai time (overridable in tests).
func (s *Store) nowAt(t time.Time) time.Time {
	if t.IsZero() {
		return s.now()
	}
	return t.In(sgcc.Shanghai)
}

func stamp(t time.Time) string {
	return t.In(sgcc.Shanghai).Format("2006-01-02 15:04:05")
}

func dateOnly(t time.Time) string {
	return t.In(sgcc.Shanghai).Format("2006-01-02")
}

// Ping verifies the database is reachable.
func (s *Store) Ping(ctx context.Context) error {
	if s == nil || s.db == nil {
		return errors.New("history store is closed")
	}
	return s.db.PingContext(ctx)
}
