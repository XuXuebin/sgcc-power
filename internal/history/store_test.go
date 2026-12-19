package history

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"sgcc-power/internal/sgcc"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func sampleRecord(key string, at time.Time) HouseholdRecord {
	return HouseholdRecord{
		Key: key, AccountName: "家里", ConsName: "主宅", ConsNoTail: "123456",
		ProNo: "33", ElecType: "02", ConsType: "01", At: at,
		Days: []sgcc.DailyUsage{{Date: "2026-12-10", Total: 12.5, Valley: 3, Flat: 5, Peak: 4, Tip: 0.5}},
		Months: []sgcc.Monthly{
			{YM: "202611", Fee: 108, Pq: 200},
			{YM: "202511", Fee: 90, Pq: 180},
		},
		Payments: []sgcc.PaymentRecord{{PayDate: "2026-11-20 10:00:00", Amount: 100, Mode: "微信", MeterAmt: 100}},
		Balance:  &Balance{Mode: "balance", Balance: 127.05, MonthPq: 42.5, DayNum: "18"},
	}
}

func TestHouseholdKeyIsDeterministicAndTruncated(t *testing.T) {
	a := HouseholdKey("33", "dst-001", "cons-001")
	b := HouseholdKey("33", "", "cons-001")
	c := HouseholdKey("33", "dst-001", "other")
	if len(a) != 16 {
		t.Fatalf("key length = %d, want 16", len(a))
	}
	if a != HouseholdKey("33", "dst-001", "cons-001") {
		t.Fatal("key not deterministic")
	}
	// consNo is only a fallback when consNoDst is empty.
	if a == b {
		t.Fatalf("raw id must come from consNoDst first: a=%s b=%s", a, b)
	}
	if a != c {
		t.Fatalf("consNo must be ignored when consNoDst is set: a=%s c=%s", a, c)
	}
	if a == HouseholdKey("33", "other", "cons-001") {
		t.Fatal("different consNoDst must yield different keys")
	}
	if HouseholdKey("33", "x", "") == HouseholdKey("31", "x", "") {
		t.Fatal("province must be part of the key")
	}
	for i := 0; i < len(a); i++ {
		if !strings.ContainsRune("0123456789abcdef", rune(a[i])) {
			t.Fatalf("key %q contains non-hex rune", a)
		}
	}
}

func TestOpenMigratesAndSetsPermissions(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	var v int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil || v != schemaVersion {
		t.Fatalf("user_version = %d, %v; want %d", v, err, schemaVersion)
	}
	var jm string
	_ = s.db.QueryRow(`PRAGMA journal_mode`).Scan(&jm)
	if jm != "wal" {
		t.Fatalf("journal_mode = %q, want wal", jm)
	}
	var fk int
	_ = s.db.QueryRow(`PRAGMA foreign_keys`).Scan(&fk)
	if fk != 1 {
		t.Fatalf("foreign_keys = %d, want 1", fk)
	}
	_ = s.Close()

	fi, err := os.Stat(filepath.Join(dir, DBFile))
	if err != nil {
		t.Fatal(err)
	}
	if perm := fi.Mode().Perm(); perm != 0o600 {
		t.Fatalf("db file mode = %o, want 600", perm)
	}

	// Reopening is idempotent.
	s2, err := Open(dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if err := s2.migrate(); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	_ = s2.Close()
}

func TestRecordHouseholdSnapshotDailyNonZeroProtection(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 18, 8, 0, 0, 0, sgcc.Shanghai)
	r := sampleRecord("k1", at)
	if err := s.RecordHouseholdSnapshot(ctx, r); err != nil {
		t.Fatalf("record: %v", err)
	}
	got, err := s.QueryDaily(ctx, "k1", "2026-12-01", "2026-12-31", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Days) != 1 || got.Days[0].Total != 12.5 || got.Summary.Total != 12.5 || got.Summary.AvgDaily != 12.5 {
		t.Fatalf("unexpected series: %+v", got)
	}

	// Upstream glitch returns 0 for a day already recorded: must not overwrite.
	glitch := r
	glitch.Days = []sgcc.DailyUsage{{Date: "2026-12-10", Total: 0}}
	glitch.Balance = nil
	glitch.Payments = nil
	glitch.Months = nil
	if err := s.RecordHouseholdSnapshot(ctx, glitch); err != nil {
		t.Fatal(err)
	}
	got, _ = s.QueryDaily(ctx, "k1", "2026-12-01", "2026-12-31", 0)
	if got.Days[0].Total != 12.5 {
		t.Fatalf("zero glitch overwrote stored day: %+v", got.Days[0])
	}

	// A real update is applied.
	upd := r
	upd.Days = []sgcc.DailyUsage{{Date: "2026-12-10", Total: 13.5, Valley: 3, Flat: 5, Peak: 5, Tip: 0.5}}
	upd.Balance = nil
	if err := s.RecordHouseholdSnapshot(ctx, upd); err != nil {
		t.Fatal(err)
	}
	got, _ = s.QueryDaily(ctx, "k1", "2026-12-01", "2026-12-31", 0)
	if got.Days[0].Total != 13.5 {
		t.Fatalf("update not applied: %+v", got.Days[0])
	}

	// Zero stored value can be replaced by a real one, and zero-only days do not
	// dilute AvgDaily.
	zero := r
	zero.Days = []sgcc.DailyUsage{{Date: "2026-12-11", Total: 0}}
	zero.Balance = nil
	_ = s.RecordHouseholdSnapshot(ctx, zero)
	_ = s.RecordHouseholdSnapshot(ctx, upd)
	got, _ = s.QueryDaily(ctx, "k1", "2026-12-01", "2026-12-31", 0)
	if len(got.Days) != 2 {
		t.Fatalf("zero-only day should still be stored, got %d days", len(got.Days))
	}
	if got.Summary.AvgDaily != 13.5 {
		t.Fatalf("zero-only day diluted AvgDaily = %v, want 13.5", got.Summary.AvgDaily)
	}
}

