package subs

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"html"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const YIFYURL = "https://yifysubtitles.ch"

// YIFY reads yifysubtitles.ch, which has subtitles for movies only. It has no
// API, so this reads its pages.
type YIFY struct {
	BaseURL string
	Enabled bool
	HTTP    *http.Client

	busy pause
}

func NewYIFY(enabled bool) *YIFY {
	return &YIFY{BaseURL: YIFYURL, Enabled: enabled, HTTP: &http.Client{Timeout: 30 * time.Second}}
}

func (y *YIFY) Name() string     { return NameYIFY }
func (y *YIFY) Configured() bool { return y.Enabled }
func (y *YIFY) Covers(q Query) bool {
	return !q.IsEpisode() && reIMDB.MatchString(q.IMDBID) && languageNames[q.Language] != ""
}

// yifyAgent: the site serves browsers only, as some indexers do.
const yifyAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

var (
	reIMDB     = regexp.MustCompile(`^tt\d{5,10}$`)
	reYIFYID   = regexp.MustCompile(`^[a-z0-9-]{1,300}$`)
	reYIFYRow  = regexp.MustCompile(`(?s)<tr[^>]*>(.*?)</tr>`)
	reYIFYCell = regexp.MustCompile(`(?s)<td[^>]*>(.*?)</td>`)
	reYIFYLink = regexp.MustCompile(`href="(?:https?://[^/"]+)?/subtitles/([^"/]+)"`)
	reBreak    = regexp.MustCompile(`(?i)<br\s*/?>`)
	reAnyTag   = regexp.MustCompile(`<[^>]*>`)
)

func (y *YIFY) get(ctx context.Context, path string) ([]byte, error) {
	if y.busy.active() {
		return nil, ErrBusy
	}
	data, err := fetch(ctx, y.HTTP, strings.TrimRight(y.BaseURL, "/")+path, yifyAgent)
	if errors.Is(err, ErrBusy) {
		y.busy.start(5 * time.Minute)
	}
	return data, err
}

func (y *YIFY) Search(ctx context.Context, q Query) ([]Subtitle, error) {
	page, err := y.get(ctx, "/movie-imdb/"+q.IMDBID)
	if isStatus(err, http.StatusNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	found := withWords(parseYIFY(string(page), q.Language), q)
	for i := range found {
		found[i].PageURL = strings.TrimRight(y.BaseURL, "/") + "/subtitles/" + found[i].ID
	}
	return found, nil
}

// parseYIFY reads the table of a movie's page: votes, language, release names,
// hearing-impaired mark, uploader. Best voted first.
func parseYIFY(page, lang string) []Subtitle {
	type voted struct {
		sub   Subtitle
		votes int
	}
	var list []voted
	for _, row := range reYIFYRow.FindAllStringSubmatch(page, -1) {
		cells := reYIFYCell.FindAllStringSubmatch(row[1], -1)
		if len(cells) < 4 {
			continue
		}
		link := reYIFYLink.FindStringSubmatch(cells[2][1])
		if link == nil || !reYIFYID.MatchString(link[1]) || !strings.EqualFold(cellText(cells[1][1]), languageNames[lang]) {
			continue
		}
		var names []string
		for _, n := range strings.Split(reBreak.ReplaceAllString(cells[2][1], "\n"), "\n") {
			if n = strings.TrimSpace(strings.TrimPrefix(cellText(n), "subtitle ")); n != "" && n != "subtitle" {
				names = append(names, n)
			}
		}
		votes, _ := strconv.Atoi(cellText(cells[0][1]))
		list = append(list, voted{Subtitle{ID: link[1], Release: strings.Join(names, "\n"), Language: lang,
			HearingImpair: strings.Contains(cells[3][1], "hi-subtitle")}, votes})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].votes > list[j].votes })
	out := make([]Subtitle, len(list))
	for i, v := range list {
		out[i] = v.sub
	}
	return out
}

func cellText(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(reAnyTag.ReplaceAllString(s, " "))), " ")
}

// Download unpacks the .srt from the zip file the site serves.
func (y *YIFY) Download(ctx context.Context, sub Subtitle) ([]byte, error) {
	if !reYIFYID.MatchString(sub.ID) {
		return nil, ErrUnknown
	}
	data, err := y.get(ctx, "/subtitle/"+sub.ID+".zip")
	if err != nil {
		return nil, err
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, ErrNotSubtitle
	}
	for _, f := range zr.File {
		if !strings.HasSuffix(strings.ToLower(f.Name), ".srt") || strings.HasPrefix(f.Name, "__MACOSX/") {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer r.Close()
		return io.ReadAll(io.LimitReader(r, 4<<20))
	}
	return nil, ErrNotSubtitle
}

// Check looks up a well-known movie.
func (y *YIFY) Check(ctx context.Context) error {
	found, err := y.Search(ctx, Query{Language: "en", IMDBID: "tt0133093"}) // The Matrix
	if err == nil && len(found) == 0 {
		err = errors.New("found nothing for a movie it should have; the site may have changed")
	}
	return err
}
