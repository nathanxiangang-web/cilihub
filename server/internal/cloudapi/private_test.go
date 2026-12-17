package cloudapi

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/SheltonZhu/115driver/pkg/driver"
)

func TestPrivateDirectoryProbe(t *testing.T) {
	var calls int
	result := `{"state":true,"cid":"0","count":0,"data":[]}`
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.URL.Query().Get("cid") != "502" || r.URL.Query().Get("limit") != "1" {
			t.Fatal("unexpected private probe")
		}
		return jsonReply(r, result), nil
	})
	sdk := &sdk{client: driver.New(driver.WithClient(&http.Client{Transport: transport})), privateRoot: "502"}
	s := &Service{private: true, source: sdk}
	for i := 0; i < 3; i++ {
		if problem := s.privateProblem(context.Background()); problem != invalidPrivateRoot {
			t.Fatalf("accepted fallback: %q", problem)
		}
	}
	if calls != 1 {
		t.Fatal("directory probe was not cached", calls)
	}
	sdk.rootCheck.until = time.Time{}
	result = `{"state":true,"cid":"502","count":0,"data":[]}`
	if problem := s.privateProblem(context.Background()); problem != "" || calls != 2 {
		t.Fatalf("did not recover: %q", problem)
	}
}
