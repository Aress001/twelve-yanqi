package main

import (
	"context"
	"log/slog"
	"net/http"
)

// 实时提名池：当前所有被提名过的作品与提名人数。只回作品与计数，不回成员身份。
type poolWork struct {
	ID            int64  `json:"id"`
	Source        string `json:"source"`
	SourceID      string `json:"source_id"`
	Title         string `json:"title"`
	OriginalTitle string `json:"original_title"`
	CoverURL      string `json:"cover_url"`
	SourceURL     string `json:"source_url"`
	Nominations   int    `json:"nominations"`
}

type nominationPool struct {
	Works       []poolWork `json:"works"`
	WorksCount  int        `json:"works_count"`
	Nominations int        `json:"nominations"`
}

func (a *app) getNominationPool(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.catalogMember(w, r); !ok {
		return
	}
	pool, err := readNominationPool(r.Context(), a.db)
	if err != nil {
		slog.Error("nomination pool read failed", "error", err)
		catalogError(w, http.StatusServiceUnavailable, "暂时无法读取提名池，请重试。")
		return
	}
	writeCatalogJSON(w, http.StatusOK, pool)
}

func readNominationPool(ctx context.Context, db draftQueryer) (nominationPool, error) {
	rows, err := db.QueryContext(ctx, `SELECT w.id, w.source, w.source_id, w.title, w.original_title, w.cover_url, COUNT(d.member_id)
		FROM works AS w JOIN nomination_draft_works AS d ON d.work_id = w.id
		GROUP BY w.id ORDER BY COUNT(d.member_id) DESC, w.title`)
	if err != nil {
		return nominationPool{}, err
	}
	defer rows.Close()
	pool := nominationPool{Works: []poolWork{}}
	for rows.Next() {
		var work poolWork
		if err := rows.Scan(&work.ID, &work.Source, &work.SourceID, &work.Title, &work.OriginalTitle,
			&work.CoverURL, &work.Nominations); err != nil {
			return nominationPool{}, err
		}
		work.SourceURL = workSourceURL(work.Source, work.SourceID)
		pool.Works = append(pool.Works, work)
		pool.Nominations += work.Nominations
	}
	if err := rows.Err(); err != nil {
		return nominationPool{}, err
	}
	pool.WorksCount = len(pool.Works)
	return pool, nil
}
