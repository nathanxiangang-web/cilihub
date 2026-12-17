package commands

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCatalogPlayDirectAddressIsNotCachedOrFallenBack(t *testing.T) {
	for _, mode := range []string{"direct", "prepare", ""} {
		hits := 0
		r := &router{routes: routes(), deps: Deps{CatalogEdge: func(_ context.Context, method, path string) ([]byte, error) {
			hits++
			want := "/api/videos/42/episodes/1/playback"
			if mode != "" {
				want += "?openlist=" + mode
			}
			if method != "POST" || path != want {
				t.Errorf("unexpected target %s %s", method, path)
			}
			if mode == "direct" {
				return nil, errors.New("address not ready")
			}
			return []byte("{\"video_url\":\"/media/library/12\"}"), nil
		}}}
		req := httptest.NewRequest(http.MethodPost, "/rpc/api_play", strings.NewReader("{\"id\":42,\"ep\":1,\"openlist\":\""+mode+"\"}"))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != 200 || hits != 1 {
			t.Fatalf("mode %s: status = %d, hits = %d", mode, w.Code, hits)
		}
		if mode != "" && w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("mode %s: play response may be cached", mode)
		}
		if mode == "direct" && !strings.Contains(w.Body.String(), "address not ready") {
			t.Error("address failure was not reported")
		}
	}
}
