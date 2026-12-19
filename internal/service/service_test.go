package service

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"sgcc-power/internal/config"
	"sgcc-power/internal/history"
	"sgcc-power/internal/sgcc"
)

func historyRowCount(t *testing.T, h *history.Store, key string) int {
	t.Helper()
	ctx := t.Context()
	n := 0
	if d, err := h.QueryDaily(ctx, key, "2000-01-01", "2999-12-31", 0); err == nil {
		n += len(d.Days)
	}
	if m, err := h.QueryMonthly(ctx, key); err == nil {
		n += len(m.Months)
	}
	if p, err := h.QueryPayments(ctx, key, 0); err == nil {
		n += p.Total
	}
	if b, err := h.QueryBalance(ctx, key, 0); err == nil {
		n += len(b.Points)
	}
	return n
}

func TestHistoryPersistAndMerge(t *testing.T) {
	dir := t.TempDir()
	cfg, err := config.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	hist, err := history.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer hist.Close()
	svc := New(cfg)
	if svc.History() != nil {
		t.Fatal("history must be nil by default")
	}
	svc.SetHistory(hist)

	now := time.Date(2026, 12, 18, 8, 0, 0, 0, sgcc.Shanghai)
	key := history.HouseholdKey("33", "0000123456", "")
	rec := history.HouseholdRecord{
		Key: key, AccountName: "家里", ConsName: "主宅", ConsNoTail: "123456", ProNo: "33", ConsType: "01",
		Days: []sgcc.DailyUsage{
			{Date: "2026-12-15", Total: 5.0, Valley: 1, Flat: 2, Peak: 2, Tip: 0},
			{Date: "2026-12-17", Total: 9.25, Valley: 1, Flat: 4, Peak: 4, Tip: 0.25},
			{Date: "2026-12-18", Total: 0},
		},
		Months:   []sgcc.Monthly{{YM: "202611", Fee: 108, Pq: 200}},
		Payments: []sgcc.PaymentRecord{{PayDate: "2026-11-20 10:00:00", Amount: 100, Mode: "微信"}},
		Balance:  &history.Balance{Mode: "balance", Balance: 50, MonthPq: 9.25},
	}
	svc.persistHousehold(rec, now)
	// Previous-year bills as the backfill would store them.
	rec.At = now
	if err := hist.RecordMonths(t.Context(), rec, []sgcc.Monthly{{YM: "202512", Fee: 120, Pq: 240}}); err != nil {
		t.Fatal(err)
	}
	if err := hist.MarkBackfillYear(t.Context(), key, 2025); err != nil {
		t.Fatal(err)
	}

	// A round where every sub-call failed: history fills the gaps.
	hs := HouseholdState{Name: "主宅", ConsNoTail: "123456"}
	svc.mergeHistory(&hs, key)
	if len(hs.Months) != 2 || hs.Months[0].YM != "202611" || hs.LastMonth == nil || hs.LastMonth.YM != "202611" {
		t.Fatalf("months not merged from history: %+v", hs.Months)
	}
	if hs.YearAvgPrice != 0.54 {
		t.Fatalf("YearAvgPrice = %v, want 0.54", hs.YearAvgPrice)
	}
	if len(hs.Days) != 3 || hs.LatestDay == nil || hs.LatestDay.Date != "2026-12-17" || hs.LatestDay.Total != 9.25 {
		t.Fatalf("days/LatestDay not filled with newest non-zero day: days=%+v latest=%+v", hs.Days, hs.LatestDay)
	}
	if len(hs.Payments) != 1 || hs.Payments[0].Amount != 100 {
		t.Fatalf("payments not filled from history: %+v", hs.Payments)
	}

	// Days returned by the API this round must not be replaced by history.
	hs2 := HouseholdState{Days: []sgcc.DailyUsage{{Date: "2026-12-18", Total: 1}}}
	svc.mergeHistory(&hs2, key)
	if len(hs2.Days) != 1 || hs2.Days[0].Date != "2026-12-18" {
		t.Fatalf("fresh days overwritten: %+v", hs2.Days)
	}

	// The privacy id is exposed for the frontend; the full 户号 never is.
	hs.ID = key
	raw, _ := json.Marshal(hs)
	var parsed map[string]any
	_ = json.Unmarshal(raw, &parsed)
	if parsed["id"] != key {
		t.Fatalf("id = %v, want %s", parsed["id"], key)
	}
	if bytes.Contains(raw, []byte("0000123456")) {
		t.Fatal("state JSON leaked the full household number")
	}
	// Nothing is persisted for an all-failed round.
	before := historyRowCount(t, hist, key)
	svc.persistHousehold(history.HouseholdRecord{Key: key}, now)
	if after := historyRowCount(t, hist, key); after != before {
		t.Fatalf("all-failed round wrote rows: %d -> %d", before, after)
	}
}

func TestNeedsBackfillYearRollover(t *testing.T) {
	if !needsBackfill(0, 2025) {
		t.Fatal("initial household must need backfill")
	}
	if needsBackfill(2025, 2025) {
		t.Fatal("already backfilled 2025 must skip")
	}
	if !needsBackfill(2025, 2026) {
		t.Fatal("year rollover to 2027 (target 2026) must backfill")
	}
}

