// Package cloudapi owns private download jobs and the authenticated collector intake.
package cloudapi

import (
	"context"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"log"
	"net/url"
	"strings"
	"time"

	"github.com/nathanxiangang-web/cilihub/server/internal/store"
)

type taskStore interface {
	CollectorNames() (map[string]bool, error)
	ReservePublication(store.CloudTask) (bool, error)
	QueueCloud(int64, string, string, string, string, string) (store.CloudTask, bool, error)
	CloudTask(int64, int64) (store.CloudTask, error)
	QuickVideos(string) ([]store.LibraryMatch, error)
	PlayableMagnets([]string) (map[string]store.LibraryMatch, error)
	CloudMatches(int64, []string) ([]store.CloudTask, error)
	CloudHistoryCount(int64) (int64, error)
	ClearCloudHistory(int64) (int64, error)
	CloudTasks(int64, int64, []string) ([]store.CloudTask, error)
	PendingCloud(collectorEnabled, privateEnabled bool) ([]store.CloudTask, error)
	UpdateCloud(store.CloudTask, string, string) (bool, error)
}

type remoteTask struct {
	state, outputID string
	percent         *float64
	rate, peers     *int64
}
type provider interface {
	privateProblem(context.Context) string
	folder(context.Context, store.CloudTask) (string, error)
	find(context.Context, string, string) (*remoteTask, bool, error)
	submit(context.Context, string, string) error
	files(context.Context, string, string) ([]store.CloudFile, error)
	cleanOutput(context.Context, store.CloudTask) error
	publish(context.Context, store.CloudTask) ([]store.CloudFile, error)
	link(context.Context, string, string, store.CloudFile, string) (string, error)
}

type Service struct {
	db           taskStore
	source       provider
	magnets      *magSearch
	private      bool
	collectorKey []byte
	logger       *log.Logger
}

func normalizeMagnet(value string) (string, string, error) {
	value = strings.TrimSpace(value)
	u, err := url.Parse(value)
	bad := errors.New("请输入包含有效 BTIH 的磁力链接")
	if err != nil || len(value) > 8192 || u.Scheme != "magnet" || u.Opaque != "" || u.Host != "" || u.Path != "" || u.Fragment != "" {
		return "", "", bad
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return "", "", bad
	}
	var hash string
	for _, xt := range query["xt"] {
		if !strings.HasPrefix(strings.ToLower(xt), "urn:btih:") {
			continue
		}
		raw := xt[len("urn:btih:"):]
		var decoded []byte
		switch len(raw) {
		case 40:
			decoded, err = hex.DecodeString(raw)
		case 32:
			decoded, err = base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(raw))
		default:
			return "", "", bad
		}
		if err != nil || len(decoded) != 20 {
			return "", "", bad
		}
		canonical := hex.EncodeToString(decoded)
		if hash != "" && hash != canonical {
			return "", "", bad
		}
		hash = canonical
	}
	if hash == "" {
		return "", "", bad
	}
	return value, hash, nil
}

func (s *Service) Run(ctx context.Context) {
	if s.source == nil {
		return
	}
	for {
		s.tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
	}
}

func (s *Service) tick(ctx context.Context) {
	tasks, err := s.db.PendingCloud(len(s.collectorKey) > 0, s.private)
	if err != nil {
		s.logger.Print("云下载读取队列失败")
		return
	}
	for _, task := range tasks {
		if ctx.Err() != nil {
			return
		}
		if task.Owner == 0 && len(s.collectorKey) == 0 || task.Owner > 0 && !s.private {
			continue
		}
		s.advance(ctx, task)
	}
}

func (s *Service) update(task store.CloudTask, next, message string) bool {
	updated, err := s.db.UpdateCloud(task, next, message)
	if err != nil {
		s.logger.Printf("记录云下载任务 %d 状态失败", task.ID)
	}
	return err == nil && updated
}

