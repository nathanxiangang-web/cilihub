package cloudapi

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/SheltonZhu/115driver/pkg/driver"
	"github.com/nathanxiangang-web/cilihub/server/internal/store"
)

func TestRecycleOnlyEmptyDeliveredOutput(t *testing.T) {
	for _, tc := range []struct {
		kind   string
		remove bool
	}{
		{"empty", true}, {"leftovers", false}, {"missing count", false}, {"missing data", false}, {"wrong parent", false},
		{"pending", false}, {"private", false}, {"wrong file", false}, {"root", false}, {"inbox", false}, {"wrong cid", false},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			deleted := 0
			task := store.CloudTask{State: "ready", SharedFolder: true, Folder: "101", OutputID: "102", Files: []store.CloudFile{
				{ID: "201", Name: "Film.mp4", Size: minCloudFileBytes, PickCode: "move"},
			}}
			switch tc.kind {
			case "pending":
				task.State = "publishing"
			case "private":
				task.Owner = 12
			case "wrong file":
				task.Files[0].Name = "other.mp4"
			case "root":
				task.OutputID = "500"
			case "inbox":
				task.OutputID = "101"
			}
			transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.Method == http.MethodPost {
					if r.URL.Path != "/rb/delete" || r.ParseForm() != nil || r.Form.Get("fid[0]") != "102" || len(r.PostForm) != 1 {
						t.Fatal("invalid deletion")
					}
					deleted++
					return jsonReply(r, `{"state":true}`), nil
				}
				switch r.URL.Query().Get("cid") {
				case "500":
					return jsonReply(r, fmt.Sprintf(`{"state":true,"cid":"500","count":2,"data":[{"cid":"101","pid":"500","n":"%s"},{"fid":"201","cid":"500","n":"Film.mp4","pc":"move","s":%d}]}`, collectorInbox, minCloudFileBytes)), nil
				case "102":
					pid, cid, count, data := "101", "102", `,"count":0`, `,"data":[]`
					switch tc.kind {
					case "leftovers":
						count, data = `,"count":1`, `,"data":[{"n":"notes"}]`
					case "missing count":
						count = ""
					case "missing data":
						data = ""
					case "wrong parent":
						pid = "104"
					case "wrong cid":
						cid = "0"
					}
					return jsonReply(r, fmt.Sprintf(`{"state":true,"cid":"%s","path":[{"cid":500},{"cid":"%s","name":"%s"},{"cid":"102"}]%s%s}`, cid, pid, collectorInbox, count, data)), nil
				default:
					t.Fatal("unexpected lookup")
				}
				return nil, nil
			})
			s := &sdk{client: driver.New(driver.WithClient(&http.Client{Transport: transport})), collectorRoot: "500"}
			err := s.cleanOutput(context.Background(), task)
			if (deleted == 1) != tc.remove || deleted > 1 || (tc.remove && err != nil) {
				t.Fatalf("deletes %d, err %v", deleted, err)
			}
		})
	}
}

func TestCollectorChecksLiveAndIndexedNames(t *testing.T) {
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet {
			t.Fatal("should skip before write")
		}
		return jsonReply(r, fmt.Sprintf(`{"state":true,"cid":"500","count":2,"data":[{"cid":"101","pid":"500","n":"%s"},{"fid":"201","cid":"500","n":"F i lm.mp4","pc":"move","s":%d}]}`, collectorInbox, minCloudFileBytes)), nil
	})
	s := &sdk{client: driver.New(driver.WithClient(&http.Client{Transport: transport})), collectorRoot: "500",
		libraryNames: func() (map[string]bool, error) { return map[string]bool{"indexed.mp4": true}, nil },
	}
	for _, name := range []string{"film.mp4", "indexed.mp4"} {
		if _, err := s.folder(context.Background(), store.CloudTask{SharedFolder: true, CollectorName: name}); err != errDuplicateName {
			t.Fatal(name, err)
		}
	}
}
