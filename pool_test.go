package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestNominationPoolCountsWorksWithoutMembers(t *testing.T) {
	ctx := context.Background()
	db, err := openStore(ctx, filepath.Join(t.TempDir(), "pool.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cfg := config{publicOrigin: "http://127.0.0.1:8091"}
	a := newApp(cfg, db)

	tokens := map[string]string{
		"first":  strings.Repeat("A", 43),
		"second": strings.Repeat("B", 42) + "A",
	}
	for _, name := range []string{"first", "second"} {
		if err := a.saveSession(ctx, identity{Issuer: "test", Subject: name, Name: name}, tokens[name], ""); err != nil {
			t.Fatal(err)
		}
	}
	memberID := func(subject string) int64 {
		t.Helper()
		var id int64
		if err := db.QueryRowContext(ctx, "SELECT id FROM members WHERE subject = ?", subject).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}

	shared, err := a.saveCatalogWork(ctx, catalogWork{Source: vndb, SourceID: "v34", Title: "星之梦", CoverURL: "https://example.invalid/cover.jpg"}, []byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	single, err := a.saveCatalogWork(ctx, catalogWork{Source: bangumi, SourceID: "859", Title: "孤星"}, []byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		subject string
		work    int64
	}{{"first", shared}, {"second", shared}, {"second", single}} {
		if _, err := db.ExecContext(ctx, "INSERT INTO nomination_draft_works (member_id, work_id) VALUES (?, ?)", memberID(row.subject), row.work); err != nil {
			t.Fatal(err)
		}
	}

	request := func(token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, cfg.publicOrigin+"/api/nomination/pool", nil)
		if token != "" {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		return w
	}

	if got := request("").Code; got != http.StatusUnauthorized {
		t.Fatalf("anonymous pool read got HTTP %d", got)
	}

	w := request(tokens["first"])
	var pool nominationPool
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &pool) != nil {
		t.Fatalf("pool read failed: HTTP %d %s", w.Code, w.Body.String())
	}
	if pool.WorksCount != 2 || pool.Nominations != 3 || len(pool.Works) != 2 {
		t.Fatalf("unexpected pool totals: %+v", pool)
	}
	if pool.Works[0].Title != "星之梦" || pool.Works[0].Nominations != 2 ||
		pool.Works[0].SourceURL != "https://vndb.org/v34" || pool.Works[1].Nominations != 1 {
		t.Fatalf("unexpected pool works: %+v", pool.Works)
	}
	if strings.Contains(w.Body.String(), "first") || strings.Contains(w.Body.String(), "second") {
		t.Fatal("pool response leaked member identities")
	}
}
