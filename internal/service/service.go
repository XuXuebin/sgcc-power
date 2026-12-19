package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"sgcc-power/internal/config"
	"sgcc-power/internal/history"
	"sgcc-power/internal/sgcc"
)

var (
	ErrNeedSMSCode     = errors.New("请先请求短信验证码")
	ErrAccountNotFound = errors.New("没有匹配的账号")
	ErrPersistFailed   = errors.New("保存登录状态失败")
	ErrSaveFailed      = errors.New("保存失败")
)

// HouseholdState is the flattened view of one 户号.
type HouseholdState struct {
	ID             string               `json:"id,omitempty"`
	Account        string               `json:"account"`
	Name           string               `json:"name"`
	ConsNoTail     string               `json:"cons_no_tail"`
	ProNo          string               `json:"pro_no"`
	ElecType       string               `json:"elec_type,omitempty"`
	Balance        float64              `json:"balance"`
	PrepayBal      float64              `json:"prepay_bal"`
	Payable        float64              `json:"payable"`
	MonthPq        float64              `json:"month_pq"`
	SumMoney       float64              `json:"sum_money"`
	EstiAmt        float64              `json:"esti_amt,omitempty"`
	AvgPrice       float64              `json:"avg_price,omitempty"`
	YearAvgPrice   float64              `json:"year_avg_price,omitempty"`
	ConsType       string               `json:"cons_type"`
	BalanceMode    string               `json:"balance_mode,omitempty"`
	IsPrepay       bool                 `json:"is_prepay,omitempty"`
	IsMent         string               `json:"is_ment,omitempty"`
	IsOverdue      bool                 `json:"is_overdue,omitempty"`
	DayNum         string               `json:"day_num,omitempty"`
	AmtTime        string               `json:"amt_time,omitempty"`
	Penalty        float64              `json:"penalty,omitempty"`
	PenaltyEndDate string               `json:"penalty_end_date,omitempty"`
	SettledAmt     float64              `json:"settled_amt,omitempty"`
	Days           []sgcc.DailyUsage    `json:"days"`
	LatestDay      *sgcc.DailyUsage     `json:"latest_day,omitempty"`
	LastMonth      *sgcc.Monthly        `json:"last_month,omitempty"`
	Months         []sgcc.Monthly       `json:"months,omitempty"`
	PowerCuts      []sgcc.PowerCut      `json:"power_cuts,omitempty"`
	Payments       []sgcc.PaymentRecord `json:"payments,omitempty"`
	Error          string               `json:"error,omitempty"`
	UpdatedAt      string               `json:"updated_at"`
}

// AccountState groups households of one login session.
type AccountState struct {
	Name       string           `json:"name"`
	PhoneMask  string           `json:"phone_mask,omitempty"`
	LoggedIn   bool             `json:"logged_in"`
	OK         bool             `json:"ok"`
	Error      string           `json:"error,omitempty"`
	LoginNeed  bool             `json:"login_expired"`
	Households []HouseholdState `json:"households"`
}

// State is the whole snapshot served to Homepage / API clients.
type State struct {
	UpdatedAt string         `json:"updated_at"`
	OK        bool           `json:"ok"`
	Accounts  []AccountState `json:"accounts"`
	Error     string         `json:"error,omitempty"`
}

// AccountSummary is the sanitized account view exposed by /api/accounts.
type AccountSummary struct {
	Name      string `json:"name"`
	PhoneMask string `json:"phone_mask"`
	LoggedIn  bool   `json:"logged_in"`
}

type pendingLogin struct {
	CodeKey      string
	BusinessType string
	Created      time.Time
	AssocID      string
}

// Service orchestrates SGCC data polling, caching, and login lifecycle.
type Service struct {
	cfg     *config.Store
	hist    *history.Store
	mu      sync.RWMutex
	state   State
	pending map[string]pendingLogin
}

// New creates a Service backed by cfg.
func New(cfg *config.Store) *Service {
	return &Service{
		cfg:     cfg,
		state:   State{OK: false, Accounts: []AccountState{}},
		pending: map[string]pendingLogin{},
	}
}

