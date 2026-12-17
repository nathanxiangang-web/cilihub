package filmcatalog

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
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
