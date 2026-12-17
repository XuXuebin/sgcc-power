package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sgcc-power/internal/config"
	"sgcc-power/internal/service"
)

func newTestService(t *testing.T, accounts []config.Account) *service.Service {
	t.Helper()
	dir := t.TempDir()
	cfg, err := config.Open(dir)
	if err != nil {
		t.Fatalf("config.Open: %v", err)
	}
	if len(accounts) > 0 {
		if err := cfg.Update(func(c *config.Config) {
			c.Accounts = accounts
		}); err != nil {
			t.Fatalf("update config: %v", err)
		}
	}
	svc := service.New(cfg)
	svc.SetSnapshot(service.State{
		UpdatedAt: "2026-12-17 18:00:00",
		OK:        true,
		Accounts:  []service.AccountState{},
	})
	return svc
}

func TestWebIndexAndStaticAssets(t *testing.T) {
	t.Setenv("SGCC_WEB_DIR", "")
	h := NewHandler(newTestService(t, nil))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("GET / Content-Type = %q, want text/html", ct)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`id="acctBtn"`,
		`<dialog class="dlg" id="acctDlg"`,
		`/static/css/base.css?v=`,
		`/static/css/cards.css?v=`,
		`/static/css/modal.css?v=`,
		`/static/js/api.js?v=`,
		`/static/js/render.js?v=`,
		`/static/js/modal.js?v=`,
		`/static/js/app.js?v=`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("GET / missing %q", want)
		}
	}
	if strings.Contains(body, `id="accounts"`) {
		t.Errorf("GET / still contains legacy bottom #accounts section")
	}
	if strings.Contains(body, "{{") {
		t.Errorf("GET / contains unrendered template delimiter '{{'")
	}

	req404 := httptest.NewRequest(http.MethodGet, "/does-not-exist", nil)
	rec404 := httptest.NewRecorder()
	h.ServeHTTP(rec404, req404)
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("GET /does-not-exist status = %d, want 404", rec404.Code)
	}

	assets := []struct {
		path string
		want string
	}{
		{"/static/css/base.css?v=test", "text/css"},
		{"/static/css/cards.css?v=test", "text/css"},
		{"/static/css/modal.css?v=test", "text/css"},
		{"/static/js/api.js?v=test", "javascript"},
		{"/static/js/render.js?v=test", "javascript"},
		{"/static/js/modal.js?v=test", "javascript"},
		{"/static/js/app.js?v=test", "javascript"},
	}
	for _, a := range assets {
		r := httptest.NewRequest(http.MethodGet, a.path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Errorf("GET %s status = %d, want 200", a.path, w.Code)
		}
		if w.Body.Len() == 0 {
			t.Errorf("GET %s returned empty body", a.path)
		}
		if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, a.want) {
			t.Errorf("GET %s Content-Type = %q, want %q", a.path, ct, a.want)
		}
		if cc := w.Header().Get("Cache-Control"); !strings.Contains(cc, "immutable") {
			t.Errorf("GET %s Cache-Control = %q, want immutable", a.path, cc)
		}
	}
}

