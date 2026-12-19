package history

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"time"

	"sgcc-power/internal/sgcc"
)

// Balance is the instantaneous balance/arrears state of one household.
type Balance struct {
	Mode       string
	Balance    float64
	PrepayBal  float64
	Payable    float64
	SettledAmt float64
	MonthPq    float64
	EstiAmt    float64
	DayNum     string
}

// HouseholdRecord is one refresh snapshot of a household to persist.
// Nil slices (Days/Months/Payments) and a nil Balance mean the corresponding
// upstream call failed this round; they are skipped, never overwritten with zeros.
type HouseholdRecord struct {
	Key         string
	AccountName string
	ConsName    string
	ConsNoTail  string
	ProNo       string
	ElecType    string
	ConsType    string
	At          time.Time // recorded at; zero means now
	Days        []sgcc.DailyUsage
	Months      []sgcc.Monthly
	Payments    []sgcc.PaymentRecord
	Balance     *Balance
}

// execer is satisfied by both *sql.DB and *sql.Tx.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// RecordHouseholdSnapshot persists one refresh of a household in a single
// transaction: household upsert, daily usage upsert (non-zero protected),
// monthly bills upsert, idempotent payments and a de-duplicated balance
// snapshot.
func (s *Store) RecordHouseholdSnapshot(ctx context.Context, r HouseholdRecord) error {
	if r.Key == "" {
		return ErrInvalid
	}
	at := s.nowAt(r.At)
	ts := stamp(at)
	day := dateOnly(at)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit

	if _, err := upsertHousehold(ctx, tx, r, ts, ts); err != nil {
		return err
	}

	if r.Days != nil {
		stmt, err := tx.PrepareContext(ctx, `
INSERT INTO daily_usage (household_key, date, total, valley, flat, peak, tip, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(household_key, date) DO UPDATE SET
  total = excluded.total, valley = excluded.valley, flat = excluded.flat,
  peak = excluded.peak, tip = excluded.tip, updated_at = excluded.updated_at
WHERE excluded.total > 0 OR daily_usage.total <= 0`)
		if err != nil {
			return err
		}
		for _, d := range r.Days {
			if len(d.Date) != 10 {
				continue
			}
			if _, err := stmt.ExecContext(ctx, r.Key, d.Date, d.Total, d.Valley, d.Flat, d.Peak, d.Tip, ts); err != nil {
				_ = stmt.Close()
				return err
			}
		}
		_ = stmt.Close()
	}

	if err := writeMonths(ctx, tx, r.Key, r.Months, ts); err != nil {
		return err
	}

	if r.Payments != nil {
		stmt, err := tx.PrepareContext(ctx, `
INSERT INTO payment_records (record_id, household_key, pay_date, amount, mode, type_name, penalty, rep_amt, ded_amt, meter_amt, first_seen_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(record_id) DO NOTHING`)
		if err != nil {
			return err
		}
		for _, p := range r.Payments {
			if p.PayDate == "" && p.Amount == 0 {
				continue
			}
			if _, err := stmt.ExecContext(ctx, PaymentRecordID(r.Key, p), r.Key, p.PayDate, p.Amount, p.Mode, p.TypeName,
				p.Penalty, p.RepAmt, p.DedAmt, p.MeterAmt, ts); err != nil {
				_ = stmt.Close()
				return err
			}
		}
		_ = stmt.Close()
	}

	if r.Balance != nil {
		if err := writeBalanceSnapshot(ctx, tx, r.Key, *r.Balance, at, day); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func upsertHousehold(ctx context.Context, ex execer, r HouseholdRecord, firstSeen, ts string) (sql.Result, error) {
	return ex.ExecContext(ctx, `
INSERT INTO households (household_key, account_name, cons_name, cons_no_tail, pro_no, elec_type, cons_type, first_seen_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(household_key) DO UPDATE SET
  account_name = excluded.account_name,
  cons_name    = excluded.cons_name,
  cons_no_tail = excluded.cons_no_tail,
  pro_no       = excluded.pro_no,
  elec_type    = excluded.elec_type,
  cons_type    = excluded.cons_type,
  updated_at   = excluded.updated_at`,
		r.Key, r.AccountName, r.ConsName, r.ConsNoTail, r.ProNo, r.ElecType, r.ConsType, firstSeen, ts)
}

func avgPriceOf(fee, pq float64) float64 {
	if fee > 0 && pq > 0 {
		return math.Round(fee/pq*10000) / 10000
	}
	return 0
}

func writeMonths(ctx context.Context, ex execer, key string, months []sgcc.Monthly, ts string) error {
	for _, m := range months {
		if len(m.YM) != 6 {
			continue
		}
		if _, err := ex.ExecContext(ctx, `
INSERT INTO monthly_bills (household_key, ym, fee, pq, avg_price, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(household_key, ym) DO UPDATE SET
  fee = excluded.fee, pq = excluded.pq, avg_price = excluded.avg_price, updated_at = excluded.updated_at`,
			key, m.YM, m.Fee, m.Pq, avgPriceOf(m.Fee, m.Pq), ts); err != nil {
			return err
		}
	}
	return nil
}

// RecordMonths persists settled monthly bills (any year) for a household.
// The household row is upserted first so the foreign key always holds.
func (s *Store) RecordMonths(ctx context.Context, hh HouseholdRecord, months []sgcc.Monthly) error {
	if hh.Key == "" {
		return ErrInvalid
	}
	ts := stamp(s.nowAt(hh.At))
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	if _, err := upsertHousehold(ctx, tx, hh, ts, ts); err != nil {
		return err
	}
	if err := writeMonths(ctx, tx, hh.Key, months, ts); err != nil {
		return err
	}
	return tx.Commit()
}

// BackfillYear returns the latest previous calendar year whose bills were
// already requested for the household (0 = never attempted), or ErrNotFound for
// unknown keys.
func (s *Store) BackfillYear(ctx context.Context, key string) (int, error) {
	var year int
	err := s.db.QueryRowContext(ctx, `SELECT monthly_backfill_year FROM households WHERE household_key = ?`, key).Scan(&year)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return year, err
}

// MarkBackfillYear records that previous-year bills up to year have been requested.
func (s *Store) MarkBackfillYear(ctx context.Context, key string, year int) error {
	res, err := s.db.ExecContext(ctx, `UPDATE households SET monthly_backfill_year = ? WHERE household_key = ?`, year, key)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// PaymentRecordID derives the deterministic de-duplication id of a payment.
// The upstream API exposes no transaction id, so identical records are
// recognised by their normalised content.
func PaymentRecordID(key string, p sgcc.PaymentRecord) string {
	raw := key + "|" + p.PayDate + "|" + fmt.Sprintf("%.2f", p.Amount) + "|" + p.Mode + "|" + p.TypeName + "|" + fmt.Sprintf("%.2f", p.MeterAmt)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])[:24]
}

// balanceTolerance is the |Δ| above which a balance field counts as changed.
const balanceTolerance = 0.005

func balanceChanged(a, b Balance) bool {
	if a.Mode != b.Mode || a.DayNum != b.DayNum {
		return true
	}
	return math.Abs(a.Balance-b.Balance) > balanceTolerance ||
		math.Abs(a.PrepayBal-b.PrepayBal) > balanceTolerance ||
		math.Abs(a.Payable-b.Payable) > balanceTolerance ||
		math.Abs(a.SettledAmt-b.SettledAmt) > balanceTolerance ||
		math.Abs(a.MonthPq-b.MonthPq) > balanceTolerance ||
		math.Abs(a.EstiAmt-b.EstiAmt) > balanceTolerance
}

// writeBalanceSnapshot inserts a new row only when there is no previous
// snapshot, the calendar day changed (daily baseline), or any core metric
// moved beyond the tolerance.
func writeBalanceSnapshot(ctx context.Context, tx *sql.Tx, key string, b Balance, at time.Time, day string) error {
	var (
		prevDay, prevMode, prevDayNum string
		pb                            Balance
	)
	err := tx.QueryRowContext(ctx, `
SELECT recorded_date, balance_mode, balance, prepay_bal, payable, settled_amt, month_pq, esti_amt, day_num
FROM balance_snapshots WHERE household_key = ? ORDER BY recorded_at DESC, id DESC LIMIT 1`, key).
		Scan(&prevDay, &prevMode, &pb.Balance, &pb.PrepayBal, &pb.Payable, &pb.SettledAmt, &pb.MonthPq, &pb.EstiAmt, &prevDayNum)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// first snapshot: always insert
	case err != nil:
		return err
	default:
		pb.Mode, pb.DayNum = prevMode, prevDayNum
		if prevDay == day && !balanceChanged(b, pb) {
			return nil
		}
	}
	_, err = tx.ExecContext(ctx, `
INSERT INTO balance_snapshots (household_key, recorded_at, recorded_date, balance_mode, balance, prepay_bal, payable, settled_amt, month_pq, esti_amt, day_num)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		key, stamp(at), day, b.Mode, b.Balance, b.PrepayBal, b.Payable, b.SettledAmt, b.MonthPq, b.EstiAmt, b.DayNum)
	return err
}

// DailyBackfillDays returns how many historical days have already been
// requested for a household (0 = never attempted), or ErrNotFound.
func (s *Store) DailyBackfillDays(ctx context.Context, key string) (int, error) {
	var days int
	err := s.db.QueryRowContext(ctx, `SELECT daily_backfill_days FROM households WHERE household_key = ?`, key).Scan(&days)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return days, err
}

// MarkDailyBackfill records that historical daily usage has been requested.
func (s *Store) MarkDailyBackfill(ctx context.Context, key string, days int) error {
	res, err := s.db.ExecContext(ctx, `UPDATE households SET daily_backfill_days = ? WHERE household_key = ?`, days, key)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
