package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"sgcc-power/internal/service"
	"sgcc-power/internal/sgcc"
)

type apiServer struct {
	svc *service.Service
}

// NewHandler builds the HTTP router for the Web UI and JSON APIs.
func NewHandler(svc *service.Service) http.Handler {
	srv := &apiServer{svc: svc}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/state", srv.handleState)
	mux.HandleFunc("/api/households", srv.handleHouseholds)
	mux.HandleFunc("/api/household", srv.handleHousehold)
	mux.HandleFunc("/api/summary", srv.handleSummary)
	mux.HandleFunc("/api/refresh", srv.handleRefresh)
	mux.HandleFunc("/api/login/sms", srv.handleLoginSMS)
	mux.HandleFunc("/api/login/verify", srv.handleLoginVerify)
	mux.HandleFunc("/api/logout", srv.handleLogout)
	mux.HandleFunc("/api/accounts", srv.handleAccounts)
	mux.HandleFunc("/api/history/daily", srv.handleHistoryDaily)
	mux.HandleFunc("/api/history/monthly", srv.handleHistoryMonthly)
	mux.HandleFunc("/api/history/balance", srv.handleHistoryBalance)
	mux.HandleFunc("/api/history/payments", srv.handleHistoryPayments)
	mux.HandleFunc("/api/history/export", srv.handleHistoryExport)
	mux.HandleFunc("/healthz", srv.handleHealth)
	registerWeb(mux)
	return securityHeaders(mux)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func requireReadMethod(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

// Row is the flat per-household view consumed by Homepage customapi widgets.
type Row struct {
	Name         string  `json:"name"`
	Value        string  `json:"value"`
	Account      string  `json:"account"`
	Tail         string  `json:"tail,omitempty"`
	Balance      float64 `json:"balance"`
	Usage        float64 `json:"usage"`
	MonthFee     float64 `json:"month_fee"`
	MonthPq      float64 `json:"month_pq,omitempty"`
	Payable      float64 `json:"payable,omitempty"`
	SumMoney     float64 `json:"sum_money,omitempty"`
	AvgPrice     float64 `json:"avg_price,omitempty"`
	YearAvgPrice float64 `json:"year_avg_price,omitempty"`
	Date         string  `json:"date"`
	Status       string  `json:"status"`
	Error        string  `json:"error,omitempty"`
}

// BuildRows flattens State into one Row per household.
func BuildRows(st service.State) []Row {
	out := []Row{}
	for _, a := range st.Accounts {
		for _, h := range a.Households {
			r := Row{
				Name:         fmt.Sprintf("%s · %s", h.Name, h.ConsNoTail),
				Account:      a.Name,
				Tail:         h.ConsNoTail,
				Balance:      h.Balance,
				MonthPq:      h.MonthPq,
				Payable:      h.Payable,
				SumMoney:     h.SumMoney,
				AvgPrice:     h.AvgPrice,
				YearAvgPrice: h.YearAvgPrice,
				Status:       "ok",
				Error:        h.Error,
			}
			if h.LatestDay != nil {
				r.Usage = h.LatestDay.Total
				r.Date = h.LatestDay.Date
			}
			if h.LastMonth != nil {
				r.MonthFee = h.LastMonth.Fee
			}
			parts := []string{}
			if h.Balance > 0 || h.PrepayBal > 0 {
				parts = append(parts, fmt.Sprintf("余额 ¥%.2f", h.Balance))
			}
			if h.Payable > 0 {
				parts = append(parts, fmt.Sprintf("待缴 ¥%.2f", h.Payable))
			}
			if h.LatestDay != nil {
				parts = append(parts, fmt.Sprintf("%s 用电 %.2f kWh", h.LatestDay.Date, h.LatestDay.Total))
			}
			if h.LastMonth != nil {
				parts = append(parts, fmt.Sprintf("%s 电费 ¥%.2f", h.LastMonth.YM, h.LastMonth.Fee))
			}
			if h.Error != "" {
				r.Status = "error"
				parts = append(parts, h.Error)
			}
			r.Value = strings.Join(parts, " · ")
			out = append(out, r)
		}
	}
	return out
}

func filterRows(rows []Row, q string) []Row {
	q = strings.TrimSpace(q)
	if q == "" {
		return rows
	}
	filtered := []Row{}
	for _, row := range rows {
		if strings.Contains(row.Tail, q) ||
			strings.Contains(row.Account, q) ||
			strings.Contains(row.Name, q) {
			filtered = append(filtered, row)
		}
	}
	return filtered
}

func (s *apiServer) handleState(w http.ResponseWriter, r *http.Request) {
	if !requireReadMethod(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, s.svc.Snapshot())
}

func (s *apiServer) handleHouseholds(w http.ResponseWriter, r *http.Request) {
	if !requireReadMethod(w, r) {
		return
	}
	rows := filterRows(BuildRows(s.svc.Snapshot()), r.URL.Query().Get("only"))
	writeJSON(w, http.StatusOK, rows)
}

func (s *apiServer) handleHousehold(w http.ResponseWriter, r *http.Request) {
	if !requireReadMethod(w, r) {
		return
	}
	rows := filterRows(BuildRows(s.svc.Snapshot()), r.URL.Query().Get("only"))
	if len(rows) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{})
		return
	}
	writeJSON(w, http.StatusOK, rows[0])
}