func TestWebDevDirHotReload(t *testing.T) {
	dir := t.TempDir()
	tmplDir := filepath.Join(dir, "templates")
	cssDir := filepath.Join(dir, "static", "css")
	if err := os.MkdirAll(tmplDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cssDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmplDir, "index.html"), []byte("<!doctype html><title>dev-v1-{{.AssetHash}}</title>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cssDir, "base.css"), []byte("body{color:red}"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("SGCC_WEB_DIR", dir)
	h := NewHandler(newTestService(t, nil))

	rec1 := httptest.NewRecorder()
	h.ServeHTTP(rec1, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec1.Code != http.StatusOK || !strings.Contains(rec1.Body.String(), "dev-v1-") {
		t.Fatalf("first dev load = %d %q", rec1.Code, rec1.Body.String())
	}

	if err := os.WriteFile(filepath.Join(tmplDir, "index.html"), []byte("<!doctype html><title>dev-v2-{{.AssetHash}}</title>"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec2.Code != http.StatusOK || !strings.Contains(rec2.Body.String(), "dev-v2-") {
		t.Fatalf("hot reload failed = %d %q", rec2.Code, rec2.Body.String())
	}
}

func TestLogoutAPI(t *testing.T) {
	svc := newTestService(t, []config.Account{
		{Name: "家里", Phone: "13800005678", Token: "tok-1"},
		{Name: "老家", Phone: "13900001234", Token: "tok-2"},
	})
	h := NewHandler(svc)

	// Rename endpoint is removed -> 404
	reqRename := httptest.NewRequest(http.MethodPost, "/api/accounts/rename", strings.NewReader(`{"from":"家里","name":"新家"}`))
	recRename := httptest.NewRecorder()
	h.ServeHTTP(recRename, reqRename)
	if recRename.Code != http.StatusNotFound {
		t.Fatalf("rename endpoint status = %d, want 404", recRename.Code)
	}

	// Logout -> 200 and clears token
	reqOut := httptest.NewRequest(http.MethodPost, "/api/logout?name=家里", nil)
	recOut := httptest.NewRecorder()
	h.ServeHTTP(recOut, reqOut)
	if recOut.Code != http.StatusOK {
		t.Fatalf("logout status = %d, want 200: %s", recOut.Code, recOut.Body.String())
	}
	if tok := svc.Config().Accounts[0].Token; tok != "" {
		t.Fatalf("token after logout = %q, want empty", tok)
	}
}

func TestAccountsEndpointNoPlaintextPhone(t *testing.T) {
	svc := newTestService(t, []config.Account{
		{Name: "家里", Phone: "13800005678", Token: "tok-1"},
	})
	h := NewHandler(svc)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/accounts", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/accounts status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, "13800005678") {
		t.Fatalf("/api/accounts leaked plaintext phone number")
	}
	var items []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &items); err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("len(items) = %d, want 1", len(items))
	}
	if _, hasPhone := items[0]["phone"]; hasPhone {
		t.Fatalf("/api/accounts item must not include 'phone' field")
	}
	if items[0]["phone_mask"] != "138****5678" {
		t.Fatalf("phone_mask = %v, want 138****5678", items[0]["phone_mask"])
	}
}

func TestWriteEndpointsMethodEnforcementAndHeaders(t *testing.T) {
	h := NewHandler(newTestService(t, nil))

	for _, path := range []string{
		"/api/refresh",
		"/api/logout?name=a",
		"/api/login/sms?phone=13800005678",
		"/api/login/verify?phone=13800005678&code=123456",
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("GET %s status = %d, want 405", path, rec.Code)
		}
	}

	for _, path := range []string{"/api/state", "/api/accounts", "/healthz"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("POST %s status = %d, want 405", path, rec.Code)
		}
	}

	recSMS := httptest.NewRecorder()
	h.ServeHTTP(recSMS, httptest.NewRequest(http.MethodPost, "/api/login/sms?phone=13800005678", nil))
	if recSMS.Code != http.StatusBadRequest {
		t.Errorf("POST /api/login/sms with query-only phone = %d, want 400", recSMS.Code)
	}

	recRoot := httptest.NewRecorder()
	h.ServeHTTP(recRoot, httptest.NewRequest(http.MethodGet, "/", nil))
	if got := recRoot.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := recRoot.Header().Get("X-Frame-Options"); got != "SAMEORIGIN" {
		t.Errorf("X-Frame-Options = %q, want SAMEORIGIN", got)
	}
	if got := recRoot.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("Referrer-Policy = %q, want no-referrer", got)
	}
}

func TestBuildRowsAvgPrice(t *testing.T) {
	rows := BuildRows(service.State{
		Accounts: []service.AccountState{
			{
				Name: "家里",
				Households: []service.HouseholdState{
					{
						Name:         "主宅",
						ConsNoTail:   "123456",
						Balance:      120.5,
						AvgPrice:     0.54,
						YearAvgPrice: 0.56,
					},
				},
			},
		},
	})
	if len(rows) != 1 || rows[0].AvgPrice != 0.54 || rows[0].YearAvgPrice != 0.56 {
		t.Fatalf("unexpected rows: %+v", rows)
	}
}
