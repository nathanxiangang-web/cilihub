package cloudapi

import (
	"context"
	"strings"
	"time"

	"github.com/SheltonZhu/115driver/pkg/driver"
)

// sdk.mu protects the snapshot and its retry deadline. A nil index means
// there is no complete list, so a missing hash cannot authorize a new POST.
type offlineSnapshot struct {
	byHash map[string][]*driver.OfflineTask
	next   time.Time
	delay  time.Duration
}

func (s *sdk) refreshOffline(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if time.Now().Before(s.offline.next) {
		if s.offline.byHash == nil {
			return errProvider
		}
		return nil
	}

	index := make(map[string][]*driver.OfflineTask)
	for page := int64(1); page <= 1000; page++ {
		if page > 1 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
			}
		}
		result, err := s.client.ListOfflineTask(page)
		if err != nil || (result.Page != 0 && result.Page != page) ||
			(result.Count > 0 && len(result.Tasks) == 0) {
			break
		}
		for _, task := range result.Tasks {
			if task != nil && task.InfoHash != "" {
				key := strings.ToLower(task.InfoHash)
				index[key] = append(index[key], task)
			}
		}
		if page >= result.PageCount {
			s.offline = offlineSnapshot{byHash: index, next: time.Now().Add(30 * time.Second)}
			return nil
		}
	}
	// Discard partial responses and back off across all jobs, including
	// queued ones. Provider errors can contain sensitive response bodies.
	delay := min(15*time.Minute, max(2*time.Minute, 2*s.offline.delay))
	s.offline = offlineSnapshot{delay: delay, next: time.Now().Add(delay)}
	if s.logger != nil {
		s.logger.Printf("115 离线列表读取失败，%s 后重试", delay)
	}
	return errProvider
}
