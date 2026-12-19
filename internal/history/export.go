package history

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"
	"time"

	"sgcc-power/internal/sgcc"
)

// Export types and formats accepted by /api/history/export.
const (
	TypeDaily    = "daily"
	TypeMonthly  = "monthly"
	TypePayments = "payments"
	TypeBalance  = "balance"

	FormatCSV  = "csv"
	FormatJSON = "json"
)

// utf8BOM lets Windows Excel open Chinese CSV content without mojibake.
var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// Export kinds.
var exportTypes = map[string]bool{
	TypeDaily: true, TypeMonthly: true, TypePayments: true, TypeBalance: true,
}

var exportFormats = map[string]bool{FormatCSV: true, FormatJSON: true}

// ValidExportType reports whether typ is a supported export kind.
func ValidExportType(typ string) bool { return exportTypes[typ] }

// ValidExportFormat reports whether f is a supported export format.
func ValidExportFormat(f string) bool { return exportFormats[f] }

// Export returns the full data set of one kind for household key.
func (s *Store) Export(ctx context.Context, key, typ string) (any, error) {
	switch typ {
	case TypeDaily:
		return s.QueryDaily(ctx, key, "2000-01-01", "2999-12-31", 0)
	case TypeMonthly:
		return s.QueryMonthly(ctx, key)
	case TypeBalance:
		return s.QueryBalance(ctx, key, 0)
	case TypePayments:
		return s.QueryPayments(ctx, key, 0)
	}
	return nil, ErrInvalid
}

// CSV renders one export kind as CSV with a UTF-8 BOM.
func (s *Store) CSV(ctx context.Context, key, typ string) ([]byte, error) {
	data, err := s.Export(ctx, key, typ)
	if err != nil {
		return nil, err
	}
	buf := &bytes.Buffer{}
	buf.Write(utf8BOM)
	w := csv.NewWriter(buf)
	w.UseCRLF = true
	var header []string
	var rows [][]string
	switch v := data.(type) {
	case *DailySeries:
		header = []string{"日期", "总用电量(kWh)", "谷(kWh)", "平(kWh)", "峰(kWh)", "尖(kWh)"}
		for _, p := range v.Days {
			rows = append(rows, []string{p.Date, num(p.Total), num(p.Valley), num(p.Flat), num(p.Peak), num(p.Tip)})
		}
	case *MonthlySeries:
		header = []string{"月份", "电费(元)", "电量(kWh)", "均价(元/kWh)"}
		for _, m := range v.Months {
			rows = append(rows, []string{m.YM, money(m.Fee), num(m.Pq), price(m.AvgPrice)})
		}
	case *PaymentSeries:
		header = []string{"交费日期", "金额(元)", "方式", "类型", "违约金(元)", "补加(元)", "扣减(元)", "入表金额(元)", "首次记录时间"}
		for _, p := range v.Payments {
			rows = append(rows, []string{p.PayDate, money(p.Amount), csvSafe(p.Mode), csvSafe(p.TypeName), money(p.Penalty), money(p.RepAmt), money(p.DedAmt), money(p.MeterAmt), p.FirstSeenAt})
		}
	case *BalanceSeries:
		header = []string{"记录时间", "模式", "余额(元)", "预存余额(元)", "待缴(元)", "已结清(元)", "本月用电(kWh)", "预估电费(元)", "预计可用天数"}
		for _, p := range v.Points {
			rows = append(rows, []string{p.RecordedAt, csvSafe(p.Mode), money(p.Balance), money(p.PrepayBal), money(p.Payable), money(p.SettledAmt), num(p.MonthPq), money(p.EstiAmt), csvSafe(p.DayNum)})
		}
	default:
		return nil, ErrInvalid
	}
	if err := w.Write(header); err != nil {
		return nil, err
	}
	if err := w.WriteAll(rows); err != nil {
		return nil, err
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

// csvSafe neutralizes spreadsheet formula injection for external string cells.
func csvSafe(s string) string {
	if s == "" {
		return ""
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	}
	return s
}

func sanitizeFilenamePart(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			b.WriteByte(c)
		}
	}
	return b.String()
}

// ExportFilename builds sgcc-<tail>-<type>-<date>.<ext>.
func ExportFilename(tail, typ, format string, now time.Time) string {
	safeTail := sanitizeFilenamePart(tail)
	if safeTail == "" {
		safeTail = "household"
	}
	if !exportFormats[format] {
		format = FormatCSV
	}
	return fmt.Sprintf("sgcc-%s-%s-%s.%s", safeTail, typ, now.In(sgcc.Shanghai).Format("20060102"), format)
}

func num(v float64) string   { return strconv.FormatFloat(v, 'f', -1, 64) }
func money(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) }
func price(v float64) string {
	if v == 0 {
		return ""
	}
	return strconv.FormatFloat(v, 'f', 4, 64)
}
