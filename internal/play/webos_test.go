package play

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// The player of an LG TV gets the video without the cookie of the page.
func TestPlayInAppOnTV(t *testing.T) {
	l, ctx := newLab(t, nil), context.Background()
	tv := Device{Name: "LG TV", Containers: []string{"mp4", "mkv"}, Video: []string{"h264"}, Audio: []string{"eac3"}, OpenLink: true}
	p, err := l.Start(ctx, kid, Request{MediaID: l.film, Device: tv})
	if err != nil {
		t.Fatal(err)
	}
	if p.URL != "/play/"+p.ID+"/master.m3u8" || p.Subtitles[0].URL != "/play/"+p.ID+"/subtitles/3.vtt" {
		t.Errorf("addresses = %s %s", p.URL, p.Subtitles[0].URL)
	}
	get := func(part string) (int, string) {
		resp, err := http.Get(l.web.URL + "/play/" + p.ID + "/" + part)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	if code, body := get("master.m3u8"); code != http.StatusOK || strings.Contains(body, secret) {
		t.Errorf("video = %d %s", code, body)
	}
	if code, body := get("subtitles/3.vtt"); code != http.StatusOK || !strings.Contains(body, "Hello") {
		t.Errorf("subtitle = %d %s", code, body)
	}
	// It is still somebody's own: it remembers where they are, and stops with them.
	if _, err := l.Seen(ctx, kid, p.ID, Report{Position: 1300}); err != nil || !l.jf.has("position kid film 1300") {
		t.Errorf("position not saved: %v %v", err, l.jf.calls)
	}
	if err := l.Stop(ctx, kid, p.ID, nil, false); err != nil {
		t.Fatal(err)
	}
	if code, _ := get("master.m3u8"); code != http.StatusNotFound {
		t.Errorf("after stopping = %d", code)
	}
}

func TestDolbyVisionInMKV(t *testing.T) {
	has := func(d Device) bool {
		b, _ := json.Marshal(d.profile(qualities[0]))
		return strings.Contains(string(b), `"Value":"DOVI"`)
	}
	d := Device{Containers: []string{"mp4", "mkv"}, HDR: true, DolbyVision: true, OpenLink: true}.clean()
	if b, _ := json.Marshal(d.profile(qualities[0])); !has(d) {
		t.Errorf("an MKV with only Dolby Vision plays as it is: %s", b)
	}
	// A phone plays those as they are.
	if d.OpenLink = false; has(d) {
		t.Error("a rule for LG's player counts for everybody")
	}
}

func TestMpvTakesEveryFile(t *testing.T) {
	b, _ := json.Marshal(Device{Name: "laptop", Kind: Desktop, OpenLink: true, Mpv: true, Containers: []string{"mp4", "mkv"}, HDR: true}.clean().profile(qualities[0]))
	all := string(b)
	// Any file, any of its sound tracks, and pictures as subtitles without a conversion.
	for _, has := range []string{`"DirectPlayProfiles":[{"Type":"Video"}]`, `"Format":"pgssub","Method":"Embed"`, `"Container":"ts"`} {
		if !strings.Contains(all, has) {
			t.Errorf("no %s in %s", has, all)
		}
	}
	if strings.Contains(all, "IsSecondaryAudio") {
		t.Errorf("only the first sound track plays: %s", all)
	}
	if strings.Contains(all, "|DOVI\"") {
		t.Errorf("an mpv that can't show Dolby Vision alone gets it: %s", all)
	}
}