func (s *Service) advance(ctx context.Context, task store.CloudTask) {
	if task.Owner == 0 {
		end, open := store.CollectorDeadline(time.Now())
		if !open {
			return
		}
		var stop context.CancelFunc
		ctx, stop = context.WithDeadline(ctx, end)
		defer stop()
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	if task.State == "queued" {
		if task.Owner > 0 && s.privateProblem(ctx) != "" {
			s.update(task, "queued", "私人目录待恢复")
			return
		}
		folder, err := s.source.folder(ctx, task)
		if errors.Is(err, errDuplicateName) {
			s.update(task, "no_mp4", "已有同名视频，已跳过下载")
			return
		}
		if err != nil {
			s.update(task, "queued", "等待 115 创建下载目录")
			return
		}
		task.Folder = folder
		found, foreign, err := s.source.find(ctx, task.Hash, folder)
		if err != nil {
			s.update(task, "queued", "等待 115 任务查询恢复")
			return
		}
		if found != nil {
			s.applyRemote(ctx, task, found)
			return
		}
		if foreign {
			s.update(task, "failed", "115 已有相同任务，下载目录与本任务不符")
			return
		}
		// The persisted phase fences the POST across timeouts and restarts.
		if !s.update(task, "submitting", "正在提交给 115") {
			return
		}
		task.State = "submitting"
		if err = s.source.submit(ctx, task.Magnet, folder); err != nil {
			s.update(task, "uncertain", "提交结果待核对，系统会继续检查 115 任务")
			return
		}
		s.update(task, "provider_queued", "已提交至 115，等待开始下载")
		return
	}
	if task.State == "publishing" {
		s.publish(ctx, task)
		return
	}
	if task.State == "indexing" && (!task.SharedFolder || task.OutputID != "") {
		s.index(ctx, task)
		return
	}
	task.Rate, task.Peers = nil, nil
	remote, _, err := s.source.find(ctx, task.Hash, task.Folder)
	if err != nil {
		s.update(task, task.State, "115 状态暂时无法读取，稍后刷新")
		return
	}
	if remote == nil {
		s.update(task, "uncertain", "等待核对与当前下载目录匹配的 115 任务")
		return
	}
	s.applyRemote(ctx, task, remote)
}

func (s *Service) applyRemote(ctx context.Context, task store.CloudTask, remote *remoteTask) {
	task.Progress = remote.percent
	task.Rate, task.Peers = remote.rate, remote.peers
	switch remote.state {
	case "done":
		if task.SharedFolder {
			if !idPattern.MatchString(remote.outputID) || remote.outputID == task.Folder {
				s.update(task, "indexing", "115 已完成，等待返回本任务的文件编号")
				return
			}
			task.OutputID = remote.outputID
		}
		if s.update(task, "indexing", "115 下载完成，正在读取 MP4") {
			task.State = "indexing"
			s.index(ctx, task)
		}
	case "failed":
		s.update(task, "failed", "115 下载失败")
	case "downloading":
		s.update(task, "downloading", "115 下载中")
	case "provider_queued":
		s.update(task, "provider_queued", "等待 115 开始下载")
	default:
		s.update(task, "uncertain", "115 返回未知状态，等待下一次核对")
	}
}

func (s *Service) index(ctx context.Context, task store.CloudTask) {
	files, err := s.source.files(ctx, task.Folder, task.OutputID)
	if err != nil {
		if errors.Is(err, errOutputPending) {
			s.update(task, "indexing", "115 已完成，目标目录暂未出现本任务文件")
			return
		}
		s.update(task, "indexing", "暂时无法读取下载结果，稍后刷新")
		return
	}
	task.Files = []store.CloudFile{}
	for _, file := range files {
		if eligibleCloudFile(file.Name, file.Size) {
			task.Files = append(task.Files, file)
		}
	}
	if len(task.Files) == 0 {
		s.update(task, "no_mp4", "下载完成，未找到符合条件的 MP4")
		return
	}
	if task.SharedFolder && task.Owner == 0 {
		// Save the selected files before moving any of them so recovery can resume the same list.
		if s.update(task, "publishing", "正在整理合格的 MP4") {
			task.State = "publishing"
			s.publish(ctx, task)
		}
		return
	}
	s.update(task, "ready", "下载完成")
}

func (s *Service) publish(ctx context.Context, task store.CloudTask) {
	ok, err := s.db.ReservePublication(task)
	if err != nil {
		s.logger.Printf("任务 %d 无法核对每日入库限额", task.ID)
		return
	}
	if !ok || ctx.Err() != nil {
		return
	}
	files, err := s.source.publish(ctx, task)
	if err != nil {
		s.update(task, "publishing", "整理暂未完成，稍后继续")
		return
	}
	task.Files = files
	if len(files) == 0 {
		s.update(task, "no_mp4", "合格的 MP4 在目标目录已有同名文件")
		return
	}
	if s.update(task, "ready", "下载完成") {
		task.State = "ready"
		if err := s.source.cleanOutput(ctx, task); err != nil {
			s.logger.Printf("任务 %d 已入库，暂存目录清理未完成", task.ID)
		}
	}
}
