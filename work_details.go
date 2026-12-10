package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
)

type workDetailField struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type workDetails struct {
	catalogWork
	Summary string            `json:"summary,omitempty"`
	Fields  []workDetailField `json:"fields,omitempty"`
}

var (
	vndbSpoiler = regexp.MustCompile(`(?is)\[spoiler\].*?(?:\[/spoiler\]|$)`)
	vndbMarkup  = regexp.MustCompile(`(?i)\[/?(?:url|b|i|u|s|quote|raw)(?:=[^\]\r\n]*)?\]`)
)

func (d *workDetails) add(label, value string) {
	if value = strings.TrimSpace(value); value != "" {
		d.Fields = append(d.Fields, workDetailField{label, value})
	}
}

func parseWorkDetails(work catalogWork, raw json.RawMessage) (workDetails, error) {
	details := workDetails{catalogWork: work}
	if work.Source == bangumi {
		var subject struct {
			bangumiSubject
			Summary string `json:"summary"`
			Date    string `json:"date"`
			Rating  struct {
				Score float64 `json:"score"`
			} `json:"rating"`
			Infobox []struct {
				Key   string          `json:"key"`
				Value json.RawMessage `json:"value"`
			} `json:"infobox"`
		}
		if err := json.Unmarshal(raw, &subject); err != nil {
			return workDetails{}, err
		}
		details.Summary = strings.TrimSpace(subject.Summary)
		details.CoverURL = coverURL(bangumiCoverOrigin, subject.Images.Large, work.CoverURL)
		details.add("发行日期", subject.Date)
		for _, entry := range subject.Infobox {
			switch entry.Key {
			case "平台", "游戏类型", "开发", "发行", "剧本", "原画", "音乐":
				details.add(entry.Key, bangumiInfoboxText(entry.Value))
			}
		}
		if subject.Rating.Score > 0 {
			details.add("Bangumi 评分", fmt.Sprintf("%.1f / 10", subject.Rating.Score))
		}
		return details, nil
	}

	var novel struct {
		vndbNovel
		Description string   `json:"description"`
		Released    string   `json:"released"`
		Platforms   []string `json:"platforms"`
		Languages   []string `json:"languages"`
		Length      int      `json:"length_minutes"`
		Rating      float64  `json:"rating"`
		Developers  []struct {
			Name string `json:"name"`
		} `json:"developers"`
	}
	if err := json.Unmarshal(raw, &novel); err != nil {
		return workDetails{}, err
	}
	details.Summary = strings.TrimSpace(vndbMarkup.ReplaceAllString(vndbSpoiler.ReplaceAllString(novel.Description, ""), ""))
	details.CoverURL = coverURL(vndbCoverOrigin, novel.Image.URL, work.CoverURL)
	details.add("首次发行", novel.Released)
	details.add("平台", displayCodes(novel.Platforms, vndbPlatformNames))
	details.add("可用语言", displayCodes(novel.Languages, vndbLanguageNames))
	var developers []string
	for _, developer := range novel.Developers {
		if name := strings.TrimSpace(developer.Name); name != "" {
			developers = append(developers, name)
		}
	}
	details.add("开发", strings.Join(developers, " / "))
	if novel.Length > 0 {
		details.add("平均游玩时长", fmt.Sprintf("%d 分钟", novel.Length))
	}
	if novel.Rating > 0 {
		details.add("VNDB 评分", fmt.Sprintf("%.1f / 10", novel.Rating/10))
	}
	return details, nil
}

var vndbPlatformNames = map[string]string{
	"win": "Windows", "mac": "macOS", "lin": "Linux", "and": "Android", "ios": "iOS",
	"web": "网页", "swi": "Nintendo Switch", "ps4": "PS4", "ps5": "PS5", "psv": "PS Vita",
	"psp": "PSP", "drc": "Dreamcast", "ps2": "PS2", "ps3": "PS3",
}

var vndbLanguageNames = map[string]string{
	"ja": "日语", "en": "英语", "zh": "中文", "zh-Hans": "简体中文", "zh-Hant": "繁体中文",
	"ko": "韩语", "fr": "法语", "de": "德语", "es": "西班牙语", "ru": "俄语",
}

func displayCodes(codes []string, labels map[string]string) string {
	names := make([]string, 0, len(codes))
	for _, code := range codes {
		names = append(names, firstTitle(labels[code], code))
	}
	return strings.Join(names, " / ")
}

func bangumiInfoboxText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var values []struct {
		Value string `json:"v"`
	}
	if json.Unmarshal(raw, &values) != nil {
		return ""
	}
	var parts []string
	for _, item := range values {
		if value := strings.TrimSpace(item.Value); value != "" {
			parts = append(parts, value)
		}
	}
	return strings.Join(parts, " / ")
}

func (a *app) catalogWorkDetails(w http.ResponseWriter, r *http.Request) {
	if !a.catalogSignedIn(w, r) {
		return
	}
	source, id := r.PathValue("source"), r.PathValue("id")
	if !validWorkID(source, id) {
		catalogError(w, http.StatusBadRequest, "作品来源或编号无效。")
		return
	}
	work, raw, err := a.catalog.detail(r.Context(), source, id)
	if errors.Is(err, errWorkNotFound) {
		catalogError(w, http.StatusNotFound, "来源中未找到该作品。")
		return
	}
	if err != nil {
		catalogError(w, http.StatusBadGateway, "暂时无法读取作品详情。")
		return
	}
	details, err := parseWorkDetails(work, raw)
	if err != nil {
		catalogError(w, http.StatusBadGateway, "暂时无法读取作品详情。")
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=300")
	writeCatalogJSON(w, http.StatusOK, details)
}