// Config returns the current persisted configuration snapshot.
func (s *Service) Config() config.Config {
	return s.cfg.Get()
}

// SetHistory enables the optional SQLite history store. When nil (the
// default) the service keeps the pure in-memory + latest.json behaviour.
func (s *Service) SetHistory(h *history.Store) { s.hist = h }

// History returns the configured history store, or nil when disabled.
func (s *Service) History() *history.Store { return s.hist }

// Snapshot returns the latest fetched state.
func (s *Service) Snapshot() State {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state
}

// SetSnapshot replaces the in-memory state snapshot.
func (s *Service) SetSnapshot(st State) {
	s.mu.Lock()
	s.state = st
	s.mu.Unlock()
}

// TriggerRefresh starts an asynchronous refresh in the background.
func (s *Service) TriggerRefresh() {
	go s.Refresh()
}

func (s *Service) interval() time.Duration {
	m := s.cfg.Get().RefreshMinutes
	if m <= 0 {
		m = 30
	}
	return time.Duration(m) * time.Minute
}

// Loop periodically refreshes all accounts according to RefreshMinutes.
func (s *Service) Loop() {
	for {
		d := s.interval()
		log.Printf("next refresh in %s", d)
		time.Sleep(d)
		s.Refresh()
	}
}

// Refresh re-fetches every account and every household.
func (s *Service) Refresh() {
	cfg := s.cfg.Get()
	now := time.Now().In(sgcc.Shanghai)
	st := State{UpdatedAt: now.Format("2006-01-02 15:04:05"), OK: true}
	start := now.AddDate(0, 0, -7).Format("2006-01-02")
	end := now.Format("2006-01-02")

	for i := range cfg.Accounts {
		acc := cfg.Accounts[i]
		as := AccountState{
			Name:      acc.Name,
			PhoneMask: config.MaskPhone(acc.Phone),
			LoggedIn:  acc.Token != "",
			OK:        true,
		}
		if acc.Name == "" {
			as.Name = fmt.Sprintf("账号%d", i+1)
		}
		client := sgcc.NewClient(&acc)
		list, err := client.ConsList()
		if err != nil {
			as.OK = false
			as.Error = sgcc.SanitizeForLog(err.Error())
			as.LoginNeed = errors.Is(err, sgcc.ErrLoginExpired)
			st.OK = false
			st.Accounts = append(st.Accounts, as)
			log.Printf("account %s: household list failed: %s", as.Name, as.Error)
			continue
		}
		var allowed []sgcc.HouseholdInfo
		for _, h := range list {
			if allowsHousehold(acc, h) {
				allowed = append(allowed, h)
			}
		}
		var cutsByCons map[string][]sgcc.PowerCut
		if len(allowed) > 0 {
			hhList := make([]sgcc.Household, len(allowed))
			for j, h := range allowed {
				hhList[j] = h.Household
			}
			var cutErr error
			cutsByCons, cutErr = client.PowerCuts(hhList)
			if cutErr != nil {
				log.Printf("account %s: power cuts query failed: %s", as.Name, sgcc.SanitizeForLog(cutErr.Error()))
			}
		}
		for _, h := range allowed {
			key := history.HouseholdKey(h.ProNo, h.ConsNoDst, h.ConsNo)
			hs, rec := s.fetchHousehold(client, h, start, end, now.Year())
			hs.ID = key
			hs.Account = as.Name
			rec.AccountName = as.Name
			if s.hist != nil {
				// The household row must exist before either backfill helper
				// can record its progress.
				s.persistHousehold(rec, now)
				s.backfillDaily(client, h, rec, now)
				s.backfillPrevYear(client, h, hs, rec, now)
				s.mergeHistory(&hs, key)
			}
			if cuts := cutsByCons[h.ConsNo]; len(cuts) > 0 {
				hs.PowerCuts = cuts
			} else if cuts := cutsByCons[h.ConsNoDst]; len(cuts) > 0 {
				hs.PowerCuts = cuts
			}
			as.Households = append(as.Households, hs)
			if hs.Error != "" {
				as.OK = false
				st.OK = false
			}
		}
		if len(as.Households) == 0 {
			as.OK = false
			as.Error = "没有匹配的户号"
			st.OK = false
		}
		st.Accounts = append(st.Accounts, as)
	}

	s.mu.Lock()
	s.state = st
	s.mu.Unlock()

	s.writeSnapshot(st)
}

