package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"sgcc-power/internal/history"
)

var dateParamRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// historyStore resolves the history store or writes the 503 error.
func (s *apiServer) historyStore(w http.ResponseWriter) *history.Store {
	h := s.svc.History()
	if h == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "历史存储未启用"})
		return nil
	}
	return h
}

// writeHistoryErr maps history store errors onto the API error contract.
func writeHistoryErr(w http.ResponseWriter, err error) {
	switch {
	case err == nil:
		return
	case errors.Is(err, history.ErrInvalid):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "参数非法"})
	case errors.Is(err, history.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "未找到对应户号"})
	default:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "读取历史数据失败"})
	}
}

// historyKey resolves ?id= (exact household_key, or tail / name) and writes
// the 400 / 404 error itself when it cannot.
func (s *apiServer) historyKey(w http.ResponseWriter, r *http.Request, h *history.Store) (string, bool) {
	raw := strings.TrimSpace(r.URL.Query().Get("id"))
	if raw == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "缺少参数 id"})
		return "", false
	}
	key, err := h.ResolveHouseholdKey(r.Context(), raw)
	if err != nil {
		writeHistoryErr(w, err)
		return "", false
	}
	return key, true
}

// intParam parses an optional integer query param constrained to [min,max].
func intParam(r *http.Request, name string, def, min, max int) (int, bool) {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return def, true
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < min || v > max {
		return 0, false
	}
	return v, true
}

func badRequest(w http.ResponseWriter, msg string) {
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": msg})
}

func (s *apiServer) handleHistoryDaily(w http.ResponseWriter, r *http.Request) {
	if !requireReadMethod(w, r) {
		return
	}
	h := s.historyStore(w)
	if h == nil {
		return
	}
	key, ok := s.historyKey(w, r, h)
	if !ok {
		return
	}
	q := r.URL.Query()
	from, to := strings.TrimSpace(q.Get("from")), strings.TrimSpace(q.Get("to"))
	if from != "" || to != "" {
		if !dateParamRe.MatchString(from) || !dateParamRe.MatchString(to) {
			badRequest(w, "参数 from/to 非法，应为 YYYY-MM-DD")
			return
		}
		series, err := h.QueryDaily(r.Context(), key, from, to, 0)
		if failHistory(w, err) {
			return
		}
		writeJSON(w, http.StatusOK, series)
		return
	}
	days, ok := intParam(r, "days", 30, 1, 730)
	if !ok {
		badRequest(w, "参数 days 非法，应为 1~730")
		return
	}
	series, err := h.QueryDaily(r.Context(), key, "", "", days)
	if failHistory(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, series)
}

// failHistory writes the error mapping and reports whether an error
// was handled.
func failHistory(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	writeHistoryErr(w, err)
	return true
}

func (s *apiServer) handleHistoryMonthly(w http.ResponseWriter, r *http.Request) {
	if !requireReadMethod(w, r) {
		return
	}
	h := s.historyStore(w)
	if h == nil {
		return
	}
	key, ok := s.historyKey(w, r, h)
	if !ok {
		return
	}
	series, err := h.QueryMonthly(r.Context(), key)
	if failHistory(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, series)
}

func (s *apiServer) handleHistoryBalance(w http.ResponseWriter, r *http.Request) {
	if !requireReadMethod(w, r) {
		return
	}
	h := s.historyStore(w)
	if h == nil {
		return
	}
	key, ok := s.historyKey(w, r, h)
	if !ok {
		return
	}
	days, ok := intParam(r, "days", 90, 0, 3650)
	if !ok {
		badRequest(w, "参数 days 非法，应为 0~3650")
		return
	}
	series, err := h.QueryBalance(r.Context(), key, days)
	if failHistory(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, series)
}

func (s *apiServer) handleHistoryPayments(w http.ResponseWriter, r *http.Request) {
	if !requireReadMethod(w, r) {
		return
	}
	h := s.historyStore(w)
	if h == nil {
		return
	}
	key, ok := s.historyKey(w, r, h)
	if !ok {
		return
	}
	limit, ok := intParam(r, "limit", 200, 1, 1000)
	if !ok {
		badRequest(w, "参数 limit 非法，应为 1~1000")
		return
	}
	series, err := h.QueryPayments(r.Context(), key, limit)
	if failHistory(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, series)
}

func (s *apiServer) handleHistoryExport(w http.ResponseWriter, r *http.Request) {
	if !requireReadMethod(w, r) {
		return
	}
	h := s.historyStore(w)
	if h == nil {
		return
	}
	key, ok := s.historyKey(w, r, h)
	if !ok {
		return
	}
	q := r.URL.Query()
	typ := strings.ToLower(strings.TrimSpace(q.Get("type")))
	if !history.ValidExportType(typ) {
		badRequest(w, "参数 type 非法，应为 daily|monthly|payments|balance")
		return
	}
	format := strings.ToLower(strings.TrimSpace(q.Get("format")))
	if format == "" {
		format = history.FormatCSV
	}
	if !history.ValidExportFormat(format) {
		badRequest(w, "参数 format 非法，应为 csv|json")
		return
	}
	meta, err := h.Household(r.Context(), key)
	if failHistory(w, err) {
		return
	}

	contentType := "text/csv; charset=utf-8"
	if format == history.FormatJSON {
		contentType = "application/json; charset=utf-8"
	}
	filename := history.ExportFilename(meta.ConsNoTail, typ, format, time.Now())

	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		return
	}

	var body []byte
	if format == history.FormatJSON {
		data, err := h.Export(r.Context(), key, typ)
		if failHistory(w, err) {
			return
		}
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(data); err != nil {
			writeHistoryErr(w, err)
			return
		}
		body = buf.Bytes()
	} else {
		b, err := h.CSV(r.Context(), key, typ)
		if failHistory(w, err) {
			return
		}
		body = b
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}
