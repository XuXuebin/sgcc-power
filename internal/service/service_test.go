package service

import (
	"encoding/json"
	"testing"

	"sgcc-power/internal/sgcc"
)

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