// historyIOTimeout bounds each SQLite interaction during a refresh.
const historyIOTimeout = 10 * time.Second

func needsBackfill(done, target int) bool {
	return done < target
}

// dailyBackfillDays matches the widest observed useful window in c11/f01.
// The API accepts it; dates before the account actually had data come back as
// zero-only days and are safely persisted by the normal non-zero-protected path.
const dailyBackfillDays = 730

// backfillDaily fetches long-range daily usage once per household so a newly
// added account immediately has history instead of waiting for daily refreshes
// to accumulate it. A successful upstream call is marked even when the meter
// has no usable rows; transient network/API failures are retried next refresh.
func (s *Service) backfillDaily(c *sgcc.Client, h sgcc.HouseholdInfo, rec history.HouseholdRecord, now time.Time) {
	ctx, cancel := context.WithTimeout(context.Background(), historyIOTimeout)
	defer cancel()
	done, err := s.hist.DailyBackfillDays(ctx, rec.Key)
	if err != nil && !errors.Is(err, history.ErrNotFound) {
		log.Printf("household %s: daily backfill check failed: %v", rec.ConsNoTail, err)
		return
	}
	if !needsBackfill(done, dailyBackfillDays) {
		return
	}
	start := now.AddDate(0, 0, -dailyBackfillDays).Format("2006-01-02")
	end := now.Format("2006-01-02")
	days, _, err := c.Daily(h.Household, rec.ConsType, start, end)
	if err != nil {
		log.Printf("household %s: daily backfill %d days failed: %s", rec.ConsNoTail, dailyBackfillDays, sgcc.SanitizeForLog(err.Error()))
		return
	}
	backfill := history.HouseholdRecord{
		Key:         rec.Key,
		AccountName: rec.AccountName,
		ConsName:    rec.ConsName,
		ConsNoTail:  rec.ConsNoTail,
		ProNo:       rec.ProNo,
		ElecType:    rec.ElecType,
		ConsType:    rec.ConsType,
		At:          now,
		Days:        days,
	}
	if err := s.hist.RecordHouseholdSnapshot(ctx, backfill); err != nil {
		log.Printf("household %s: daily backfill store failed: %v", rec.ConsNoTail, err)
		return
	}
	if err := s.hist.MarkDailyBackfill(ctx, rec.Key, dailyBackfillDays); err != nil {
		log.Printf("household %s: mark daily backfill failed: %v", rec.ConsNoTail, err)
	}
}

// backfillPrevYear fetches last year's bills once per household (and again
// after each New Year) so that monthly history accumulates across years.
func (s *Service) backfillPrevYear(c *sgcc.Client, h sgcc.HouseholdInfo, hs HouseholdState, rec history.HouseholdRecord, now time.Time) {
	ctx, cancel := context.WithTimeout(context.Background(), historyIOTimeout)
	defer cancel()
	target := now.Year() - 1
	done, err := s.hist.BackfillYear(ctx, rec.Key)
	if err != nil && !errors.Is(err, history.ErrNotFound) {
		log.Printf("household %s: backfill check failed: %v", hs.ConsNoTail, err)
		return
	}
	if !needsBackfill(done, target) {
		return
	}
	months, err := c.Monthly(h.Household, target)
	if err != nil {
		log.Printf("household %s: backfill %d bills failed: %s", hs.ConsNoTail, target, sgcc.SanitizeForLog(err.Error()))
		return
	}
	if err := s.hist.RecordMonths(ctx, rec, months); err != nil {
		log.Printf("household %s: backfill %d bills store failed: %v", hs.ConsNoTail, target, err)
		return
	}
	// Mark as attempted even with an empty list to avoid re-querying every cycle.
	if err := s.hist.MarkBackfillYear(ctx, rec.Key, target); err != nil {
		log.Printf("household %s: mark backfill year failed: %v", hs.ConsNoTail, err)
	}
}

