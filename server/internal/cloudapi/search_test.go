package cloudapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nathanxiangang-web/cilihub/server/internal/store"
)

func TestMagSearchOwnerAndResults(t *testing.T) {
	const key = "synthetic-magcraw-api-key-for-testing"
	magnet := "magnet:?xt=urn:btih:" + strings.Repeat("a", 40)
	var posts atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+key {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.Method == "POST" && r.URL.Path == magJobs:
			posts.Add(1)
			var body struct{ Keywords []string }
			if json.NewDecoder(r.Body).Decode(&body) != nil || len(body.Keywords) != 1 || body.Keywords[0] != "测试影片" {
				w.WriteHeader(400)
				return
			}
			w.WriteHeader(202)
			fmt.Fprint(w, `{"job_id":"j123","state":"running"}`)
		case r.Method == "GET" && r.URL.Path == magJobs+"/j123/results":
			if r.URL.Query().Get("after") == "0" {
				fmt.Fprintf(w, `{"job_id":"j123","state":"running","items":[{"magnet":%q,"mp4_name":"promo.mp4","mp4_bytes":314572800},{"magnet":%q}]}`, magnet, magnet)
				return
			}
			fmt.Fprintf(w, `{"job_id":"j123","state":"done","items":[{"title":"测试影片","mp4_name":"测试-影_片.mp4","mp4_bytes":314572800,"magnet":%q},{"magnet":%q},{"magnet":"https://example.test"}]}`, magnet, magnet)
		default:
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()
	keyFile := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(keyFile, []byte(key), 0o600); err != nil {
		t.Fatal(err)
	}
	search, err := newMagSearch(upstream.URL, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	s := Service{magnets: search}
	mux := http.NewServeMux()
	s.register(mux, func(r *http.Request) (int64, error) {
		if value := r.Header.Get("Test-Owner"); value != "" {
			return strconv.ParseInt(value, 10, 64)
		}
		return 0, store.ErrNotFound
	})
	call := func(method, path, body, owner string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Test-Owner", owner)
		out := httptest.NewRecorder()
		mux.ServeHTTP(out, req)
		if out.Code != want {
			t.Fatalf("%s %s: %d != %d (%s)", method, path, out.Code, want, out.Body)
		}
		return out
	}
	path := privatePath + "/search"
	body := `{"query":"测试影片"}`
	call("POST", path, body, "", 401)
	created := call("POST", path, body, "10", 202)
	var handle struct{ Key string }
	if err := json.Unmarshal(created.Body.Bytes(), &handle); err != nil || handle.Key == "" || handle.Key == "j123" {
		t.Fatal("invalid search handle")
	}
	again := call("POST", path, body, "10", 202)
	if !strings.Contains(again.Body.String(), handle.Key) || posts.Load() != 1 {
		t.Fatal("duplicate in-flight search")
	}
	call("GET", path+"/"+handle.Key, "", "11", 404)
	call("GET", path+"/"+handle.Key+"?after=6", "", "10", 400)
	partial := call("GET", path+"/"+handle.Key+"?after=0", "", "10", 200)
	if !strings.Contains(partial.Body.String(), `"cursor":2`) || strings.Contains(partial.Body.String(), "mp4_") || !strings.Contains(partial.Body.String(), `"state":"running"`) {
		t.Fatal(partial.Body.String())
	}
	results := call("GET", path+"/"+handle.Key+"?after=2", "", "10", 200)
	if !strings.Contains(results.Body.String(), `"mp4_bytes":314572800`) || !strings.Contains(results.Body.String(), `"name_match":true`) || strings.Contains(results.Body.String(), "测试-影_片.mp4") {
		t.Fatal("bad metadata", results.Body.String())
	}
	var data magResponse
	if err := json.Unmarshal(results.Body.Bytes(), &data); err != nil || data.State != "done" || len(data.Items) != 1 || data.Items[0].Title != "测试影片" {
		t.Fatalf("incorrect normalized results: %s", results.Body)
	}
	cached := call("POST", path, body, "10", 202)
	if !strings.Contains(cached.Body.String(), `"cached":true`) || !strings.Contains(cached.Body.String(), magnet) || posts.Load() != 1 {
		t.Fatal("cache missed")
	}
	call("POST", path, body, "11", 202)
	if posts.Load() != 2 {
		t.Fatal("shared between accounts")
	}
	call("POST", path, `{"query":"测试影片","refresh":true}`, "10", 202)
	if posts.Load() != 3 {
		t.Fatal("refresh did not reach upstream")
	}
}

func TestSearchLifetimeAndLimits(t *testing.T) {
	m := &magSearch{jobs: map[string]searchJob{}}
	now := time.Now()
	first, _, _ := m.reserve(1, searchRequest{Query: "Nova    3"}, now)
	if key, _, created := m.reserve(1, searchRequest{Query: "nova 3"}, now); created || first != key {
		t.Fatal("normalization failed")
	}
	if _, _, created := m.reserve(1, searchRequest{Query: "nova 3"}, now.Add(searchLifetime)); !created {
		t.Fatal("expired response served")
	}
	for i := 0; i < 200; i++ {
		m.reserve(1, searchRequest{Query: strconv.Itoa(i)}, now)
	}
	if len(m.jobs) != 128 {
		t.Fatal("job bound", len(m.jobs))
	}
}

func TestMatchMP4Names(t *testing.T) {
	for _, tc := range []struct {
		query, name string
		want        bool
	}{
		{"ab 123", "AB-123_4k.MP4", true},
		{"AB-123", "sample.mp4", false},
		{"---", "anything.mp4", false},
		{"mp4", "anything.mp4", false},
		{"demo", "demo.mkv", false},
	} {
		if matchesVideoName(tc.name, tc.query) != tc.want {
			t.Error(tc)
		}
	}
}