func (s *apiServer) handleSummary(w http.ResponseWriter, r *http.Request) {
	if !requireReadMethod(w, r) {
		return
	}
	rows := BuildRows(s.svc.Snapshot())
	out := map[string]any{}
	if len(rows) > 0 {
		out = map[string]any{
			"balance":   rows[0].Balance,
			"usage":     rows[0].Usage,
			"month_fee": rows[0].MonthFee,
			"date":      rows[0].Date,
			"name":      rows[0].Name,
			"status":    rows[0].Status,
			"error":     rows[0].Error,
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *apiServer) handleRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	s.svc.TriggerRefresh()
	writeJSON(w, http.StatusOK, map[string]string{"status": "refresh started"})
}

type loginRequest struct {
	Phone   string `json:"phone"`
	Code    string `json:"code"`
	CodeKey string `json:"code_key"`
}

func decodeLogin(r *http.Request) loginRequest {
	var lr loginRequest
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&lr)
	}
	lr.Phone = strings.TrimSpace(lr.Phone)
	lr.Code = strings.TrimSpace(lr.Code)
	lr.CodeKey = strings.TrimSpace(lr.CodeKey)
	return lr
}

func (s *apiServer) handleLoginSMS(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	lr := decodeLogin(r)
	if lr.Phone == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "缺少手机号"})
		return
	}
	codeKey, err := s.svc.SendLoginSMS(lr.Phone)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": sgcc.SanitizeForLog(err.Error())})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "sms sent", "code_key": codeKey})
}

func (s *apiServer) handleLoginVerify(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	lr := decodeLogin(r)
	if lr.Phone == "" || lr.Code == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "缺少手机号或验证码"})
		return
	}
	err := s.svc.VerifyLoginSMS(lr.Phone, lr.Code, lr.CodeKey)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrNeedSMSCode):
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		case errors.Is(err, service.ErrPersistFailed):
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		default:
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": sgcc.SanitizeForLog(err.Error())})
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "login ok"})
}

func (s *apiServer) handleLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	q := r.URL.Query()
	target := strings.TrimSpace(q.Get("phone"))
	if target == "" {
		target = strings.TrimSpace(q.Get("name"))
	}
	if target == "" {
		var lr struct {
			Phone string `json:"phone"`
			Name  string `json:"name"`
		}
		if r.Body != nil {
			_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&lr)
		}
		target = strings.TrimSpace(sgcc.FirstNonEmpty(lr.Phone, lr.Name))
	}
	if target == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "缺少手机号或账号名"})
		return
	}
	err := s.svc.Logout(target)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrSaveFailed):
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		case errors.Is(err, service.ErrAccountNotFound):
			writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		default:
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存失败"})
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "logout ok"})
}

func (s *apiServer) handleAccounts(w http.ResponseWriter, r *http.Request) {
	if !requireReadMethod(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, s.svc.Accounts())
}

func (s *apiServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	if !requireReadMethod(w, r) {
		return
	}
	st := s.svc.Snapshot()
	code := http.StatusOK
	if !st.OK {
		code = http.StatusServiceUnavailable
	}
	writeJSON(w, code, map[string]any{
		"ok":         st.OK,
		"updated_at": st.UpdatedAt,
		"accounts":   len(st.Accounts),
	})
}
