package store

import (
	"database/sql"
	"path"
	"strings"
	"time"
)

const collectorDailyLimit = 25

var beijing = time.FixedZone("Asia/Shanghai", 8*60*60)

func collectorWindow(now time.Time) (time.Time, bool) {
	local := now.In(beijing)
	start := time.Date(local.Year(), local.Month(), local.Day(), 3, 0, 0, 0, beijing)
	return start, local.Hour() == 3
}

// CollectorDeadline also bounds work already selected by a poll near 04:00.
func CollectorDeadline(now time.Time) (time.Time, bool) {
	start, open := collectorWindow(now)
	return start.Add(time.Hour), open
}

func CollectorName(name string) string {
	name = strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))
	if name == "" {
		return ""
	}
	return strings.ToLower(strings.Join(strings.Fields(path.Base(name)), ""))
}

func (s *Store) CollectorNames() (map[string]bool, error) {
	rows, err := s.db.Query(`SELECT file_name FROM work_files WHERE present`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names[CollectorName(name)] = true
	}
	return names, rows.Err()
}

// A queued task reserves a slot immediately before the POST. A publication
// carried from an earlier window must also fit today's budget. Rechecking
// under a transaction lock keeps the limit across concurrent workers/restarts.
func (s *Store) reserveCollector(task CloudTask, now func() time.Time) (bool, error) {
	var reserved bool
	err := s.inTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtext('cilihub.collector.daily'))`); err != nil {
			return err
		}
		at := now()
		start, open := collectorWindow(at)
		if !open {
			return nil
		}
		var result sql.Result
		var err error
		if task.State == "publishing" {
			result, err = tx.Exec(`UPDATE cloud_tasks SET collector_started_at=CASE
              WHEN collector_started_at >= $2 THEN collector_started_at ELSE $3 END
              WHERE id=$1 AND owner_id=0 AND state='publishing' AND (collector_started_at >= $2 OR
              (SELECT count(*) FROM cloud_tasks WHERE owner_id=0 AND collector_started_at >= $2) < $4)`,
				task.ID, start, at, collectorDailyLimit)
		} else if task.State == "queued" {
			result, err = tx.Exec(`UPDATE cloud_tasks SET state='submitting', folder_id=$2, message='正在提交给 115',
              updated_at=$3, collector_started_at=$3 WHERE id=$1 AND owner_id=0 AND state='queued'
              AND collector_started_at IS NULL AND (SELECT count(*) FROM cloud_tasks WHERE owner_id=0
              AND collector_started_at >= $4) < $5`, task.ID, task.Folder, at, start, collectorDailyLimit)
		} else {
			return nil
		}
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		reserved = n == 1
		return err
	})
	return reserved, err
}

func (s *Store) ReservePublication(task CloudTask) (bool, error) {
	if task.State != "publishing" || task.Owner != 0 || !task.SharedFolder {
		return false, nil
	}
	return s.reserveCollector(task, time.Now)
}
