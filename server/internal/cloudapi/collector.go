package cloudapi

import (
	"context"
	"encoding/json"

	"github.com/SheltonZhu/115driver/pkg/driver"
	"github.com/nathanxiangang-web/cilihub/server/internal/store"
)

func (s *sdk) destinationNames(entries []driver.File) (map[string]bool, error) {
	names := make(map[string]bool, len(entries))
	if s.libraryNames != nil {
		indexed, err := s.libraryNames()
		if err != nil {
			return nil, err
		}
		for name := range indexed {
			names[name] = true
		}
	}
	for _, f := range entries {
		names[store.CollectorName(f.Name)] = true
	}
	return names, nil
}

// Only a committed, delivered task can recycle its own empty child directory.
// Require explicit count, empty data and exact ancestry in the final response.
// Never recurse or delete residual files, shared inboxes or private folders.
func (s *sdk) cleanOutput(ctx context.Context, task store.CloudTask) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if task.Owner != 0 || task.State != "ready" || !task.SharedFolder || len(task.Files) == 0 ||
		!idPattern.MatchString(task.Folder) || !idPattern.MatchString(task.OutputID) ||
		task.Folder == s.collectorRoot || task.OutputID == s.collectorRoot || task.OutputID == task.Folder {
		return errProvider
	}
	for _, f := range task.Files {
		if task.OutputID == f.ID {
			return nil
		} // Single-file output has already moved.
	}
	root, err := s.children(ctx, s.collectorRoot)
	if err != nil {
		return err
	}
	entries := make(map[string]driver.File, len(root))
	for _, f := range root {
		entries[f.FileID] = f
	}
	parent := entries[task.Folder]
	if !parent.IsDirectory || parent.Name != collectorInbox {
		return errProvider
	}
	for _, f := range task.Files {
		dst := entries[f.ID]
		if dst.IsDirectory || !sameCloudFile(cloudFile(dst), f) {
			return errProvider
		}
	}

	var page struct {
		driver.BasicResp
		CID   driver.IntString  `json:"cid"`
		Count *int              `json:"count"`
		Data  []json.RawMessage `json:"data"`
		Path  []struct {
			CID  driver.IntString `json:"cid"`
			Name string           `json:"name"`
		} `json:"path"`
	}
	req := s.client.NewRequest().SetContext(ctx).ForceContentType("application/json;charset=UTF-8").
		SetQueryParams(map[string]string{"aid": "1", "cid": task.OutputID, "show_dir": "1", "offset": "0", "limit": "2", "record_open_time": "0", "format": "json", "fc_mix": "0", "snap": "0", "natsort": "0", "o": "user_ptime", "asc": "1"}).SetResult(&page)
	resp, err := req.Get(driver.ApiFileList)
	if driver.CheckErr(err, &page, resp) != nil || string(page.CID) != task.OutputID || page.Count == nil || page.Data == nil || len(page.Path) < 3 {
		return errProvider
	}
	chain := page.Path[len(page.Path)-3:]
	if string(chain[0].CID) != s.collectorRoot || string(chain[1].CID) != task.Folder || chain[1].Name != collectorInbox || string(chain[2].CID) != task.OutputID {
		return errProvider
	}
	if *page.Count != 0 || len(page.Data) != 0 {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := s.client.Delete(task.OutputID); err != nil {
		return errProvider
	}
	if s.logger != nil {
		s.logger.Printf("已回收空目录，任务 %d，目录 %s", task.ID, task.OutputID)
	}
	return nil
}