func TestRecordHouseholdSnapshotBalanceDedup(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	base := time.Date(2026, 12, 18, 8, 0, 0, 0, sgcc.Shanghai)
	key := "kbal"
	mk := func(at time.Time, bal float64) HouseholdRecord {
		r := sampleRecord(key, at)
		r.Days, r.Months, r.Payments = nil, nil, nil
		r.Balance = &Balance{Mode: "balance", Balance: bal, MonthPq: 42.5, DayNum: "18"}
		return r
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.RecordHouseholdSnapshot(ctx, mk(base, 100)))                     // insert (first)
	must(s.RecordHouseholdSnapshot(ctx, mk(base.Add(30*time.Minute), 100))) // skip (same day, same values)
	must(s.RecordHouseholdSnapshot(ctx, mk(base.Add(time.Hour), 100.002)))  // skip (within tolerance)
	must(s.RecordHouseholdSnapshot(ctx, mk(base.Add(2*time.Hour), 60)))     // insert (recharge/settlement change)
	next := base.AddDate(0, 0, 1)
	must(s.RecordHouseholdSnapshot(ctx, mk(next, 60)))                     // insert (new calendar day baseline)
	must(s.RecordHouseholdSnapshot(ctx, mk(next.Add(time.Hour), 60)))      // skip
	must(s.RecordHouseholdSnapshot(ctx, mk(next.Add(2*time.Hour), 60.01))) // insert (> tolerance)

	pts, err := s.QueryBalance(ctx, key, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(pts.Points) != 4 {
		t.Fatalf("points = %d, want 4: %+v", len(pts.Points), pts.Points)
	}
	if pts.Points[0].Balance != 100 || pts.Points[1].Balance != 60 || pts.Points[3].Balance != 60.01 {
		t.Fatalf("unexpected points: %+v", pts.Points)
	}
	if pts.Points[0].RecordedAt != "2026-12-18 08:00:00" || pts.Points[2].RecordedAt[:10] != "2026-12-19" {
		t.Fatalf("timestamps not Shanghai-local: %+v", pts.Points)
	}

	// Mode change alone triggers a snapshot.
	r := mk(next.Add(3*time.Hour), 60.01)
	r.Balance.Mode = "arrears"
	r.Balance.Payable = 0
	must(s.RecordHouseholdSnapshot(ctx, r))
	pts, _ = s.QueryBalance(ctx, key, 0)
	if len(pts.Points) != 5 {
		t.Fatalf("mode change should insert, points = %d", len(pts.Points))
	}
}

func TestRecordHouseholdSnapshotPaymentsIdempotent(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 18, 8, 0, 0, 0, sgcc.Shanghai)
	r := sampleRecord("kpay", at)
	r.Balance = nil
	if err := s.RecordHouseholdSnapshot(ctx, r); err != nil {
		t.Fatal(err)
	}
	r2 := r
	r2.Days, r2.Months = nil, nil
	r2.At = at.Add(30 * time.Minute)
	if err := s.RecordHouseholdSnapshot(ctx, r2); err != nil {
		t.Fatal(err)
	}
	// Same day/amount but different mode is a distinct record.
	r3 := r2
	r3.Payments = []sgcc.PaymentRecord{{PayDate: "2026-11-20 10:00:00", Amount: 100, Mode: "支付宝", MeterAmt: 100}}
	if err := s.RecordHouseholdSnapshot(ctx, r3); err != nil {
		t.Fatal(err)
	}
	ps, err := s.QueryPayments(ctx, "kpay", 0)
	if err != nil {
		t.Fatal(err)
	}
	if ps.Total != 2 || len(ps.Payments) != 2 || ps.TotalAmount != 200 {
		t.Fatalf("unexpected payments: %+v", ps)
	}
	limited, _ := s.QueryPayments(ctx, "kpay", 1)
	if len(limited.Payments) != 1 || limited.Total != 2 {
		t.Fatalf("limit not applied: %+v", limited)
	}
	if id := PaymentRecordID("kpay", sgcc.PaymentRecord{}); len(id) != 24 {
		t.Fatalf("record id length = %d", len(id))
	}
}

