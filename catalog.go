package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	bangumi = "bangumi"
	vndb    = "vndb"

	bangumiCoverOrigin = "https://lain.bgm.tv"
	vndbCoverOrigin    = "https://t.vndb.org"
	catalogSearchLimit = 12
	catalogTimeout     = 6 * time.Second
	vndbFields         = "id,title,alttitle,titles.lang,titles.title,image.url,image.thumbnail"
)

var errWorkNotFound = errors.New("catalog work not found")

type catalogWork struct {
	ID            int64  `json:"id,omitempty"`
	Source        string `json:"source"`
	SourceID      string `json:"source_id"`
	SourceURL     string `json:"source_url"`
	Title         string `json:"title"`
	OriginalTitle string `json:"original_title,omitempty"`
	CoverURL      string `json:"cover_url"`
}

type catalogClient struct {
	http       *http.Client
	bangumiURL string
	vndbURL    string
}

func validWorkID(source, id string) bool {
	switch source {
	case vndb:
		if !strings.HasPrefix(id, "v") {
			return false
		}
		id = strings.TrimPrefix(id, "v")
	case bangumi:
	default:
		return false
	}
	number, err := strconv.ParseInt(id, 10, 64)
	return err == nil && number > 0 && strconv.FormatInt(number, 10) == id
}

func workSourceURL(source, id string) string {
	if source == bangumi {
		return "https://bgm.tv/subject/" + id
	}
	return "https://vndb.org/" + id
}

type bangumiSubject struct {
	ID     int64  `json:"id"`
	Type   int    `json:"type"`
	Name   string `json:"name"`
	NameCN string `json:"name_cn"`
	Images struct {
		Common string `json:"common"`
		Medium string `json:"medium"`
		Small  string `json:"small"`
		Grid   string `json:"grid"`
		Large  string `json:"large"`
	} `json:"images"`
}

func (s bangumiSubject) work() (catalogWork, bool) {
	id := strconv.FormatInt(s.ID, 10)
	title := firstTitle(s.NameCN, s.Name)
	if s.ID <= 0 || s.Type != 4 || title == "" {
		return catalogWork{}, false
	}
	return catalogWork{
		Source: bangumi, SourceID: id, SourceURL: workSourceURL(bangumi, id),
		Title: title, OriginalTitle: subtitle(title, s.Name),
		CoverURL: coverURL(bangumiCoverOrigin, s.Images.Common, s.Images.Medium, s.Images.Small, s.Images.Grid, s.Images.Large),
	}, true
}

type vndbNovel struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	AltTitle string `json:"alttitle"`
	Titles   []struct {
		Language string `json:"lang"`
		Title    string `json:"title"`
	} `json:"titles"`
	Image struct {
		URL       string `json:"url"`
		Thumbnail string `json:"thumbnail"`
	} `json:"image"`
}

func (n vndbNovel) work() (catalogWork, bool) {
	localized := make(map[string]string, len(n.Titles))
	for _, title := range n.Titles {
		localized[title.Language] = title.Title
	}
	title := firstTitle(localized["zh-Hans"], localized["zh-Hant"], localized["zh"], n.Title, n.AltTitle)
	if !validWorkID(vndb, n.ID) || title == "" {
		return catalogWork{}, false
	}
	return catalogWork{
		Source: vndb, SourceID: n.ID, SourceURL: workSourceURL(vndb, n.ID),
		Title: title, OriginalTitle: subtitle(title, firstTitle(n.AltTitle, n.Title)),
		CoverURL: coverURL(vndbCoverOrigin, n.Image.Thumbnail, n.Image.URL),
	}, true
}

func firstTitle(titles ...string) string {
	for _, title := range titles {
		if title = strings.TrimSpace(title); title != "" {
			return title
		}
	}
	return ""
}

func subtitle(title, original string) string {
	original = strings.TrimSpace(original)
	if original == title {
		return ""
	}
	return original
}

