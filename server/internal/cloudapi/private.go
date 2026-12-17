package cloudapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/SheltonZhu/115driver/pkg/driver"
	"github.com/nathanxiangang-web/cilihub/server/internal/filmcatalog"
	"github.com/nathanxiangang-web/cilihub/server/internal/store"
)

const invalidPrivateRoot = "115 私人目录不可用，请联系管理员检查目录设置。"
const temporaryPrivateError = "暂时无法连接 115，请稍后刷新。"

// All users share the configured parent. Do not repeat an upstream probe on every UI poll.
type rootCheck struct {
	mu     sync.Mutex
	until  time.Time
	reason string
}

func (s *sdk) privateProblem(ctx context.Context) string {
	probe := &s.rootCheck
	probe.mu.Lock()
	defer probe.mu.Unlock()
	if time.Now().Before(probe.until) {
		return probe.reason
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req := s.client.Client.R().SetContext(ctx).ForceContentType("application/json;charset=UTF-8")
	page, err := driver.GetFiles(req, s.privateRoot, driver.WithLimit(1))
	if ctx.Err() == context.Canceled {
		return temporaryPrivateError
	}
	probe.until = time.Now().Add(2 * time.Minute)
	switch {
	case err != nil || page == nil:
		probe.until = time.Now().Add(30 * time.Second)
		probe.reason = temporaryPrivateError
	case string(page.CategoryID) != s.privateRoot || page.Offset != 0:
		// Invalid CIDs can yield HTTP 200 for the drive root. Never create folders there.
		probe.reason = invalidPrivateRoot
	default:
		probe.reason = ""
	}
	return probe.reason
}

func (s *Service) privateProblem(ctx context.Context) string {
	if !s.private || s.source == nil {
		return "此站点尚未启用私人云下载。"
	}
	return s.source.privateProblem(ctx)
}

var searchHash = regexp.MustCompile("^[0-9a-f]{40}$")

// Look up only the current user's hits, including tasks older than the latest page.
func (s *Service) matches(w http.ResponseWriter, r *http.Request, owner int64) {
	var input struct {
		Hashes []string `json:"hashes"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&input) != nil || len(input.Hashes) < 1 || len(input.Hashes) > 5 {
		fail(w, 400, "资源列表无效")
		return
	}
	for _, hash := range input.Hashes {
		if !searchHash.MatchString(hash) {
			fail(w, 400, "资源编号无效")
			return
		}
	}
	tasks, err := s.db.CloudMatches(owner, input.Hashes)
	if err != nil {
		fail(w, 503, "暂时无法读取下载进度")
		return
	}
	byHash := make(map[string]taskView, len(tasks))
	for _, t := range tasks {
		byHash[t.Hash] = view(t)
	}
	library, err := s.db.PlayableMagnets(input.Hashes)
	if err != nil {
		fail(w, 503, "暂时无法核对片库")
		return
	}
	for hash, file := range library {
		if len(byHash[hash].Files) > 0 || !eligibleCloudFile(file.Name, file.Size) {
			continue
		}
		byHash[hash] = libraryView(file)
	}
	problem := s.privateProblem(r.Context())
	write(w, 200, map[string]any{"matches": byHash, "enabled": problem == "", "unavailable_reason": problem})
}

func libraryView(file store.LibraryMatch) taskView {
	return taskView{Library: true, State: "ready", Title: file.Name, Files: []fileView{{
		Name: file.Name, Size: file.Size, WorkID: file.WorkID, Episode: file.EpisodeNo, URL: filmcatalog.MediaPrefix + strconv.FormatInt(file.FileID, 10),
	}}}
}

// This fast path does not wait for a crawler job or a 115 root probe.
func (s *Service) quickVideos(w http.ResponseWriter, r *http.Request, _ int64) {
	input, ok := readSearch(w, r)
	if !ok {
		return
	}
	files, err := s.db.QuickVideos(input.Query)
	if err != nil {
		fail(w, 503, "片库暂时不可用")
		return
	}
	videos := make([]taskView, 0, 4)
	for _, f := range files {
		if eligibleCloudFile(f.Name, f.Size) {
			videos = append(videos, libraryView(f))
		}
		if len(videos) == 4 {
			break
		}
	}
	write(w, 200, map[string]any{"videos": videos})
}

func filteredStates(filter string) ([]string, bool) {
	switch filter {
	case "", "all":
		return nil, true
	case "active":
		return []string{"queued", "submitting", "provider_queued", "downloading", "indexing", "publishing", "uncertain"}, true
	case "ready":
		return []string{"ready"}, true
	case "issue":
		return []string{"failed", "no_mp4"}, true
	default:
		return nil, false
	}
}

func (s *Service) clearHistory(w http.ResponseWriter, _ *http.Request, owner int64) {
	n, err := s.db.ClearCloudHistory(owner)
	if err != nil {
		fail(w, 503, "暂时无法清除记录，请稍后重试")
		return
	}
	write(w, 200, map[string]int64{"cleared": n})
}

// Keep the list page and its continuation marker in a single query.
func (s *Service) writePage(w http.ResponseWriter, r *http.Request, owner int64, tasks []store.CloudTask) {
	more := len(tasks) > 100
	if more {
		tasks = tasks[:100]
	}
	focus, _ := strconv.ParseInt(r.URL.Query().Get("focus"), 10, 64)
	views := make([]taskView, 0, len(tasks))
	for _, task := range tasks {
		views = append(views, view(task))
		if task.ID == focus {
			focus = 0
		}
	}
	problem := s.privateProblem(r.Context())
	count, err := s.db.CloudHistoryCount(owner)
	if err != nil {
		fail(w, 503, "暂时无法读取下载记录")
		return
	}
	response := map[string]any{"history_count": count, "tasks": views, "has_more": more, "enabled": problem == "", "unavailable_reason": problem, "search_enabled": s.magnets != nil}
	// An existing task returned on resubmission may be on an older page.
	if focus > 0 {
		if task, err := s.db.CloudTask(owner, focus); err == nil {
			if !task.HistoryHidden {
				response["focused"] = view(task)
			}
		} else if !errors.Is(err, store.ErrNotFound) {
			fail(w, 503, "暂时无法读取指定任务")
			return
		}
	}
	write(w, 200, response)
}
