package cloudapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const magJobs = "/api/v1/jobs"
const searchLifetime = 15 * time.Minute

var magJobID = regexp.MustCompile(`^j[0-9]{1,20}$`)

type magSearch struct {
	origin, key string
	client      *http.Client
	mu          sync.Mutex
	jobs        map[string]searchJob
}

type searchJob struct {
	query    string
	items    []magResult
	owner    int64
	upstream string
	until    time.Time
}

type magResponse struct {
	Job   string      `json:"job_id"`
	State string      `json:"state"`
	Items []magResult `json:"items"`
}

type magResult struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Filename  string `json:"filename"`
	Magnet    string `json:"magnet"`
	Size      string `json:"size"`
	ListSize  string `json:"list_size,omitempty"`
	MP4Name   string `json:"mp4_name,omitempty"`
	MP4Bytes  int64  `json:"mp4_bytes,omitempty"`
	NameMatch bool   `json:"name_match,omitempty"`
}

func newMagSearch(origin, keyFile string) (*magSearch, error) {
	origin = strings.TrimSpace(origin)
	if origin == "" {
		return nil, nil
	}
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("磁力搜索服务须使用 HTTP(S) 源地址")
	}
	raw, err := os.ReadFile(keyFile)
	key := strings.TrimSpace(string(raw))
	if err != nil || len(key) < 32 || strings.ContainsFunc(key, unicode.IsSpace) {
		return nil, errors.New("磁力搜索服务的接口令牌无效")
	}
	return &magSearch{origin: strings.TrimRight(origin, "/"), key: key, jobs: make(map[string]searchJob),
		client: &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

type searchRequest struct {
	Query   string `json:"query"`
	Refresh bool   `json:"refresh"`
}

func readSearch(w http.ResponseWriter, r *http.Request) (searchRequest, bool) {
	var input searchRequest
	content, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || content != "application/json" {
		fail(w, 415, "请求须使用 JSON")
		return input, false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
		fail(w, 400, "搜索参数无效")
		return input, false
	}
	input.Query = strings.TrimSpace(input.Query)
	if input.Query == "" || utf8.RuneCountInString(input.Query) > 80 || strings.ContainsFunc(input.Query, unicode.IsControl) {
		fail(w, 400, "请输入 1 到 80 个字符的关键词")
		return input, false
	}
	return input, true
}

// Reserve a handle before the POST. Two tabs can join an in-flight search
// without racing to start two crawler jobs. Never share searches across users.
func (m *magSearch) reserve(owner int64, input searchRequest, now time.Time) (string, searchJob, bool) {
	q := strings.ToLower(strings.Join(strings.Fields(input.Query), " "))
	m.mu.Lock()
	defer m.mu.Unlock()
	var oldest string
	for key, job := range m.jobs {
		if !now.Before(job.until) {
			delete(m.jobs, key)
			continue
		}
		if job.owner == owner && job.query == q {
			if !input.Refresh || job.items == nil {
				return key, job, false
			}
			delete(m.jobs, key)
			continue
		}
		if job.items != nil && (oldest == "" || job.until.Before(m.jobs[oldest].until)) {
			oldest = key
		}
	}
	if len(m.jobs) >= 128 {
		if oldest == "" {
			return "", searchJob{}, false
		}
		delete(m.jobs, oldest)
	}
	key := rand.Text()
	job := searchJob{owner: owner, query: q, until: now.Add(searchLifetime)}
	m.jobs[key] = job
	return key, job, true
}

func (s *Service) startSearch(w http.ResponseWriter, r *http.Request, owner int64) {
	m := s.magnets
	if m == nil {
		fail(w, 503, "磁力搜索暂未配置")
		return
	}
	input, ok := readSearch(w, r)
	if !ok {
		return
	}
	key, job, fresh := m.reserve(owner, input, time.Now())
	if key == "" {
		searchFailure(w, 429)
		return
	}
	if fresh {
		body, _ := json.Marshal(map[string]any{"keywords": []string{input.Query}, "limit": 5, "detail": true})
		out, status, err := m.call(r.Context(), http.MethodPost, magJobs, bytes.NewReader(body))
		m.mu.Lock()
		if err != nil || status != http.StatusAccepted || !magJobID.MatchString(out.Job) {
			delete(m.jobs, key)
			m.mu.Unlock()
			searchFailure(w, status)
			return
		}
		job.upstream = out.Job
		m.jobs[key] = job
		m.mu.Unlock()
	}
	if job.items != nil {
		write(w, 202, map[string]any{"key": key, "state": "done", "items": job.items, "cached": true})
		return
	}
	write(w, 202, map[string]string{"key": key, "state": "running"})
}

func (s *Service) searchStatus(w http.ResponseWriter, r *http.Request, owner int64) {
	m := s.magnets
	if m == nil {
		fail(w, 503, "磁力搜索暂未配置")
		return
	}
	m.mu.Lock()
	job, exists := m.jobs[r.PathValue("key")]
	m.mu.Unlock()
	if !exists || job.owner != owner || !time.Now().Before(job.until) {
		fail(w, 404, "搜索已过期，请重新搜索")
		return
	}
	if job.items != nil {
		write(w, 200, map[string]any{"state": "done", "items": job.items, "cached": true})
		return
	}
	if job.upstream == "" {
		write(w, 200, map[string]any{"state": "running", "items": []magResult{}})
		return
	}
	path := magJobs + "/" + job.upstream + "/results"
	if raw := r.URL.Query().Get("after"); raw != "" {
		cursor, err := strconv.Atoi(raw)
		if err != nil || cursor < 0 || cursor > 5 {
			fail(w, 400, "搜索位置无效")
			return
		}
		path += "?after=" + strconv.Itoa(cursor)
	}
	out, status, err := m.call(r.Context(), http.MethodGet, path, nil)
	if err != nil || status != http.StatusOK || out.Job != job.upstream {
		if status == http.StatusNotFound {
			m.mu.Lock()
			delete(m.jobs, r.PathValue("key"))
			m.mu.Unlock()
		}
		searchFailure(w, status)
		return
	}
	items := make([]magResult, 0, len(out.Items))
	seen := make(map[string]bool)
	for _, item := range out.Items {
		magnet, id, err := normalizeMagnet(item.Magnet)
		if err != nil || seen[id] {
			continue
		}
		seen[id] = true
		item.ID = id
		item.Magnet = magnet
		item.Title = validResultTitle(item.Title)
		item.Filename = validResultTitle(item.Filename)
		if item.Title == "" {
			item.Title = item.Filename
		}
		if item.Title == "" {
			item.Title = "磁力资源 " + id[:8]
		}
		if item.Size == "" {
			item.Size = item.ListSize
		}
		item.ListSize = ""
		// Never infer the size of a video from the total size of a torrent.
		if !eligibleCloudFile(validResultTitle(item.MP4Name), item.MP4Bytes) || item.MP4Bytes > 1<<50 {
			item.MP4Bytes = 0
		}
		item.NameMatch = item.MP4Bytes > 0 && matchesVideoName(item.MP4Name, job.query)
		item.MP4Name = ""
		items = append(items, item)
		if len(items) == 5 {
			break
		}
	}
	if out.State != "running" {
		key := r.PathValue("key")
		m.mu.Lock()
		if current, ok := m.jobs[key]; ok && current.items == nil {
			if out.State == "done" {
				current.items = items
				if len(items) == 0 {
					current.until = time.Now().Add(45 * time.Second)
				}
				m.jobs[key] = current
			} else {
				delete(m.jobs, key)
			}
		}
		m.mu.Unlock()
	}
	// The upstream cursor includes invalid and duplicate magnets removed above.
	write(w, 200, map[string]any{"state": out.State, "items": items, "cursor": len(out.Items)})
}

var filenameSeparators = strings.NewReplacer(" ", "", "-", "", ".", "", "_", "")

func matchesVideoName(name, query string) bool {
	q := filenameSeparators.Replace(strings.ToLower(query))
	if q == "" || !strings.HasSuffix(strings.ToLower(name), ".mp4") {
		return false
	}
	stem := filenameSeparators.Replace(strings.ToLower(name[:len(name)-4]))
	return strings.Contains(stem, q)
}

func validResultTitle(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > 1024 || strings.ContainsRune(value, 0) {
		return ""
	}
	return value
}

func searchFailure(w http.ResponseWriter, status int) {
	switch status {
	case 404:
		fail(w, 404, "搜索已过期，请重新搜索")
	case 409:
		fail(w, 409, "已有磁力搜索正在运行，请稍后再试")
	case 429:
		fail(w, 429, "搜索请求过多，请稍后再试")
	default:
		fail(w, 502, "磁力搜索服务暂时不可用")
	}
}

func (s *magSearch) call(ctx context.Context, method, path string, body io.Reader) (magResponse, int, error) {
	var out magResponse
	req, err := http.NewRequestWithContext(ctx, method, s.origin+path, body)
	if err != nil {
		return out, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+s.key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return out, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusAccepted {
		return out, resp.StatusCode, nil
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(&out)
	return out, resp.StatusCode, err
}