// persistHousehold stores one refresh snapshot when at least one sub-call
// produced usable data.
func (s *Service) persistHousehold(rec history.HouseholdRecord, now time.Time) {
	if rec.Balance == nil && rec.Days == nil && rec.Months == nil && rec.Payments == nil {
		return
	}
	rec.At = now
	ctx, cancel := context.WithTimeout(context.Background(), historyIOTimeout)
	defer cancel()
	if err := s.hist.RecordHouseholdSnapshot(ctx, rec); err != nil {
		log.Printf("household %s: history write failed: %v", rec.ConsNoTail, err)
	}
}

// mergeHistory folds the accumulated SQLite data into the view: full
// cross-year bills, recent payments, and local fallbacks for sub-calls that
// failed this round. Days stay a 7-day window for API compatibility.
func (s *Service) mergeHistory(hs *HouseholdState, key string) {
	ctx, cancel := context.WithTimeout(context.Background(), historyIOTimeout)
	defer cancel()
	if ms, err := s.hist.QueryMonthly(ctx, key); err == nil && len(ms.Months) > 0 {
		hs.Months = history.MonthsAsSGCC(ms.Months)
		if hs.LastMonth == nil {
			hs.LastMonth = &hs.Months[0]
		}
	} else if err != nil {
		log.Printf("household %s: history months read failed: %v", hs.ConsNoTail, err)
	}
	hs.AvgPrice, hs.YearAvgPrice = CalcAvgPrices(hs.Months, hs.LastMonth)
	if len(hs.Days) == 0 {
		if ds, err := s.hist.QueryDaily(ctx, key, "", "", 7); err == nil && len(ds.Days) > 0 {
			hs.Days = make([]sgcc.DailyUsage, 0, len(ds.Days))
			for _, p := range ds.Days {
				hs.Days = append(hs.Days, sgcc.DailyUsage{Date: p.Date, Total: p.Total, Valley: p.Valley, Flat: p.Flat, Peak: p.Peak, Tip: p.Tip})
			}
			hs.LatestDay = latestNonZeroDay(hs.Days)
		}
	}
	if ps, err := s.hist.QueryPayments(ctx, key, 50); err == nil && len(ps.Payments) > 0 {
		hs.Payments = history.PaymentsAsSGCC(ps.Payments)
	}
}

func latestNonZeroDay(days []sgcc.DailyUsage) *sgcc.DailyUsage {
	for i := len(days) - 1; i >= 0; i-- {
		if days[i].Total > 0 {
			d := days[i]
			return &d
		}
	}
	if len(days) > 0 {
		d := days[len(days)-1]
		return &d
	}
	return nil
}

func allowsHousehold(a config.Account, h sgcc.HouseholdInfo) bool {
	if len(a.Only) == 0 {
		return true
	}
	for _, want := range a.Only {
		if want == "" {
			continue
		}
		if strings.Contains(h.ConsNoDst, want) || strings.Contains(h.ConsNo, want) {
			return true
		}
	}
	return false
}

// BalanceResolution holds the resolved SGCC 3-state balance/arrears/settled display model.
type BalanceResolution struct {
	Mode           string
	Balance        float64
	PrepayBal      float64
	SumMoney       float64
	Payable        float64
	SettledAmt     float64
	IsPrepay       bool
	IsMent         string
	IsOverdue      bool
	DayNum         string
	AmtTime        string
	Penalty        float64
	PenaltyEndDate string
}

func cleanDayNum(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || s == "-" || s == "--" {
		return ""
	}
	if v, err := strconv.ParseFloat(s, 64); err == nil && v <= 0 {
		return ""
	}
	return s
}

