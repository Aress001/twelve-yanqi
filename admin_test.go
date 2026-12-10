package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAdminGateOverviewAndExport(t *testing.T) {
	ctx := context.Background()
	db, err := openStore(ctx, filepath.Join(t.TempDir(), "admin.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cfg := config{publicOrigin: "http://127.0.0.1:8091"}
	a := newApp(cfg, db)

	tokens := map[string]string{
		"manager": strings.Repeat("A", 43),
		"member":  strings.Repeat("B", 42) + "A",
	}
	if err := a.saveSession(ctx, identity{Issuer: "test", Subject: "manager", Name: "管理员", ClubRole: "manager"}, tokens["manager"], ""); err != nil {
		t.Fatal(err)
	}
	if err := a.saveSession(ctx, identity{Issuer: "test", Subject: "member", Name: "普通成员"}, tokens["member"], ""); err != nil {
		t.Fatal(err)
	}
	memberID := func(subject string) int64 {
		t.Helper()
		var id int64
		if err := db.QueryRowContext(ctx, "SELECT id FROM members WHERE subject = ?", subject).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}

	shared, err := a.saveCatalogWork(ctx, catalogWork{Source: vndb, SourceID: "v34", Title: "星之梦", OriginalTitle: "planetarian"}, []byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	// 标题以 = 开头，用来验证导出时不会变成表格公式。
	only, err := a.saveCatalogWork(ctx, catalogWork{Source: vndb, SourceID: "v99", Title: "=cmd|' /C calc'!A0"}, []byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		subject string
		work    int64
	}{{"manager", shared}, {"manager", only}, {"member", shared}} {
		if _, err := db.ExecContext(ctx, "INSERT INTO nomination_draft_works (member_id, work_id) VALUES (?, ?)", memberID(row.subject), row.work); err != nil {
			t.Fatal(err)
		}
	}

	request := func(path, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, cfg.publicOrigin+path, nil)
		if token != "" {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		return w
	}

	for _, path := range []string{"/admin", "/api/admin/overview", "/api/admin/export.csv?kind=works"} {
		if got := request(path, "").Code; got != http.StatusUnauthorized {
			t.Fatalf("anonymous %s got HTTP %d", path, got)
		}
		if got := request(path, tokens["member"]).Code; got != http.StatusForbidden {
			t.Fatalf("member without club role got HTTP %d on %s", got, path)
		}
	}
	if body := request("/dashboard", tokens["member"]).Body.String(); strings.Contains(body, "管理后台") {
		t.Fatal("member without club role saw the admin entry")
	}
	if body := request("/dashboard", tokens["manager"]).Body.String(); !strings.Contains(body, `href="/admin"`) {
		t.Fatal("manager did not see the admin entry")
	}

	page := request("/admin", tokens["manager"])
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "星之梦") {
		t.Fatalf("admin page failed: HTTP %d", page.Code)
	}

	var overview adminData
	if w := request("/api/admin/overview", tokens["manager"]); w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &overview) != nil {
		t.Fatalf("overview failed: HTTP %d %s", w.Code, w.Body.String())
	}
	if overview.Totals.Members != 2 || overview.Totals.Works != 2 || overview.Totals.Nominations != 3 {
		t.Fatalf("unexpected totals: %+v", overview.Totals)
	}
	if len(overview.Works) != 2 || overview.Works[0].Title != "星之梦" || overview.Works[0].Nominations != 2 ||
		len(overview.Works[0].Members) != 2 || overview.Works[1].Nominations != 1 {
		t.Fatalf("unexpected works: %+v", overview.Works)
	}
	counts := map[string]int{}
	for _, row := range overview.Members {
		counts[row.Name] = row.Count
	}
	if counts["管理员"] != 2 || counts["普通成员"] != 1 {
		t.Fatalf("unexpected member counts: %+v", counts)
	}
	votingOpen := true
	for _, stage := range overview.Stages {
		if stage.Path == "/voting" {
			votingOpen = stage.Open
		}
	}
	if votingOpen {
		t.Fatal("voting stage must stay closed")
	}

	works := request("/api/admin/export.csv?kind=works", tokens["manager"])
	body := works.Body.String()
	if works.Code != http.StatusOK || !strings.HasPrefix(works.Header().Get("Content-Type"), "text/csv") ||
		!strings.HasPrefix(body, "\ufeff作品,原名,来源,来源编号,提名人数,提名成员") {
		t.Fatalf("works export failed: HTTP %d %q", works.Code, body)
	}
	if !strings.Contains(body, "'=cmd|' /C calc'!A0") {
		t.Fatalf("formula-looking title was not escaped: %q", body)
	}
	members := request("/api/admin/export.csv?kind=members", tokens["manager"])
	if members.Code != http.StatusOK || !strings.Contains(members.Body.String(), "管理员,2,") {
		t.Fatalf("members export failed: HTTP %d %q", members.Code, members.Body.String())
	}
	if got := request("/api/admin/export.csv?kind=unknown", tokens["manager"]).Code; got != http.StatusBadRequest {
		t.Fatalf("unknown export kind got HTTP %d", got)
	}

	// 重新登录后 VNF 不再回传管理身份，旧权限必须失效。
	// 令牌末位必须是 base64 尾部补零的字符，否则 readCookie 会判为无效。
	revoked := strings.Repeat("C", 42) + "A"
	if err := a.saveSession(ctx, identity{Issuer: "test", Subject: "manager", Name: "管理员"}, revoked, tokens["manager"]); err != nil {
		t.Fatal(err)
	}
	if got := request("/admin", revoked).Code; got != http.StatusForbidden {
		t.Fatalf("revoked manager got HTTP %d", got)
	}
	if got := request("/admin", tokens["manager"]).Code; got != http.StatusUnauthorized {
		t.Fatalf("superseded session got HTTP %d", got)
	}
}

// 走完整 OAuth 流程，确认 token 响应里的 club_role 会一路带到管理页面的鉴权。
func TestAdminAccessFollowsClubRoleFromToken(t *testing.T) {
	for _, tc := range []struct {
		name     string
		clubRole string
		wantCode int
	}{
		{name: "manager", clubRole: "manager", wantCode: http.StatusOK},
		{name: "representative", clubRole: "representative", wantCode: http.StatusOK},
		{name: "no role", clubRole: "", wantCode: http.StatusForbidden},
		{name: "unexpected role", clubRole: "super_admin", wantCode: http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var challenge atomic.Value
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hash := sha256.Sum256([]byte(r.FormValue("code_verifier")))
				if r.URL.Path != tokenPath || base64.RawURLEncoding.EncodeToString(hash[:]) != challenge.Load() {
					http.Error(w, "invalid contract", http.StatusBadRequest)
					return
				}
				_ = json.NewEncoder(w).Encode(identity{Issuer: "http://" + r.Host, Subject: "22", Name: "测试管理员", ClubRole: tc.clubRole})
			}))
			defer upstream.Close()
			cfg := config{publicOrigin: "http://127.0.0.1:8091", issuer: upstream.URL, clientID: "twelve-yanqi", clientSecret: strings.Repeat("s", 43)}
			db, err := openStore(context.Background(), filepath.Join(t.TempDir(), "yanqi.sqlite"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			a := newApp(cfg, db)

			start := httptest.NewRecorder()
			a.ServeHTTP(start, httptest.NewRequest(http.MethodGet, cfg.publicOrigin+"/auth/vnf", nil))
			target, err := url.Parse(start.Header().Get("Location"))
			if err != nil || start.Code != http.StatusSeeOther {
				t.Fatalf("authorization did not start: %d", start.Code)
			}
			challenge.Store(target.Query().Get("code_challenge"))
			flow := start.Result().Cookies()[0]
			query := url.Values{"iss": {upstream.URL}, "state": {target.Query().Get("state")}, "code": {strings.Repeat("A", 43)}}
			done := httptest.NewRecorder()
			callback := httptest.NewRequest(http.MethodGet, cfg.publicOrigin+callbackPath+"?"+query.Encode(), nil)
			callback.AddCookie(flow)
			a.ServeHTTP(done, callback)
			if done.Header().Get("Location") != "/" {
				t.Fatalf("callback failed: %d %q", done.Code, done.Header().Get("Location"))
			}
			var session *http.Cookie
			for _, cookie := range done.Result().Cookies() {
				if cookie.Name == sessionCookie {
					session = cookie
				}
			}
			if session == nil {
				t.Fatal("login did not issue a session cookie")
			}
			page := httptest.NewRecorder()
			pageRequest := httptest.NewRequest(http.MethodGet, cfg.publicOrigin+"/admin", nil)
			pageRequest.AddCookie(session)
			a.ServeHTTP(page, pageRequest)
			if page.Code != tc.wantCode {
				t.Fatalf("admin page got HTTP %d, want %d", page.Code, tc.wantCode)
			}
		})
	}
}
