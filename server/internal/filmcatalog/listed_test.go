package filmcatalog

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/nathanxiangang-web/cilihub/server/internal/store"
)

func TestListedOpenListDownloads(t *testing.T) {
	t.Setenv("CILIHUB_OPENLIST_LINKS", "1")
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "session" {
			t.Error("missing session")
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/me":
			fmt.Fprint(w, `{"code":200,"data":{"base_path":"/shared/videos"}}`)
		case "POST /api/fs/list":
			fmt.Fprint(w, `{"code":200,"data":{"total":5,"content":[
    {"name":"A + 30% #1?.mp4","sign":"some+value:0"},
    {"name":"expired.mp4","sign":"gone:1"},
    {"name":"bad.mp4","sign":"invalid"},
    {"name":"../outside.mp4","sign":"bad:0"},
    {"name":"other.txt","sign":"text:0"}]}}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	defer server.Close()
	src := &openList{origin: server.URL, client: server.Client(), token: "session"}
	c := catalog{source: src, root: "/电影"}
	ctx := context.Background()
	if _, err := c.scan(ctx); err != nil {
		t.Fatal(err)
	}
	name := "/电影/A + 30% #1?.mp4"
	u, err := url.Parse(src.listedURL(name))
	if err != nil || u.Scheme+"://"+u.Host != server.URL || u.Path != "/d/shared/videos"+name || u.Query().Get("sign") != "some+value:0" || u.Fragment != "" || len(u.Query()) != 1 {
		t.Fatal("incorrect signed download URL")
	}
	for _, file := range []string{"/电影/expired.mp4", "/电影/bad.mp4", "/outside.mp4", "/电影/other.txt"} {
		if src.listedURL(file) != "" {
			t.Errorf("unexpected published file %q", file)
		}
	}
	src.indexDownloads(ctx, nil)
	if src.listedURL(name) != "" {
		t.Error("left old address after replacement")
	}
}

func TestPlayAddressUsesSignedIndexOnlyForSelectedPublicFile(t *testing.T) {
	t.Setenv("CILIHUB_OPENLIST_LINKS", "1")
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("address lookup must not touch provider: %s", r.URL.Path)
		w.WriteHeader(http.StatusTeapot)
	}))
	defer server.Close()
	source := &openList{origin: server.URL, client: server.Client(), downloads: map[string]listedDownload{
		"/public/A #1?.mp4":   {address: server.URL + "/d/public/A%20%231%3F.mp4?sign=test%2Bkey%3A0"},
		"/public/expired.mp4": {address: server.URL + "/d/public/expired.mp4?sign=expired%3A1", expires: 1},
	}}
	adapter := &Adapter{configured: true, catalog: catalog{source: source}}
	work := store.WorkDetail{
		Work: store.WorkRow{ID: 12, Title: "fixture", Visible: true},
		Files: []store.FileRow{
			{FileID: 77, EpisodeNo: 1, Present: true, SourcePath: "/public/A #1?.mp4"},
			{FileID: 78, EpisodeNo: 2, Present: true, SourcePath: "/public/expired.mp4"},
			{FileID: 79, EpisodeNo: 3, Present: false, SourcePath: "/public/A #1?.mp4"},
			{FileID: 80, EpisodeNo: 4, Present: true, SourcePath: "/public/" + store.CloudPrivatePrefix + "fixture/file.mp4"},
		},
	}
	for _, tc := range []struct{ mode, address, origin string }{
		{"direct", source.downloads["/public/A #1?.mp4"].address, ""},
		{"prepare", "/media/library/77", server.URL},
		{"", "/media/library/77", ""},
	} {
		raw, err := adapter.playbackJSON(work, "episodes/1/playback", tc.mode)
		if err != nil {
			t.Fatal(err)
		}
		var response struct {
			Address string `json:"video_url"`
			Origin  string `json:"openlist_origin"`
		}
		if err := json.Unmarshal(raw, &response); err != nil || response.Address != tc.address || response.Origin != tc.origin {
			t.Fatalf("wrong playback response for mode %q", tc.mode)
		}
	}
	for _, action := range []string{"episodes/2/playback", "episodes/3/playback", "episodes/4/playback"} {
		if _, err := adapter.playbackJSON(work, action, "direct"); err == nil {
			t.Errorf("unexpected address for %s", action)
		}
	}
	work.Work.Visible = false
	if _, err := adapter.playbackJSON(work, "episodes/1/playback", "direct"); err == nil {
		t.Error("unexpected signed address for hidden work")
	}
}