func TestDailyBackfillProgress(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 18, 8, 0, 0, 0, sgcc.Shanghai)
	if err := s.RecordHouseholdSnapshot(ctx, sampleRecord("kd", at)); err != nil {
		t.Fatal(err)
	}
	if n, err := s.DailyBackfillDays(ctx, "kd"); err != nil || n != 0 {
		t.Fatalf("DailyBackfillDays = %d, %v; want 0", n, err)
	}
	if _, err := s.DailyBackfillDays(ctx, "nope"); err != ErrNotFound {
		t.Fatalf("unknown key error = %v, want ErrNotFound", err)
	}
	if err := s.MarkDailyBackfill(ctx, "kd", 730); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkDailyBackfill(ctx, "nope", 730); err != ErrNotFound {
		t.Fatalf("mark unknown key error = %v, want ErrNotFound", err)
	}
	if n, _ := s.DailyBackfillDays(ctx, "kd"); n != 730 {
		t.Fatalf("DailyBackfillDays after mark = %d, want 730", n)
	}
}

func TestMonthlyBackfillAndYearSummary(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 18, 8, 0, 0, 0, sgcc.Shanghai)
	if err := s.RecordHouseholdSnapshot(ctx, sampleRecord("km", at)); err != nil {
		t.Fatal(err)
	}
	if y, err := s.BackfillYear(ctx, "km"); err != nil || y != 0 {
		t.Fatalf("BackfillYear = %d, %v; want 0", y, err)
	}
	if _, err := s.BackfillYear(ctx, "nope"); err != ErrNotFound {
		t.Fatalf("unknown key error = %v, want ErrNotFound", err)
	}
	if err := s.MarkBackfillYear(ctx, "km", 2025); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkBackfillYear(ctx, "nope", 2025); err != ErrNotFound {
		t.Fatalf("mark unknown key error = %v, want ErrNotFound", err)
	}
	if y, _ := s.BackfillYear(ctx, "km"); y != 2025 {
		t.Fatalf("BackfillYear after mark = %d, want 2025", y)
	}

	ms, err := s.QueryMonthly(ctx, "km")
	if err != nil {
		t.Fatal(err)
	}
	if len(ms.Months) != 2 || ms.Months[0].YM != "202611" || ms.Months[0].AvgPrice != 0.54 {
		t.Fatalf("unexpected months: %+v", ms.Months)
	}
	if len(ms.Years) != 2 || ms.Years[0].Year != 2026 {
		t.Fatalf("unexpected years: %+v", ms.Years)
	}
	y26, y25 := ms.Years[0], ms.Years[1]
	if y26.TotalFee != 108 || y26.TotalPq != 200 || y26.AvgPrice != 0.54 || y26.Months != 1 {
		t.Fatalf("2026 summary wrong: %+v", y26)
	}
	if y25.YoYPqPct != nil {
		t.Fatalf("first year must not have yoy: %+v", y25)
	}
	if y26.YoYPqPct == nil || *y26.YoYPqPct != 11.1 || *y26.YoYFeePct != 20 {
		t.Fatalf("2026 yoy wrong: %+v", y26)
	}

	// Partial year YoY must compare only overlapping calendar months.
	extra := sampleRecord("km", at)
	extra.Days, extra.Payments, extra.Balance = nil, nil, nil
	extra.Months = []sgcc.Monthly{
		{YM: "202501", Fee: 500, Pq: 1000},
		{YM: "202502", Fee: 400, Pq: 800},
	}
	if err := s.RecordHouseholdSnapshot(ctx, extra); err != nil {
		t.Fatal(err)
	}
	ms2, err := s.QueryMonthly(ctx, "km")
	if err != nil {
		t.Fatal(err)
	}
	y26Matched := ms2.Years[0]
	if y26Matched.YoYPqPct == nil || *y26Matched.YoYPqPct != 11.1 || *y26Matched.YoYFeePct != 20 {
		t.Fatalf("2026 matched-month yoy should ignore 202501/202502, got %+v", y26Matched)
	}
}

