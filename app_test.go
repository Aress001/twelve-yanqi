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

func TestVNFLoginKeepsLocalMemberAndSession(t *testing.T) {
	var challenge atomic.Value
	var exchanges atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != tokenPath || r.Method != http.MethodPost {
			http.Error(w, "unexpected exchange route", http.StatusBadRequest)
			return
		}
		id, secret, ok := r.BasicAuth()
		hash := sha256.Sum256([]byte(r.FormValue("code_verifier")))
		if !ok || id != "twelve-yanqi" || secret != strings.Repeat("s", 43) ||
			base64.RawURLEncoding.EncodeToString(hash[:]) != challenge.Load() || r.FormValue("redirect_uri") != "http://127.0.0.1:8091"+callbackPath {
			t.Error("client did not send the expected credentials, callback and PKCE verifier")
			http.Error(w, "invalid contract", http.StatusBadRequest)
			return
		}
		exchanges.Add(1)
		_ = json.NewEncoder(w).Encode(identity{Issuer: "http://" + r.Host, Subject: "22", Name: "测试参与者"})
	}))
	defer upstream.Close()
	issuer := upstream.URL
	cfg := config{publicOrigin: "http://127.0.0.1:8091", issuer: issuer, clientID: "twelve-yanqi", clientSecret: strings.Repeat("s", 43)}
	db, err := openStore(context.Background(), filepath.Join(t.TempDir(), "yanqi.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := newApp(cfg, db)
	request := func(method, path, origin string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, cfg.publicOrigin+path, nil)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		for _, cookie := range cookies {
			req.AddCookie(cookie)
		}
		response := httptest.NewRecorder()
		a.ServeHTTP(response, req)
		return response
	}
	start := func(qqPopup bool) (url.Values, []*http.Cookie) {
		entry := "/auth/vnf"
		if qqPopup {
			entry = "/auth/qq?popup=1"
		}
		response := request(http.MethodGet, entry, "")
		target, err := url.Parse(response.Header().Get("Location"))
		cookies := response.Result().Cookies()
		if err != nil || response.Code != http.StatusSeeOther {
			t.Fatalf("authorization did not start: %d, %v", response.Code, err)
		}
		if qqPopup {
			if target.Path != "/api/auth.php" || target.Query().Get("action") != "qq_auth" || len(cookies) != 2 {
				t.Fatalf("QQ authorization did not start: %s", target.Path)
			}
			target, err = url.Parse(issuer + "/" + target.Query().Get("return_to"))
		}
		if err != nil || target.Path != authorizePath {
			t.Fatalf("unexpected VNF authorization path: %v, %v", target, err)
		}
		challenge.Store(target.Query().Get("code_challenge"))
		return url.Values{"iss": {issuer}, "state": {target.Query().Get("state")}, "code": {strings.Repeat("A", 43)}}, cookies
	}
	var sessionCookie1, sessionCookie2 *http.Cookie
	for i := 0; i < 2; i++ {
		qqPopup := i == 1
		query, flow := start(qqPopup)
		path := callbackPath + "?" + query.Encode()
		if fail := request(http.MethodGet, path, ""); fail.Header().Get("Location") != "/?login=expired" {
			t.Fatal("callback without the initiating browser cookie was accepted")
		}
		cookies := append([]*http.Cookie(nil), flow...)
		if sessionCookie1 != nil {
			cookies = append(cookies, sessionCookie1)
		}
		done := request(http.MethodGet, path, "", cookies...)
		if qqPopup {
			if done.Code != http.StatusOK || !strings.Contains(done.Body.String(), "/login-complete.js") {
				t.Fatalf("popup callback did not show the completion page: %d", done.Code)
			}
		} else if done.Header().Get("Location") != "/" {
			t.Fatalf("callback failed: %d %q", done.Code, done.Header().Get("Location"))
		}
		for _, cookie := range done.Result().Cookies() {
			if cookie.Name == sessionCookie {
				if sessionCookie1 == nil {
					sessionCookie1 = cookie
				} else {
					sessionCookie2 = cookie
				}
			}
		}
		if replay := request(http.MethodGet, path, "", flow...); replay.Header().Get("Location") != "/?login=expired" {
			t.Fatal("callback replay was accepted")
		}
	}
	if exchanges.Load() != 2 || sessionCookie1 == nil || sessionCookie2 == nil || sessionCookie1.Value == sessionCookie2.Value {
		t.Fatal("login did not issue a fresh local session each time")
	}
	var members int
	if err := db.QueryRow("SELECT COUNT(*) FROM members").Scan(&members); err != nil || members != 1 {
		t.Fatalf("repeat login created multiple members: %d, %v", members, err)
	}
	if old := request(http.MethodGet, "/api/session", "", sessionCookie1); !strings.Contains(old.Body.String(), `"logged_in":false`) {
		t.Fatal("old local session was not invalidated")
	}
	if current := request(http.MethodGet, "/api/session", "", sessionCookie2); !strings.Contains(current.Body.String(), `"logged_in":true`) {
		t.Fatal("local session could not be read")
	}
	if outside := request(http.MethodPost, "/auth/logout", issuer, sessionCookie2); outside.Code != http.StatusForbidden {
		t.Fatal("foreign origin could log out the local session")
	}
	if logout := request(http.MethodPost, "/auth/logout", cfg.publicOrigin, sessionCookie2); logout.Code != http.StatusSeeOther {
		t.Fatal("same-origin logout failed")
	}
	if ended := request(http.MethodGet, "/api/session", "", sessionCookie2); !strings.Contains(ended.Body.String(), `"logged_in":false`) {
		t.Fatal("logout left the local session active")
	}
}