func coverURL(origin string, urls ...string) string {
	for _, candidate := range urls {
		u, err := url.Parse(candidate)
		if err == nil && u.User == nil && u.Scheme+"://"+u.Host == origin && u.Path != "" {
			return u.String()
		}
	}
	return ""
}

func (c catalogClient) search(ctx context.Context, source, query string) ([]catalogWork, error) {
	var rows []json.RawMessage
	if source == bangumi {
		payload := map[string]any{"keyword": query, "sort": "match", "filter": map[string]any{"type": []int{4}}}
		raw, err := c.fetch(ctx, http.MethodPost, c.bangumiURL+"/v0/search/subjects?limit="+strconv.Itoa(catalogSearchLimit), payload)
		if err != nil {
			return nil, err
		}
		var response struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(raw, &response); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(response.Data, &rows); err != nil {
			return nil, err
		}
	} else {
		var err error
		rows, err = c.vndbQuery(ctx, "search", query, "searchrank", catalogSearchLimit)
		if err != nil {
			return nil, err
		}
	}
	works := make([]catalogWork, 0, min(len(rows), catalogSearchLimit))
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		work, err := decodeWork(source, row)
		if err == nil && !seen[work.SourceID] {
			works = append(works, work)
			seen[work.SourceID] = true
			if len(works) == catalogSearchLimit {
				break
			}
		}
	}
	return works, nil
}

func (c catalogClient) detail(ctx context.Context, source, id string) (catalogWork, json.RawMessage, error) {
	var raw json.RawMessage
	if source == bangumi {
		var err error
		raw, err = c.fetch(ctx, http.MethodGet, c.bangumiURL+"/v0/subjects/"+id, nil)
		if err != nil {
			return catalogWork{}, nil, err
		}
	} else {
		rows, err := c.vndbQuery(ctx, "id", id, "id", 1)
		if err != nil {
			return catalogWork{}, nil, err
		}
		if len(rows) == 0 {
			return catalogWork{}, nil, errWorkNotFound
		}
		raw = rows[0]
	}
	work, err := decodeWork(source, raw)
	if err != nil {
		return catalogWork{}, nil, err
	}
	if work.SourceID != id {
		return catalogWork{}, nil, errWorkNotFound
	}
	return work, raw, nil
}

func decodeWork(source string, raw json.RawMessage) (catalogWork, error) {
	var work catalogWork
	var valid bool
	if source == bangumi {
		var subject bangumiSubject
		if err := json.Unmarshal(raw, &subject); err != nil {
			return catalogWork{}, err
		}
		work, valid = subject.work()
	} else {
		var novel vndbNovel
		if err := json.Unmarshal(raw, &novel); err != nil {
			return catalogWork{}, err
		}
		work, valid = novel.work()
	}
	if !valid {
		return catalogWork{}, errWorkNotFound
	}
	return work, nil
}

func (c catalogClient) vndbQuery(ctx context.Context, filter, query, sort string, limit int) ([]json.RawMessage, error) {
	fields := vndbFields
	if filter == "id" {
		fields += ",description,released,platforms,languages,developers.name,length_minutes,rating"
	}
	payload := map[string]any{
		"filters": []string{filter, "=", query}, "fields": fields, "sort": sort, "results": limit,
	}
	raw, err := c.fetch(ctx, http.MethodPost, c.vndbURL+"/vn", payload)
	if err != nil {
		return nil, err
	}
	var response struct {
		Results []json.RawMessage `json:"results"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return nil, err
	}
	if response.Results == nil {
		return nil, errors.New("VNDB response is missing results")
	}
	return response.Results, nil
}

func (c catalogClient) fetch(ctx context.Context, method, endpoint string, payload any) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, catalogTimeout)
	defer cancel()
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "TwelveYanqi/0.1 (Yancheng Institute of Technology visual novel club)")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound && method == http.MethodGet {
		return nil, errWorkNotFound
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("catalog upstream returned HTTP %d", res.StatusCode)
	}
	const maxSize = 1024 * 1024
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxSize+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxSize {
		return nil, errors.New("catalog upstream response is too large")
	}
	return raw, nil
}
