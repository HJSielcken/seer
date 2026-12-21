package subs

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// el encodes one EBML element with a 1-byte size (enough for tests).
func el(id []byte, payload ...[]byte) []byte {
	body := bytes.Join(payload, nil)
	out := append([]byte{}, id...)
	if len(body) < 127 {
		out = append(out, 0x80|byte(len(body)))
	} else {
		out = append(out, 0x40|byte(len(body)>>8), byte(len(body)))
	}
	return append(out, body...)
}

func TestMKVSubtitleTracks(t *testing.T) {
	sub := func(lang string, forced bool) []byte {
		parts := [][]byte{el([]byte{0x83}, []byte{17}), el([]byte{0x86}, []byte("S_TEXT/UTF8"))}
		if lang != "" {
			parts = append(parts, el([]byte{0x22, 0xB5, 0x9C}, []byte(lang)))
		}
		if forced {
			parts = append(parts, el([]byte{0x55, 0xAA}, []byte{1}))
		}
		return el([]byte{0xAE}, parts...)
	}
	video := el([]byte{0xAE}, el([]byte{0x83}, []byte{1}))
	tracks := el([]byte{0x16, 0x54, 0xAE, 0x6B}, video, sub("dut", false), sub("", false), sub("eng", true))
	info := el([]byte{0x15, 0x49, 0xA9, 0x66}, []byte("info"))
	seg := append([]byte{0x18, 0x53, 0x80, 0x67, 0x01, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF}, append(info, tracks...)...)
	file := append(el([]byte{0x1A, 0x45, 0xDF, 0xA3}, []byte{0x42, 0x86, 0x81, 0x01}), seg...)

	got, err := parseMKV(bufio.NewReader(bytes.NewReader(file)))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Language != "dut" || got[1].Language != "eng" || !got[2].Forced {
		t.Fatalf("tracks = %+v", got)
	}
	if !SameLanguage("eng", "en") || !SameLanguage("en-US", "en") || !SameLanguage("nld", "nl") || SameLanguage("dut", "en") {
		t.Error("SameLanguage")
	}
	if _, err := parseMKV(bufio.NewReader(strings.NewReader("not a video file at all"))); err == nil {
		t.Error("expected error for non-mkv")
	}
}

func TestHash(t *testing.T) {
	p := filepath.Join(t.TempDir(), "v.mkv")
	if err := os.WriteFile(p, make([]byte, 200<<10), 0o644); err != nil {
		t.Fatal(err)
	}
	h, err := Hash(p)
	if err != nil || h != "0000000000032000" { // size only, since content is zero
		t.Fatalf("hash = %s %v", h, err)
	}
}

func TestClean(t *testing.T) {
	in := "\xef\xbb\xbf1\r\n00:00:01,000 --> 00:00:02,000\r\n[DOOR CREAKS]\r\n\r\n2\r\n00:00:03,000 --> 00:00:04,000\r\nJOHN: <font color=\"red\">Hello</font> (whispers)\r\n"
	got := string(Clean([]byte(in), true))
	want := "2\n00:00:03,000 --> 00:00:04,000\nHello\n"
	if got != want {
		t.Fatalf("Clean = %q, want %q", got, want)
	}
}

