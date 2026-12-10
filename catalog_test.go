package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCatalogSearchAndImport(t *testing.T) {
	const (
		bangumiCover = "https://lain.bgm.tv/r/400/pic/cover/859.jpg"
		vndbCover    = "https://t.vndb.org/cv.t/96/75896.jpg"
	)
	var vndbOffline atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v0/search/subjects":
			var input struct {
				Keyword string `json:"keyword"`
				Filter  struct {
					Type []int `json:"type"`
				} `json:"filter"`
			}
			if json.NewDecoder(r.Body).Decode(&input) != nil || input.Keyword != "星之梦" ||
				len(input.Filter.Type) != 1 || input.Filter.Type[0] != 4 || r.Method != http.MethodPost {
				t.Error("Bangumi search did not use the game filter and normalized keyword")
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, `{"data":[{"id":859,"type":4,"name":"planetarian","name_cn":"星之梦","images":{"common":"`+bangumiCover+`"}},{"id":176518,"type":2,"name_cn":"同名动画"}]}`)
		case "/v0/subjects/859":
			_, _ = io.WriteString(w, `{"id":859,"type":4,"name":"planetarian","name_cn":"星之梦（详情）","images":{"common":"`+bangumiCover+`"},"infobox":[{"key":"链接"}]}`)
		case "/v0/subjects/176518":
			_, _ = io.WriteString(w, `{"id":176518,"type":2,"name_cn":"同名动画"}`)
		case "/kana/vn":
			if vndbOffline.Load() {
				http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
				return
			}
			var input struct {
				Filters []string `json:"filters"`
				Fields  string   `json:"fields"`
			}
			if json.NewDecoder(r.Body).Decode(&input) != nil || len(input.Filters) != 3 ||
				!strings.Contains(input.Fields, "image.thumbnail") || r.Method != http.MethodPost {
				t.Error("VNDB request did not include the expected filter and image fields")
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
			if input.Filters[0] == "search" && input.Filters[2] == "星之梦" || input.Filters[0] == "id" && input.Filters[2] == "v34" {
				_, _ = io.WriteString(w, `{"results":[{"id":"v34","title":"planetarian","titles":[{"lang":"zh-Hans","title":"小小的星之梦"}],"image":{"thumbnail":"`+vndbCover+`"}}]}`)
				return
			}
			_, _ = io.WriteString(w, `{"results":[]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	cfg := config{publicOrigin: "http://127.0.0.1:8091", issuer: "http://localhost:8090"}
	db, err := openStore(context.Background(), filepath.Join(t.TempDir(), "yanqi.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := newApp(cfg, db)
	a.catalog.bangumiURL = upstream.URL
	a.catalog.vndbURL = upstream.URL + "/kana"
	token := strings.Repeat("A", 43)
	if err := a.saveSession(context.Background(), identity{Issuer: cfg.issuer, Subject: "17"}, token, ""); err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body, origin string, signedIn bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, cfg.publicOrigin+path, strings.NewReader(body))
		if signedIn {
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		response := httptest.NewRecorder()
		a.ServeHTTP(response, req)
		return response
	}
	query := "/api/catalog/search?q=%E6%98%9F%E4%B9%8B%E6%A2%A6"
	if response := request(http.MethodGet, query, "", "", false); response.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous search returned %d", response.Code)
	}
	search := func(path string) []catalogSearchGroup {
		t.Helper()
		response := request(http.MethodGet, path, "", "", true)
		var result struct {
			Sources []catalogSearchGroup `json:"sources"`
		}
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &result) != nil {
			t.Fatalf("search failed: %d %s", response.Code, response.Body)
		}
		return result.Sources
	}
	groups := search(query)
	if len(groups) != 2 || groups[0].Source != bangumi || groups[1].Source != vndb ||
		len(groups[0].Works) != 1 || len(groups[1].Works) != 1 {
		t.Fatalf("unexpected search results: %+v", groups)
	}
	if work := groups[0].Works[0]; work.SourceID != "859" || work.Title != "星之梦" || work.CoverURL != bangumiCover {
		t.Fatalf("unexpected Bangumi result: %+v", work)
	}
	if work := groups[1].Works[0]; work.SourceID != "v34" || work.Title != "小小的星之梦" || work.CoverURL != vndbCover {
		t.Fatalf("unexpected VNDB result: %+v", work)
	}
	vndbOffline.Store(true)
	if partial := search(query); len(partial) != 2 || len(partial[0].Works) != 1 || !partial[1].Unavailable {
		t.Fatalf("one unavailable source hid the other source: %+v", partial)
	}
	if response := request(http.MethodGet, query+"&source=vndb", "", "", true); response.Code != http.StatusBadGateway {
		t.Fatalf("single unavailable source returned %d", response.Code)
	}
	vndbOffline.Store(false)

	const importPath = "/api/catalog/import"
	const input = `{"source":"bangumi","source_id":"859"}`
	if response := request(http.MethodPost, importPath, input, cfg.publicOrigin, false); response.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous import returned %d", response.Code)
	}
	if response := request(http.MethodPost, importPath, input, cfg.issuer, true); response.Code != http.StatusForbidden {
		t.Fatalf("cross-origin import returned %d", response.Code)
	}
	if response := request(http.MethodPost, importPath, `{"source":"bangumi","source_id":"859","title":"forged"}`, cfg.publicOrigin, true); response.Code != http.StatusBadRequest {
		t.Fatalf("import accepted caller-provided metadata: %d", response.Code)
	}
	if response := request(http.MethodPost, importPath, `{"source":"bangumi","source_id":"176518"}`, cfg.publicOrigin, true); response.Code != http.StatusNotFound {
		t.Fatalf("non-game import returned %d", response.Code)
	}
	importWork := func(input string) catalogWork {
		t.Helper()
		response := request(http.MethodPost, importPath, input, cfg.publicOrigin, true)
		var work catalogWork
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &work) != nil || work.ID == 0 {
			t.Fatalf("import failed: %d %s", response.Code, response.Body)
		}
		return work
	}
	first := importWork(input)
	second := importWork(input)
	novel := importWork(`{"source":"vndb","source_id":"v34"}`)
	if first.ID != second.ID || first.ID == novel.ID || first.Title != "星之梦（详情）" ||
		first.CoverURL != bangumiCover || novel.CoverURL != vndbCover {
		t.Fatalf("catalog identity or verified metadata incorrect: %+v, %+v, %+v", first, second, novel)
	}
	var total int
	if err := db.QueryRow("SELECT COUNT(*) FROM works").Scan(&total); err != nil || total != 2 {
		t.Fatalf("expected one work per source identity: %d, %v", total, err)
	}
	var detail string
	if err := db.QueryRow("SELECT details_json FROM works WHERE id=?", first.ID).Scan(&detail); err != nil ||
		!strings.Contains(detail, `"infobox"`) {
		t.Fatalf("import did not preserve source detail: %v", err)
	}
}
