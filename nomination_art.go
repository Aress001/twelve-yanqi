package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"time"
)

const nominationArtLimit = 4 << 20

var bangumiCoverPath = regexp.MustCompile(`^(?:/r/(?:100|200|400|800))?(/pic/cover/l/[a-zA-Z0-9]{2}/[a-zA-Z0-9]{2}/[a-zA-Z0-9_-]+\.(?:jpe?g|png|webp|gif))$`)

func (a *app) getBangumiCover(w http.ResponseWriter, r *http.Request) {
	if !a.catalogSignedIn(w, r) {
		return
	}
	path := r.URL.Query().Get("path")
	if len(path) > 160 {
		http.NotFound(w, r)
		return
	}
	match := bangumiCoverPath.FindStringSubmatch(path)
	if match == nil {
		http.NotFound(w, r)
		return
	}
	urls := []string{bangumiCoverOrigin + path}
	fallback := match[1]
	if path == fallback {
		fallback = "/r/400" + fallback
	}
	urls = append(urls, bangumiCoverOrigin+fallback)
	a.writeArtwork(w, r, urls, "private, max-age=3600")
}

func (a *app) getNominationArtwork(w http.ResponseWriter, r *http.Request) {
	member, ok := a.catalogMember(w, r)
	if !ok {
		return
	}
	workID, err := strconv.ParseInt(r.PathValue("work"), 10, 64)
	if err != nil || workID < 1 {
		http.NotFound(w, r)
		return
	}
	var source, thumbnail string
	var raw []byte
	err = a.db.QueryRowContext(r.Context(), `SELECT w.source, w.cover_url, w.details_json
		FROM nomination_draft_works AS d JOIN works AS w ON w.id = d.work_id
		WHERE d.member_id = ? AND d.work_id = ?`, member.ID, workID).Scan(&source, &thumbnail, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "作品图暂不可用。", http.StatusServiceUnavailable)
		return
	}

	a.writeArtwork(w, r, nominationArtworkURLs(source, thumbnail, raw), "private, no-store")
}

func (a *app) writeArtwork(w http.ResponseWriter, r *http.Request, candidates []string, cacheControl string) {
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	for _, candidate := range candidates {
		attempt, done := context.WithTimeout(ctx, 2500*time.Millisecond)
		data, contentType := a.readNominationArtwork(attempt, candidate)
		done()
		if len(data) > 0 {
			w.Header().Set("Content-Type", contentType)
			w.Header().Set("Cache-Control", cacheControl)
			_, _ = w.Write(data)
			return
		}
	}
	http.NotFound(w, r)
}

func nominationArtworkURLs(source, thumbnail string, raw []byte) []string {
	var origin string
	var candidates []string
	switch source {
	case bangumi:
		origin = bangumiCoverOrigin
		var work bangumiSubject
		if json.Unmarshal(raw, &work) == nil {
			candidates = append(candidates, work.Images.Large, work.Images.Common, work.Images.Medium)
		}
	case vndb:
		origin = vndbCoverOrigin
		var work vndbNovel
		if json.Unmarshal(raw, &work) == nil {
			candidates = append(candidates, work.Image.URL, work.Image.Thumbnail)
		}
	default:
		return nil
	}
	seen := make(map[string]bool)
	var urls []string
	for _, candidate := range append(candidates, thumbnail) {
		if url := coverURL(origin, candidate); url != "" && !seen[url] {
			seen[url] = true
			urls = append(urls, url)
		}
	}
	return urls
}

func (a *app) readNominationArtwork(ctx context.Context, src string) ([]byte, string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		return nil, ""
	}
	req.Header.Set("Accept", "image/webp,image/jpeg,image/png,image/gif")
	req.Header.Set("User-Agent", "TwelveYanqi/0.1")
	// The shared upstream client returns redirects without following them.
	res, err := a.http.Do(req)
	if err != nil {
		return nil, ""
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.ContentLength > nominationArtLimit {
		return nil, ""
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, nominationArtLimit+1))
	if err != nil || len(data) > nominationArtLimit {
		return nil, ""
	}
	contentType := http.DetectContentType(data)
	switch contentType {
	case "image/jpeg", "image/png", "image/webp", "image/gif":
		return data, contentType
	default:
		return nil, ""
	}
}