// ResolveBalance applies SGCC's official HeadHouseAdapter 3-state logic to c16/f01 fields.
func ResolveBalance(bal map[string]any, fallbackSum float64, lastMonth *sgcc.Monthly) BalanceResolution {
	acctBal := sgcc.Num(bal["accountBalance"])
	prepayBal := sgcc.Num(bal["prepayBal"])
	sumMoney := sgcc.Num(bal["sumMoney"])
	if sumMoney == 0 {
		sumMoney = fallbackSum
	}

	rawConsType := strings.TrimSpace(sgcc.Str(bal["consType"]))
	isMent := strings.TrimSpace(sgcc.Str(bal["isMent"]))
	isOverdue := strings.TrimSpace(sgcc.Str(bal["isOverdue"])) == "1"
	dayNum := cleanDayNum(sgcc.Str(bal["dayNum"]))
	amtTime := strings.TrimSpace(sgcc.Str(bal["amtTime"]))
	penalty := sgcc.Num(bal["penalty"])
	penaltyEndDate := strings.TrimSpace(sgcc.Str(bal["penaltyEndDate"]))

	res := BalanceResolution{
		PrepayBal:      prepayBal,
		SumMoney:       sumMoney,
		IsMent:         isMent,
		IsOverdue:      isOverdue,
		DayNum:         dayNum,
		AmtTime:        amtTime,
		Penalty:        penalty,
		PenaltyEndDate: penaltyEndDate,
	}

	switch {
	case rawConsType == "1":
		res.Mode = "balance"
		res.IsPrepay = true
		res.Balance = sumMoney
		if res.Balance == 0 {
			res.Balance = acctBal
		}
		if res.Balance == 0 {
			res.Balance = prepayBal
		}
	case rawConsType != "":
		if isMent == "0" {
			res.Mode = "arrears"
			res.Balance = acctBal
			if res.Balance == 0 {
				res.Balance = prepayBal
			}
			res.Payable = sumMoney
		} else if acctBal > 0 {
			res.Mode = "balance"
			res.Balance = acctBal
			res.SettledAmt = sumMoney
		} else if sumMoney > 0 {
			res.Mode = "settled"
			res.Balance = 0
			res.SettledAmt = sumMoney
		} else {
			res.Mode = "balance"
			res.Balance = prepayBal
		}
	default:
		res.Mode = "balance"
		res.Balance = acctBal
		if res.Balance == 0 {
			res.Balance = prepayBal
		}
		if sumMoney > 0 && (lastMonth == nil || sumMoney != lastMonth.Fee) {
			res.Balance = sumMoney
		}
	}
	return res
}

