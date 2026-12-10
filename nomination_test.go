package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestNominationDraftIsolationAndLimit(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "draft.sqlite")
	cfg := config{publicOrigin: "http://127.0.0.1:8091"}
	db, err := openStore(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { db.Close() }()
	a := newApp(cfg, db)
	tokens := map[string]string{"first": strings.Repeat("A", 43), "second": strings.Repeat("B", 42) + "A"}
	for _, name := range []string{"first", "second"} {
		if err := a.saveSession(ctx, identity{Issuer: "test", Subject: name, Name: name}, tokens[name], ""); err != nil {
			t.Fatal(err)
		}
	}
	var workIDs []int64
	for i := 1; i <= nominationDraftLimit+1; i++ {
		sourceID := "v" + strconv.Itoa(i)
		id, err := a.saveCatalogWork(ctx, catalogWork{Source: vndb, SourceID: sourceID, Title: "Visual novel " + sourceID}, []byte("{}"))
		if err != nil {
			t.Fatal(err)
		}
		workIDs = append(workIDs, id)
	}
	request := func(method, path, token, origin string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, cfg.publicOrigin+path, nil)
		r.Header.Set("Origin", origin)
		if token != "" {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: tokens[token]})
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		return w
	}
	draftPath := "/api/nomination/draft"
	itemPath := func(id int64) string { return draftPath + "/" + strconv.FormatInt(id, 10) }
	assertDraft := func(w *httptest.ResponseRecorder, wantCount int) nominationDraft {
		t.Helper()
		var draft nominationDraft
		if err := json.Unmarshal(w.Body.Bytes(), &draft); err != nil || w.Code != http.StatusOK || draft.Works == nil || len(draft.Works) != wantCount {
			t.Fatalf("expected %d works, got HTTP %d: %s", wantCount, w.Code, w.Body.String())
		}
		return draft
	}
	if got := request(http.MethodGet, draftPath, "", "").Code; got != http.StatusUnauthorized {
		t.Fatalf("anonymous read got HTTP %d", got)
	}
	if got := request(http.MethodPut, itemPath(workIDs[0]), "first", "https://other.example").Code; got != http.StatusForbidden {
		t.Fatalf("wrong-origin update got HTTP %d", got)
	}
	assertDraft(request(http.MethodGet, draftPath, "first", ""), 0)
	first := assertDraft(request(http.MethodPut, itemPath(workIDs[0]), "first", cfg.publicOrigin), 1)
	if first.Works[0].SourceURL != "https://vndb.org/v1" {
		t.Fatalf("incorrect source link: %q", first.Works[0].SourceURL)
	}
	var jobs sync.WaitGroup
	statuses := make(chan int, len(workIDs)-1)
	for _, id := range workIDs[1:] {
		jobs.Add(1)
		go func() {
			defer jobs.Done()
			statuses <- request(http.MethodPut, itemPath(id), "first", cfg.publicOrigin).Code
		}()
	}
	jobs.Wait()
	close(statuses)
	conflicts := 0
	for code := range statuses {
		switch code {
		case http.StatusOK:
		case http.StatusConflict:
			conflicts++
		default:
			t.Fatalf("concurrent add got HTTP %d", code)
		}
	}
	if conflicts != 1 {
		t.Fatalf("expected one rejected add at the limit, got %d", conflicts)
	}
	assertDraft(request(http.MethodPut, itemPath(workIDs[0]), "first", cfg.publicOrigin), nominationDraftLimit)
	assertDraft(request(http.MethodGet, draftPath, "second", ""), 0)
	assertDraft(request(http.MethodDelete, itemPath(workIDs[0]), "second", cfg.publicOrigin), 0)
	assertDraft(request(http.MethodGet, draftPath, "first", ""), nominationDraftLimit)
	assertDraft(request(http.MethodDelete, itemPath(workIDs[0]), "first", cfg.publicOrigin), nominationDraftLimit-1)
	assertDraft(request(http.MethodDelete, itemPath(workIDs[0]), "first", cfg.publicOrigin), nominationDraftLimit-1)

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = openStore(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	a = newApp(cfg, db)
	assertDraft(request(http.MethodGet, draftPath, "first", ""), nominationDraftLimit-1)
}