func TestAccountStateLoggedInJSON(t *testing.T) {
	st := State{
		UpdatedAt: "2026-12-17 18:00:00",
		OK:        true,
		Accounts: []AccountState{
			{Name: "家里", PhoneMask: "138****5678", LoggedIn: true, OK: true},
			{Name: "老家", PhoneMask: "139****1234", LoggedIn: false, OK: false, Error: "还没有登录国网账号"},
		},
	}
	raw, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	accts := parsed["accounts"].([]any)
	a0 := accts[0].(map[string]any)
	a1 := accts[1].(map[string]any)
	if a0["logged_in"] != true {
		t.Fatalf("a0.logged_in = %v, want true", a0["logged_in"])
	}
	if a1["logged_in"] != false {
		t.Fatalf("a1.logged_in = %v, want false", a1["logged_in"])
	}
}

func TestCalcAvgPrices(t *testing.T) {
	months := []sgcc.Monthly{
		{YM: "202611", Fee: 108.0, Pq: 200.0},
		{YM: "202610", Fee: 60.0, Pq: 100.0},
		{YM: "202609", Fee: 20.0, Pq: 0},     // zero pq ignored
		{YM: "202512", Fee: 999.0, Pq: 10.0}, // previous year ignored for YearAvgPrice
	}
	last := &months[0]
	avg, yearAvg := CalcAvgPrices(months, last)
	if avg != 0.54 {
		t.Fatalf("avg = %v, want 0.54", avg)
	}
	// 2026 valid total: fee 168 / pq 300 = 0.56
	if yearAvg != 0.56 {
		t.Fatalf("yearAvg = %v, want 0.56", yearAvg)
	}

	avgZero, yearZero := CalcAvgPrices([]sgcc.Monthly{{YM: "202611", Fee: 10, Pq: 0}}, &sgcc.Monthly{YM: "202611", Fee: 10, Pq: 0})
	if avgZero != 0 || yearZero != 0 {
		t.Fatalf("zero pq produced non-zero avg: %v, %v", avgZero, yearZero)
	}
}

func TestCleanDayNum(t *testing.T) {
	cases := map[string]string{
		"":     "",
		"  ":   "",
		"-":    "",
		"--":   "",
		"0":    "",
		"-3":   "",
		" 12 ": "12",
		"45":   "45",
	}
	for in, want := range cases {
		if got := cleanDayNum(in); got != want {
			t.Errorf("cleanDayNum(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestResolveBalance(t *testing.T) {
	lm := &sgcc.Monthly{YM: "202611", Fee: 100.0, Pq: 200}

	// Case A: Prepaid (consType == "1")
	t.Run("prepaid", func(t *testing.T) {
		res := ResolveBalance(map[string]any{
			"consType":       "1",
			"sumMoney":       "127.05",
			"accountBalance": "10.00",
			"prepayBal":      "20.00",
			"dayNum":         "18",
			"amtTime":        "2026-12-17 08:00:00",
		}, 0, lm)
		if res.Mode != "balance" || !res.IsPrepay || res.Balance != 127.05 || res.DayNum != "18" || res.AmtTime != "2026-12-17 08:00:00" {
			t.Fatalf("unexpected prepaid resolution: %+v", res)
		}
	})

	// Case B1: Postpaid arrears (consType != "1", isMent == "0")
	t.Run("postpaid_arrears", func(t *testing.T) {
		res := ResolveBalance(map[string]any{
			"consType":       "0",
			"isMent":         "0",
			"isOverdue":      "1",
			"sumMoney":       "88.50",
			"accountBalance": "0",
			"penalty":        "2.35",
			"penaltyEndDate": "2026-12-20",
			"dayNum":         "--",
		}, 0, lm)
		if res.Mode != "arrears" || res.IsPrepay || !res.IsOverdue || res.Payable != 88.50 || res.Penalty != 2.35 || res.DayNum != "" {
			t.Fatalf("unexpected arrears resolution: %+v", res)
		}
	})

	// Case B2: Postpaid settled with positive accountBalance
	t.Run("postpaid_settled_with_wallet_balance", func(t *testing.T) {
		res := ResolveBalance(map[string]any{
			"consType":       "2",
			"isMent":         "1",
			"sumMoney":       "100.00",
			"accountBalance": "45.60",
		}, 0, lm)
		if res.Mode != "balance" || res.Balance != 45.60 || res.SettledAmt != 100.00 {
			t.Fatalf("unexpected settled+wallet resolution: %+v", res)
		}
	})

	// Case B3: Postpaid settled without accountBalance
	t.Run("postpaid_settled_no_balance", func(t *testing.T) {
		res := ResolveBalance(map[string]any{
			"consType":       "0",
			"isMent":         "1",
			"sumMoney":       "100.00",
			"accountBalance": "0",
		}, 0, lm)
		if res.Mode != "settled" || res.Balance != 0 || res.SettledAmt != 100.00 {
			t.Fatalf("unexpected settled resolution: %+v", res)
		}
	})

	// Case C: Fallback when consType is empty
	t.Run("fallback_empty_constype", func(t *testing.T) {
		res := ResolveBalance(map[string]any{
			"accountBalance": "50.00",
			"sumMoney":       "127.05",
		}, 0, lm)
		if res.Mode != "balance" || res.Balance != 127.05 {
			t.Fatalf("unexpected fallback resolution: %+v", res)
		}

		// When sumMoney equals lastMonth.Fee, keep accountBalance.
		resDup := ResolveBalance(map[string]any{
			"accountBalance": "50.00",
			"sumMoney":       "100.00",
		}, 0, lm)
		if resDup.Mode != "balance" || resDup.Balance != 50.00 {
			t.Fatalf("unexpected fallback dup-fee resolution: %+v", resDup)
		}
	})
}