func (s *Service) fetchHousehold(c *sgcc.Client, h sgcc.HouseholdInfo, start, end string, year int) (HouseholdState, history.HouseholdRecord) {
	hs := HouseholdState{
		Account:    "",
		Name:       h.ConsName,
		ConsNoTail: tailOf(h.ConsNoDst),
		ProNo:      h.ProNo,
		ElecType:   h.ElecType,
		SumMoney:   h.SumMoney,
		ConsType:   h.ConsType,
		UpdatedAt:  time.Now().In(sgcc.Shanghai).Format("2006-01-02 15:04:05"),
	}
	rec := history.HouseholdRecord{
		Key:        history.HouseholdKey(h.ProNo, h.ConsNoDst, h.ConsNo),
		ConsName:   hs.Name,
		ConsNoTail: hs.ConsNoTail,
		ProNo:      h.ProNo,
		ElecType:   h.ElecType,
		ConsType:   h.ConsType,
	}
	if hs.Name == "" {
		hs.Name = "户号 " + hs.ConsNoTail
		rec.ConsName = hs.Name
	}
	bal, err := c.Balance(h.Household)
	if err != nil {
		hs.Error = sgcc.SanitizeForLog(err.Error())
	} else {
		hs.MonthPq = sgcc.Num(bal["totalPq"])
		if hs.MonthPq == 0 {
			hs.MonthPq = h.TotalPq
		}
		hs.EstiAmt = sgcc.Num(bal["estiAmt"])
	}
	if v, err := c.Arrearage(h.Household); err == nil {
		hs.Payable = v
	}
	if days, total, err := c.Daily(h.Household, h.ConsType, start, end); err == nil {
		rec.Days = days
		hs.Days = days
		if hs.MonthPq == 0 {
			hs.MonthPq = total
		}
		for i := range days {
			d := days[i]
			if d.Total > 0 {
				hs.LatestDay = &d
				break
			}
			if hs.LatestDay == nil {
				hs.LatestDay = &d
			}
		}
	} else if hs.Error == "" {
		hs.Error = sgcc.SanitizeForLog(err.Error())
	}
	if months, err := c.Monthly(h.Household, year); err == nil && len(months) > 0 {
		rec.Months = months
		hs.Months = months
		best := months[0]
		for _, m := range months {
			if m.YM > best.YM {
				best = m
			}
		}
		hs.LastMonth = &best
	}

	res := ResolveBalance(bal, h.SumMoney, hs.LastMonth)
	hs.Balance = res.Balance
	hs.PrepayBal = res.PrepayBal
	hs.SumMoney = res.SumMoney
	hs.BalanceMode = res.Mode
	hs.IsPrepay = res.IsPrepay
	hs.IsMent = res.IsMent
	hs.IsOverdue = res.IsOverdue
	hs.DayNum = res.DayNum
	hs.AmtTime = res.AmtTime
	hs.Penalty = res.Penalty
	hs.PenaltyEndDate = res.PenaltyEndDate
	hs.SettledAmt = res.SettledAmt
	if hs.Payable == 0 && res.Payable > 0 {
		hs.Payable = res.Payable
	}
	hs.AvgPrice, hs.YearAvgPrice = CalcAvgPrices(hs.Months, hs.LastMonth)

	if pays, err := c.PaymentRecords(h.Household, 1); err == nil && len(pays) > 0 {
		rec.Payments = pays
		hs.Payments = pays
	}
	if bal != nil {
		rec.Balance = &history.Balance{
			Mode: hs.BalanceMode, Balance: hs.Balance, PrepayBal: hs.PrepayBal, Payable: hs.Payable,
			SettledAmt: hs.SettledAmt, MonthPq: hs.MonthPq, EstiAmt: hs.EstiAmt, DayNum: hs.DayNum,
		}
	}
	return hs, rec
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}

// CalcAvgPrices computes the latest month's unit price and the latest year's
// weighted average unit price from settled monthly bills.
func CalcAvgPrices(months []sgcc.Monthly, last *sgcc.Monthly) (avgPrice, yearAvgPrice float64) {
	if last != nil && last.Fee > 0 && last.Pq > 0 {
		avgPrice = round4(last.Fee / last.Pq)
	}
	latestYear := ""
	for _, m := range months {
		if len(m.YM) >= 4 && m.YM[:4] > latestYear {
			latestYear = m.YM[:4]
		}
	}
	if latestYear == "" {
		return avgPrice, 0
	}
	var sumFee, sumPq float64
	for _, m := range months {
		if len(m.YM) >= 4 && m.YM[:4] == latestYear && m.Fee > 0 && m.Pq > 0 {
			sumFee += m.Fee
			sumPq += m.Pq
		}
	}
	if sumFee > 0 && sumPq > 0 {
		yearAvgPrice = round4(sumFee / sumPq)
	}
	return avgPrice, yearAvgPrice
}

func tailOf(s string) string {
	if len(s) <= 6 {
		return s
	}
	return s[len(s)-6:]
}

func (s *Service) writeSnapshot(st State) {
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return
	}
	dir := s.cfg.Dir()
	tmp := filepath.Join(dir, "latest.json.tmp")
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, filepath.Join(dir, "latest.json"))
}

// SendLoginSMS requests a login SMS code for phone and remembers the pending codeKey.
func (s *Service) SendLoginSMS(phone string) (string, error) {
	acc := s.accountByPhone(phone)
	if acc == nil {
		// 新手机号：用独立的临时账号发起验证码请求，避免套用已有账号的身份。
		acc = &config.Account{Phone: phone, AssocID: sgcc.RandomKey(32)}
	}
	c := sgcc.NewClient(acc)
	codeKey, businessType, err := c.SendSMSCode(phone)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.pending[phone] = pendingLogin{
		CodeKey:      codeKey,
		BusinessType: businessType,
		Created:      time.Now(),
		AssocID:      acc.AssocID,
	}
	s.mu.Unlock()
	return codeKey, nil
}