func TestResolveHouseholdKey(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 18, 8, 0, 0, 0, sgcc.Shanghai)
	if err := s.RecordHouseholdSnapshot(ctx, sampleRecord("0123456789abcdef", at)); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"0123456789abcdef", "123456", "主宅"} {
		got, err := s.ResolveHouseholdKey(ctx, q)
		if err != nil || got != "0123456789abcdef" {
			t.Fatalf("Resolve(%q) = %q, %v", q, got, err)
		}
	}
	if _, err := s.ResolveHouseholdKey(ctx, ""); err != ErrInvalid {
		t.Fatalf("empty query error = %v, want ErrInvalid", err)
	}
	if _, err := s.ResolveHouseholdKey(ctx, "nope"); err != ErrNotFound {
		t.Fatalf("unknown query error = %v, want ErrNotFound", err)
	}
	if _, err := s.QueryDaily(ctx, "ffffffffffffffff", "", "", 7); err != ErrNotFound {
		t.Fatalf("unknown key daily error = %v, want ErrNotFound", err)
	}
	if _, err := s.QueryDaily(ctx, "0123456789abcdef", "2026-13-01", "", 7); err != ErrInvalid {
		t.Fatalf("bad range error = %v, want ErrInvalid", err)
	}
}

func TestExportCSVHasBOMAndHeaders(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 18, 8, 0, 0, 0, sgcc.Shanghai)
	if err := s.RecordHouseholdSnapshot(ctx, sampleRecord("kx", at)); err != nil {
		t.Fatal(err)
	}
	for typ, want := range map[string]string{
		TypeDaily:    "日期,总用电量(kWh)",
		TypeMonthly:  "月份,电费(元)",
		TypePayments: "交费日期,金额(元)",
		TypeBalance:  "记录时间,模式",
	} {
		b, err := s.CSV(ctx, "kx", typ)
		if err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
		if !bytes.HasPrefix(b, utf8BOM) {
			t.Errorf("%s: missing UTF-8 BOM", typ)
		}
		if !bytes.Contains(b, []byte(want)) {
			t.Errorf("%s: missing header %q in %q", typ, want, b)
		}
	}
	if _, err := s.CSV(ctx, "kx", "bogus"); err != ErrInvalid {
		t.Fatalf("bogus type error = %v, want ErrInvalid", err)
	}
	if _, err := s.Export(ctx, "nope", TypeDaily); err != ErrNotFound {
		t.Fatalf("unknown key export error = %v, want ErrNotFound", err)
	}
	name := ExportFilename("123456", TypeDaily, FormatCSV, at)
	if name != "sgcc-123456-daily-20261218.csv" {
		t.Fatalf("filename = %q", name)
	}
}

func TestRecordRejectsEmptyKey(t *testing.T) {
	s := openTest(t)
	r := sampleRecord("", time.Now())
	if err := s.RecordHouseholdSnapshot(context.Background(), r); err != ErrInvalid {
		t.Fatalf("empty key error = %v, want ErrInvalid", err)
	}
}

func TestCloseConcurrentAndIdempotent(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = s.Close()
		}()
	}
	wg.Wait()
	if err := s.Close(); err != nil {
		t.Fatalf("second Close err = %v", err)
	}
	if err := s.Ping(context.Background()); err == nil {
		t.Fatal("Ping after Close must return an error")
	}
	if _, err := s.QueryDaily(context.Background(), "k1", "", "", 7); err == nil {
		t.Fatal("QueryDaily after Close must return an error")
	}
}

func TestExportFilenameAndCSVFormulaSafety(t *testing.T) {
	at := time.Date(2026, 12, 18, 8, 0, 0, 0, sgcc.Shanghai)
	if got := ExportFilename(`12"../`+"\r\n"+`34`, TypeDaily, FormatCSV, at); got != "sgcc-1234-daily-20261218.csv" {
		t.Fatalf("sanitized filename = %q", got)
	}
	if got := ExportFilename(`"../"`, TypeDaily, FormatCSV, at); got != "sgcc-household-daily-20261218.csv" {
		t.Fatalf("fallback filename = %q", got)
	}

	s := openTest(t)
	ctx := context.Background()
	r := sampleRecord("ksec", at)
	r.Payments = []sgcc.PaymentRecord{{PayDate: "2026-12-01", Amount: 50, Mode: "=CMD()", TypeName: "+SUM(A1)"}}
	r.Balance = &Balance{Mode: "balance", Balance: 50, DayNum: "@day"}
	if err := s.RecordHouseholdSnapshot(ctx, r); err != nil {
		t.Fatal(err)
	}
	payCSV, err := s.CSV(ctx, "ksec", TypePayments)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(payCSV, []byte(`'=CMD()`)) || !bytes.Contains(payCSV, []byte(`'+SUM(A1)`)) {
		t.Fatalf("payment CSV missing formula prefix: %q", payCSV)
	}
	balCSV, err := s.CSV(ctx, "ksec", TypeBalance)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(balCSV, []byte(`'@day`)) {
		t.Fatalf("balance CSV missing formula prefix: %q", balCSV)
	}
}