func TestOpenSubtitles(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/file.srt" && r.Header.Get("Api-Key") != "k" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/subtitles":
			q := r.URL.Query()
			if q.Get("parent_imdb_id") != "903747" || q.Get("season_number") != "1" || q.Get("languages") != "en" {
				t.Errorf("query = %v", q)
			}
			w.Write([]byte(`{"data":[
			 {"attributes":{"language":"en","release":"Breaking.Bad.S01E01.720p.HDTV","hearing_impaired":true,"download_count":9000,"files":[{"file_id":1}]}},
			 {"attributes":{"language":"en","release":"Breaking.Bad.S01E01.1080p.BluRay.x264-ROVERS","download_count":100,"ratings":8.5,"votes":4,"files":[{"file_id":2}]}},
			 {"attributes":{"language":"en","release":"whatever","machine_translated":true,"ratings":null,"votes":null,"moviehash_match":true,"files":[{"file_id":3}]}}]}`))
		case "/download":
			w.Write([]byte(`{"link":"` + srv.URL + `/file.srt","remaining":0,"reset_time_utc":"2999-01-01T00:00:00Z"}`))
		case "/file.srt":
			w.Write([]byte("1\n00:00:01,000 --> 00:00:02,000\nHi\n"))
		}
	}))
	defer srv.Close()
	o := NewOpenSubtitles("k", "", "")
	o.BaseURL = srv.URL
	ctx := context.Background()
	cands, err := o.Search(ctx, Query{Language: "en", IMDBID: "tt0903747", Season: 1, Episode: 1})
	if err != nil || len(cands) != 3 {
		t.Fatalf("search: %v %+v", err, cands)
	}
	rated, err := o.Search(ctx, Query{Language: "en", IMDBID: "tt0903747", Season: 1, Episode: 1, ByRating: true})
	if err != nil || rated[0].FileID != 2 || rated[0].Rating != 8.5 || rated[1].FileID != 1 {
		t.Fatalf("by rating: %v %+v", err, rated)
	}
	best, ok := Pick(cands, "Breaking.Bad.S01E01.1080p.BluRay.x264-ROVERS", true)
	if !ok || best.FileID != 2 {
		t.Fatalf("picked %+v", best)
	}
	if b, err := o.Download(ctx, 2); err != nil || !strings.Contains(string(b), "Hi") {
		t.Fatalf("download: %v %q", err, b)
	}
	if _, err := o.Download(ctx, 2); err != ErrQuota {
		t.Fatalf("expected quota error, got %v", err)
	}
}

func box(typ string, parts ...[]byte) []byte {
	body := bytes.Join(parts, nil)
	b := make([]byte, 8, 8+len(body))
	binary.BigEndian.PutUint32(b, uint32(8+len(body)))
	copy(b[4:], typ)
	return append(b, body...)
}

func mp4Track(handler, lang, name string, elng string) []byte {
	hdlr := append(append(make([]byte, 8), handler...), make([]byte, 12)...)
	hdlr = append(hdlr, name+"\x00"...)
	mdhd := make([]byte, 22)
	if lang != "" {
		v := uint16(lang[0]-0x60)<<10 | uint16(lang[1]-0x60)<<5 | uint16(lang[2]-0x60)
		binary.BigEndian.PutUint16(mdhd[20:], v)
	}
	stsd := append(make([]byte, 8), box("tx3g", make([]byte, 8))...)
	mdia := [][]byte{box("mdhd", mdhd), box("hdlr", hdlr), box("minf", box("stbl", box("stsd", stsd)))}
	if elng != "" {
		mdia = append(mdia, box("elng", make([]byte, 4), []byte(elng+"\x00")))
	}
	return box("trak", box("tkhd", make([]byte, 84)), box("mdia", mdia...))
}

func TestMP4SubtitleTracks(t *testing.T) {
	moov := box("moov", box("mvhd", make([]byte, 100)),
		mp4Track("vide", "und", "VideoHandler", ""),
		mp4Track("soun", "jpn", "SoundHandler", ""),
		mp4Track("sbtl", "eng", "English", ""),
		mp4Track("text", "ita", "Italian Forced", ""),
		mp4Track("sbtl", "dut", "Nederlands", "nl-NL"))
	// moov after a large mdat, as in most downloaded files.
	file := bytes.Join([][]byte{box("ftyp", []byte("isom\x00\x00\x02\x00isomiso2")), box("mdat", make([]byte, 5000)), moov}, nil)
	got, err := parseMP4(bytes.NewReader(file))
	if err != nil {
		t.Fatal(err)
	}
	want := []Track{
		{Language: "eng", Codec: "tx3g", Name: "English"},
		{Language: "ita", Codec: "tx3g", Name: "Italian Forced", Forced: true},
		{Language: "nl-NL", Codec: "tx3g", Name: "Nederlands"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
	if !SameLanguage(got[0].Language, "en") || !SameLanguage(got[2].Language, "nl") {
		t.Fatal("language match")
	}
	if _, err := parseMP4(strings.NewReader("not a video file at all")); err == nil {
		t.Fatal("expected error for non-mp4")
	}
}