// VerifyLoginSMS exchanges the SMS code, persists the token, and refreshes in the background.
func (s *Service) VerifyLoginSMS(phone, code, codeKey string) error {
	s.mu.RLock()
	p := s.pending[phone]
	s.mu.RUnlock()
	if codeKey != "" {
		p.CodeKey = codeKey
	}
	if p.CodeKey == "" {
		return ErrNeedSMSCode
	}
	acc := s.accountByPhone(phone)
	if acc == nil {
		assoc := p.AssocID
		if assoc == "" {
			assoc = sgcc.RandomKey(32)
		}
		acc = &config.Account{Phone: phone, AssocID: assoc}
	}
	c := sgcc.NewClient(acc)
	token, userID, err := c.LoginSMS(phone, code, p.CodeKey, p.BusinessType)
	if err != nil {
		return err
	}
	assocID := c.Account().AssocID
	if err := s.cfg.Update(func(cfg *config.Config) {
		for i := range cfg.Accounts {
			// 只按手机号匹配，绝不用名字兜底：否则新增手机号会覆盖已有账号。
			if cfg.Accounts[i].Phone == phone {
				cfg.Accounts[i].Token = token
				if userID != "" {
					cfg.Accounts[i].UserID = userID
				}
				if cfg.Accounts[i].AssocID == "" {
					cfg.Accounts[i].AssocID = assocID
				}
				return
			}
		}
		cfg.Accounts = append(cfg.Accounts, config.Account{
			Name:    uniqueAccountName(cfg, phone),
			Token:   token,
			UserID:  userID,
			Phone:   phone,
			AssocID: assocID,
		})
	}); err != nil {
		return ErrPersistFailed
	}
	// 已消费的验证码立即作废，避免同一条码被重复用来登录。
	s.mu.Lock()
	delete(s.pending, phone)
	s.mu.Unlock()
	s.TriggerRefresh()
	return nil
}

// Logout clears the stored token for accounts matching target (by phone or name).
func (s *Service) Logout(target string) error {
	found := false
	if err := s.cfg.Update(func(cfg *config.Config) {
		for i := range cfg.Accounts {
			if cfg.Accounts[i].Phone == target || cfg.Accounts[i].Name == target {
				cfg.Accounts[i].Token = ""
				cfg.Accounts[i].UserID = ""
				found = true
			}
		}
	}); err != nil {
		return ErrSaveFailed
	}
	if !found {
		return ErrAccountNotFound
	}
	s.TriggerRefresh()
	return nil
}

// Accounts returns sanitized account summaries for display.
func (s *Service) Accounts() []AccountSummary {
	cfg := s.cfg.Get()
	out := make([]AccountSummary, 0, len(cfg.Accounts))
	for _, a := range cfg.Accounts {
		out = append(out, AccountSummary{
			Name:      a.Name,
			PhoneMask: config.MaskPhone(a.Phone),
			LoggedIn:  a.Token != "",
		})
	}
	return out
}

func (s *Service) accountByPhone(phone string) *config.Account {
	cfg := s.cfg.Get()
	for i := range cfg.Accounts {
		if cfg.Accounts[i].Phone == phone {
			acc := cfg.Accounts[i]
			return &acc
		}
	}
	return nil
}

func uniqueAccountName(cfg *config.Config, phone string) string {
	base := config.MaskPhone(phone)
	if base == "" {
		base = "账号"
	}
	name := base
	for n := 2; ; n++ {
		used := false
		for i := range cfg.Accounts {
			if cfg.Accounts[i].Name == name {
				used = true
				break
			}
		}
		if !used {
			return name
		}
		name = fmt.Sprintf("%s-%d", base, n)
	}
}
