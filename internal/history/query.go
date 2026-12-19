package history

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"sgcc-power/internal/sgcc"
)

// HouseholdMeta is the non-sensitive descriptor of a stored household.
type HouseholdMeta struct {
	Key        string `json:"id"`
	Account    string `json:"account"`
	Name       string `json:"name"`
	ConsNoTail string `json:"cons_no_tail"`
	ProNo      string `json:"pro_no"`
	ElecType   string `json:"elec_type"`
	ConsType   string `json:"cons_type"`
	FirstSeen  string `json:"first_seen_at"`
	UpdatedAt  string `json:"updated_at"`
}

// Household returns the stored meta of a household.
func (s *Store) Household(ctx context.Context, key string) (HouseholdMeta, error) {
	var m HouseholdMeta
	err := s.db.QueryRowContext(ctx, `
SELECT household_key, account_name, cons_name, cons_no_tail, pro_no, elec_type, cons_type, first_seen_at, updated_at
FROM households WHERE household_key = ?`, key).
		Scan(&m.Key, &m.Account, &m.Name, &m.ConsNoTail, &m.ProNo, &m.ElecType, &m.ConsType, &m.FirstSeen, &m.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrNotFound
	}
	return m, err
}

// Households lists all stored households ordered by first seen.
func (s *Store) Households(ctx context.Context) ([]HouseholdMeta, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT household_key, account_name, cons_name, cons_no_tail, pro_no, elec_type, cons_type, first_seen_at, updated_at
FROM households ORDER BY first_seen_at, household_key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HouseholdMeta
	for rows.Next() {
		var m HouseholdMeta
		if err := rows.Scan(&m.Key, &m.Account, &m.Name, &m.ConsNoTail, &m.ProNo, &m.ElecType, &m.ConsType, &m.FirstSeen, &m.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ResolveHouseholdKey accepts an exact household_key, or a 户号 tail / 户名
// for convenience, and returns the canonical key.
func (s *Store) ResolveHouseholdKey(ctx context.Context, q string) (string, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return "", ErrInvalid
	}
	key := q
	if !isHexKey(q) {
		err := s.db.QueryRowContext(ctx, `
SELECT household_key FROM households
WHERE cons_no_tail = ? OR cons_name = ? OR account_name || '/' || cons_name = ?
ORDER BY first_seen_at LIMIT 1`, q, q, q).Scan(&key)
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrNotFound
		}
		if err != nil {
			return "", err
		}
	}
	if _, err := s.Household(ctx, key); err != nil {
		return "", err
	}
	return key, nil
}

func isHexKey(s string) bool {
	if len(s) != 16 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

/* ---------------- daily ---------------- */

// DailyPoint is one stored day.
type DailyPoint struct {
	Date   string  `json:"date"`
	Total  float64 `json:"total"`
	Valley float64 `json:"valley"`
	Flat   float64 `json:"flat"`
	Peak   float64 `json:"peak"`
	Tip    float64 `json:"tip"`
}

// DailySummary aggregates a daily range.
type DailySummary struct {
	Count    int     `json:"count"`
	Total    float64 `json:"total"`
	Valley   float64 `json:"valley"`
	Flat     float64 `json:"flat"`
	Peak     float64 `json:"peak"`
	Tip      float64 `json:"tip"`
	AvgDaily float64 `json:"avg_daily"`
	MaxDay   float64 `json:"max_day"`
	MaxDate  string  `json:"max_date,omitempty"`
}

// DailySeries is the response of /api/history/daily.
type DailySeries struct {
	ID      string       `json:"id"`
	From    string       `json:"from"`
	To      string       `json:"to"`
	Days    []DailyPoint `json:"days"`
	Summary DailySummary `json:"summary"`
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// QueryDaily returns daily usage for [from, to] (YYYY-MM-DD, inclusive). When
// from/to are empty the last `days` days ending today are used.
func (s *Store) QueryDaily(ctx context.Context, key, from, to string, days int) (*DailySeries, error) {
	if _, err := s.Household(ctx, key); err != nil {
		return nil, err
	}
	today := dateOnly(s.now())
	if from == "" && to == "" {
		if days <= 0 {
			days = 30
		}
		if days > 3650 {
			days = 3650
		}
		t, _ := time.ParseInLocation("2006-01-02", today, sgcc.Shanghai)
		from = t.AddDate(0, 0, -(days - 1)).Format("2006-01-02")
		to = today
	}
	if !validDate(from) || !validDate(to) || from > to {
		return nil, ErrInvalid
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT date, total, valley, flat, peak, tip FROM daily_usage
WHERE household_key = ? AND date >= ? AND date <= ? ORDER BY date ASC`, key, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	series := &DailySeries{ID: key, From: from, To: to, Days: []DailyPoint{}}
	for rows.Next() {
		var p DailyPoint
		if err := rows.Scan(&p.Date, &p.Total, &p.Valley, &p.Flat, &p.Peak, &p.Tip); err != nil {
			return nil, err
		}
		series.Days = append(series.Days, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sm := &series.Summary
	nonZeroDays := 0
	for _, p := range series.Days {
		sm.Count++
		sm.Total += p.Total
		sm.Valley += p.Valley
		sm.Flat += p.Flat
		sm.Peak += p.Peak
		sm.Tip += p.Tip
		if p.Total > 0 {
			nonZeroDays++
		}
		if p.Total > sm.MaxDay {
			sm.MaxDay, sm.MaxDate = p.Total, p.Date
		}
	}
	sm.Total, sm.Valley, sm.Flat, sm.Peak, sm.Tip = round2(sm.Total), round2(sm.Valley), round2(sm.Flat), round2(sm.Peak), round2(sm.Tip)
	if nonZeroDays > 0 {
		sm.AvgDaily = round2(sm.Total / float64(nonZeroDays))
	}
	return series, nil
}

func validDate(s string) bool {
	_, err := time.ParseInLocation("2006-01-02", s, sgcc.Shanghai)
	return err == nil && len(s) == 10
}

/* ---------------- monthly ---------------- */

// MonthlyBill is one stored settled monthly bill.
type MonthlyBill struct {
	YM       string  `json:"ym"`
	Fee      float64 `json:"fee"`
	Pq       float64 `json:"pq"`
	AvgPrice float64 `json:"avg_price,omitempty"`
}

// YearSummary aggregates a calendar year of settled bills.
type YearSummary struct {
	Year      int      `json:"year"`
	Months    int      `json:"months"`
	TotalPq   float64  `json:"total_pq"`
	TotalFee  float64  `json:"total_fee"`
	AvgPrice  float64  `json:"avg_price"`
	YoYPqPct  *float64 `json:"yoy_pq_pct,omitempty"`
	YoYFeePct *float64 `json:"yoy_fee_pct,omitempty"`
}

// MonthlySeries is the response of /api/history/monthly.
type MonthlySeries struct {
	ID     string        `json:"id"`
	Months []MonthlyBill `json:"months"`
	Years  []YearSummary `json:"years"`
}

// QueryMonthly returns every stored monthly bill (newest first) plus per-year
// summaries with year-over-year changes.
func (s *Store) QueryMonthly(ctx context.Context, key string) (*MonthlySeries, error) {
	if _, err := s.Household(ctx, key); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT ym, fee, pq, avg_price FROM monthly_bills WHERE household_key = ? ORDER BY ym DESC`, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &MonthlySeries{ID: key, Months: []MonthlyBill{}, Years: []YearSummary{}}
	byYear := map[int]*YearSummary{}
	byYearMonth := map[int]map[string]MonthlyBill{}
	for rows.Next() {
		var m MonthlyBill
		if err := rows.Scan(&m.YM, &m.Fee, &m.Pq, &m.AvgPrice); err != nil {
			return nil, err
		}
		out.Months = append(out.Months, m)
		if len(m.YM) < 6 {
			continue
		}
		var y int
		if _, err := fmt.Sscanf(m.YM[:4], "%d", &y); err != nil {
			continue
		}
		ys := byYear[y]
		if ys == nil {
			ys = &YearSummary{Year: y}
			byYear[y] = ys
			byYearMonth[y] = map[string]MonthlyBill{}
		}
		ys.Months++
		ys.TotalPq += m.Pq
		ys.TotalFee += m.Fee
		byYearMonth[y][m.YM[4:6]] = m
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	years := make([]int, 0, len(byYear))
	for y := range byYear {
		years = append(years, y)
	}
	// descending
	for i := 1; i < len(years); i++ {
		for j := i; j > 0 && years[j] > years[j-1]; j-- {
			years[j], years[j-1] = years[j-1], years[j]
		}
	}
	for _, y := range years {
		ys := byYear[y]
		ys.TotalPq, ys.TotalFee = round2(ys.TotalPq), round2(ys.TotalFee)
		ys.AvgPrice = avgPriceOf(ys.TotalFee, ys.TotalPq)
	}
	for _, y := range years {
		ys := byYear[y]
		if prevMonths := byYearMonth[y-1]; prevMonths != nil {
			var curPq, curFee, prevPq, prevFee float64
			for mm, cur := range byYearMonth[y] {
				if prev, ok := prevMonths[mm]; ok {
					curPq += cur.Pq
					curFee += cur.Fee
					prevPq += prev.Pq
					prevFee += prev.Fee
				}
			}
			ys.YoYPqPct = pctChange(round2(prevPq), round2(curPq))
			ys.YoYFeePct = pctChange(round2(prevFee), round2(curFee))
		}
		out.Years = append(out.Years, *ys)
	}
	return out, nil
}

func pctChange(prev, cur float64) *float64 {
	if prev <= 0 {
		return nil
	}
	v := math.Round((cur-prev)/prev*1000) / 10
	return &v
}

// MonthsAsSGCC converts stored bills to the flat sgcc.Monthly view.
func MonthsAsSGCC(in []MonthlyBill) []sgcc.Monthly {
	out := make([]sgcc.Monthly, 0, len(in))
	for _, m := range in {
		out = append(out, sgcc.Monthly{YM: m.YM, Fee: m.Fee, Pq: m.Pq})
	}
	return out
}

/* ---------------- balance ---------------- */

// BalancePoint is one stored balance snapshot.
type BalancePoint struct {
	RecordedAt string  `json:"recorded_at"`
	Mode       string  `json:"balance_mode"`
	Balance    float64 `json:"balance"`
	PrepayBal  float64 `json:"prepay_bal"`
	Payable    float64 `json:"payable"`
	SettledAmt float64 `json:"settled_amt"`
	MonthPq    float64 `json:"month_pq"`
	EstiAmt    float64 `json:"esti_amt"`
	DayNum     string  `json:"day_num,omitempty"`
}

// BalanceSeries is the response of /api/history/balance.
type BalanceSeries struct {
	ID     string         `json:"id"`
	Days   int            `json:"days"`
	Points []BalancePoint `json:"points"`
}

// QueryBalance returns balance snapshots (oldest → newest) for the last
// `days` days; days == 0 means everything.
func (s *Store) QueryBalance(ctx context.Context, key string, days int) (*BalanceSeries, error) {
	if _, err := s.Household(ctx, key); err != nil {
		return nil, err
	}
	if days < 0 {
		return nil, ErrInvalid
	}
	q := `
SELECT recorded_at, balance_mode, balance, prepay_bal, payable, settled_amt, month_pq, esti_amt, day_num
FROM balance_snapshots WHERE household_key = ?`
	args := []any{key}
	if days > 0 {
		since, _ := time.ParseInLocation("2006-01-02", dateOnly(s.now()), sgcc.Shanghai)
		q += ` AND recorded_date >= ?`
		args = append(args, since.AddDate(0, 0, -(days-1)).Format("2006-01-02"))
	}
	q += ` ORDER BY recorded_at ASC, id ASC`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &BalanceSeries{ID: key, Days: days, Points: []BalancePoint{}}
	for rows.Next() {
		var p BalancePoint
		if err := rows.Scan(&p.RecordedAt, &p.Mode, &p.Balance, &p.PrepayBal, &p.Payable, &p.SettledAmt, &p.MonthPq, &p.EstiAmt, &p.DayNum); err != nil {
			return nil, err
		}
		out.Points = append(out.Points, p)
	}
	return out, rows.Err()
}

/* ---------------- payments ---------------- */

// PaymentEntry is one stored payment record.
type PaymentEntry struct {
	sgcc.PaymentRecord
	FirstSeenAt string `json:"first_seen_at,omitempty"`
}

// PaymentSeries is the response of /api/history/payments.
type PaymentSeries struct {
	ID          string         `json:"id"`
	Limit       int            `json:"limit"`
	Payments    []PaymentEntry `json:"payments"`
	Total       int            `json:"total"`
	TotalAmount float64        `json:"total_amount"`
}

// QueryPayments returns the newest `limit` payments (limit <= 0 → all) plus
// overall totals.
func (s *Store) QueryPayments(ctx context.Context, key string, limit int) (*PaymentSeries, error) {
	if _, err := s.Household(ctx, key); err != nil {
		return nil, err
	}
	out := &PaymentSeries{ID: key, Limit: limit, Payments: []PaymentEntry{}}
	if err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*), COALESCE(SUM(amount), 0) FROM payment_records WHERE household_key = ?`, key).
		Scan(&out.Total, &out.TotalAmount); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	out.TotalAmount = round2(out.TotalAmount)
	q := `
SELECT pay_date, amount, mode, type_name, penalty, rep_amt, ded_amt, meter_amt, first_seen_at
FROM payment_records WHERE household_key = ? ORDER BY pay_date DESC, first_seen_at DESC`
	args := []any{key}
	if limit > 0 {
		q += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p PaymentEntry
		if err := rows.Scan(&p.PayDate, &p.Amount, &p.Mode, &p.TypeName, &p.Penalty, &p.RepAmt, &p.DedAmt, &p.MeterAmt, &p.FirstSeenAt); err != nil {
			return nil, err
		}
		out.Payments = append(out.Payments, p)
	}
	return out, rows.Err()
}

// PaymentsAsSGCC converts stored payments to the flat sgcc.PaymentRecord view.
func PaymentsAsSGCC(in []PaymentEntry) []sgcc.PaymentRecord {
	out := make([]sgcc.PaymentRecord, 0, len(in))
	for _, p := range in {
		out = append(out, p.PaymentRecord)
	}
	return out
}
