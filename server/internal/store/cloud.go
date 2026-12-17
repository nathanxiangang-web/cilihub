package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const CloudPrivatePrefix = "cilihub-private-user-"
const CloudCollectorPrefix = "cilihub-collected-"

func IsCloudPrivatePath(path string) bool {
	return cloudPathHasPrefix(path, CloudPrivatePrefix)
}

func IsCloudCollectorPath(path string) bool {
	return cloudPathHasPrefix(path, CloudCollectorPrefix)
}

func cloudPathHasPrefix(path, prefix string) bool {
	for _, name := range strings.Split(path, "/") {
		if strings.HasPrefix(strings.ToLower(name), prefix) {
			return true
		}
	}
	return false
}

type CloudFile struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	PickCode string `json:"pick_code"`
}

type CloudTask struct {
	ID, Owner                                                  int64
	Hash, Magnet, Identity, Title, Key, Folder, State, Message string
	SharedFolder                                               bool
	OutputID                                                   string
	CollectorName                                              string
	Progress                                                   *float64
	Files                                                      []CloudFile
	Rate, Peers                                                *int64
	IdleSeconds                                                int64
	HistoryHidden                                              bool
}

var cloudSchema = []string{
	`CREATE TABLE IF NOT EXISTS cloud_tasks (
 id BIGSERIAL PRIMARY KEY, owner_id BIGINT NOT NULL CHECK (owner_id >= 0),
 info_hash TEXT NOT NULL, magnet TEXT NOT NULL, identity TEXT NOT NULL DEFAULT '',
 title TEXT NOT NULL DEFAULT '', folder_key TEXT NOT NULL UNIQUE, folder_id TEXT NOT NULL DEFAULT '',
 state TEXT NOT NULL DEFAULT 'queued', message TEXT NOT NULL DEFAULT '', progress DOUBLE PRECISION,
 files JSONB NOT NULL DEFAULT '[]', updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 UNIQUE(owner_id,info_hash))`,
	`ALTER TABLE cloud_tasks ADD COLUMN IF NOT EXISTS shared_folder BOOLEAN NOT NULL DEFAULT FALSE`,
	`ALTER TABLE cloud_tasks ADD COLUMN IF NOT EXISTS output_id TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE cloud_tasks ADD COLUMN IF NOT EXISTS collector_name TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE cloud_tasks ADD COLUMN IF NOT EXISTS collector_started_at TIMESTAMPTZ`,
	`ALTER TABLE cloud_tasks ADD COLUMN IF NOT EXISTS history_hidden_at TIMESTAMPTZ`,
	`ALTER TABLE cloud_tasks ADD COLUMN IF NOT EXISTS idle_since TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS download_rate BIGINT, ADD COLUMN IF NOT EXISTS peer_count BIGINT`,
	`CREATE UNIQUE INDEX IF NOT EXISTS cloud_collector_name ON cloud_tasks(collector_name)
 WHERE owner_id=0 AND collector_name<>'' AND state NOT IN ('failed','no_mp4')`,
	`CREATE UNIQUE INDEX IF NOT EXISTS cloud_tasks_active_identity ON cloud_tasks(owner_id,identity)
 WHERE identity <> '' AND state NOT IN ('failed','no_mp4')`,
	`CREATE INDEX IF NOT EXISTS cloud_tasks_pending ON cloud_tasks(updated_at,id)
 WHERE state IN ('queued','submitting','provider_queued','downloading','indexing','uncertain')`,
}

const cloudColumns = `id,owner_id,info_hash,magnet,identity,title,folder_key,folder_id,state,message,shared_folder,output_id,collector_name,progress,files,download_rate,peer_count,COALESCE(floor(extract(epoch FROM now()-idle_since))::bigint,0),history_hidden_at IS NOT NULL`

func scanCloud(row interface{ Scan(...any) error }) (CloudTask, error) {
	var task CloudTask
	var files []byte
	err := row.Scan(&task.ID, &task.Owner, &task.Hash, &task.Magnet, &task.Identity, &task.Title, &task.Key, &task.Folder, &task.State, &task.Message, &task.SharedFolder, &task.OutputID, &task.CollectorName, &task.Progress, &files, &task.Rate, &task.Peers, &task.IdleSeconds, &task.HistoryHidden)
	if errors.Is(err, sql.ErrNoRows) {
		return task, ErrNotFound
	}
	if err == nil {
		err = json.Unmarshal(files, &task.Files)
	}
	return task, err
}

func (s *Store) QueueCloud(owner int64, hash, magnet, identity, title, filename string) (CloudTask, bool, error) {
	var name string
	if owner == 0 {
		name = CollectorName(filename)
	}
	var key [16]byte
	if _, err := rand.Read(key[:]); err != nil {
		return CloudTask{}, false, err
	}
	task, err := scanCloud(s.db.QueryRow(`INSERT INTO cloud_tasks(owner_id,info_hash,magnet,identity,title,folder_key,shared_folder,collector_name)
 VALUES($1,$2,$3,$4,$5,$6,TRUE,$7) ON CONFLICT DO NOTHING RETURNING `+cloudColumns, owner, hash, magnet, identity, title, hex.EncodeToString(key[:]), name))
	if !errors.Is(err, ErrNotFound) {
		return task, err == nil, err
	}
	task, err = scanCloud(s.db.QueryRow(`SELECT `+cloudColumns+` FROM cloud_tasks WHERE owner_id=$1 AND
 (info_hash=$2 OR ((($3<>'' AND identity=$3) OR ($4<>'' AND collector_name=$4)) AND state NOT IN ('failed','no_mp4')))
 ORDER BY (info_hash=$2) DESC,id LIMIT 1`, owner, hash, identity, name))
	if err == nil && owner > 0 && task.HistoryHidden {
		_, err = s.db.Exec("UPDATE cloud_tasks SET history_hidden_at=NULL WHERE owner_id=$1 AND id=$2", owner, task.ID)
		task.HistoryHidden = false
	}
	return task, false, err
}

func (s *Store) CloudTask(owner, id int64) (CloudTask, error) {
	return scanCloud(s.db.QueryRow(`SELECT `+cloudColumns+` FROM cloud_tasks WHERE owner_id=$1 AND id=$2`, owner, id))
}

func (s *Store) CloudMatches(owner int64, hashes []string) ([]CloudTask, error) {
	return s.cloudRows(`SELECT `+cloudColumns+` FROM cloud_tasks WHERE owner_id=$1 AND owner_id>0 AND info_hash=ANY($2::text[])`, owner, hashes)
}

func (s *Store) CloudTasks(owner, before int64, states []string) ([]CloudTask, error) {
	return s.cloudRows(`SELECT `+cloudColumns+` FROM cloud_tasks WHERE owner_id=$1 AND history_hidden_at IS NULL AND ($2=0 OR id<$2) AND ($3::text[] IS NULL OR state=ANY($3::text[])) ORDER BY id DESC LIMIT 101`, owner, before, states)
}

// Hiding a finished task preserves the unique hash and the file reference.
const finishedHistory = "owner_id=$1 AND owner_id>0 AND history_hidden_at IS NULL AND state IN ('ready','failed','no_mp4','cancelled')"

func (s *Store) CloudHistoryCount(owner int64) (int64, error) {
	var n int64
	err := s.db.QueryRow("SELECT count(*) FROM cloud_tasks WHERE "+finishedHistory, owner).Scan(&n)
	return n, err
}

func (s *Store) ClearCloudHistory(owner int64) (int64, error) {
	result, err := s.db.Exec("UPDATE cloud_tasks SET history_hidden_at=now() WHERE "+finishedHistory, owner)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (s *Store) PendingCloud(collectorEnabled, privateEnabled bool) ([]CloudTask, error) {
	return s.pendingCloudAt(collectorEnabled, privateEnabled, time.Now())
}

func (s *Store) pendingCloudAt(collectorEnabled, privateEnabled bool, at time.Time) ([]CloudTask, error) {
	start, open := collectorWindow(at)
	// Reserve one new submission per poll. A backlog must not delay checking
	// existing downloads, and disabled queues must not take the available slot.
	return s.cloudRows(`WITH active AS (
		SELECT * FROM cloud_tasks
		WHERE ((owner_id=0 AND $1 AND (state<>'queued' OR
			(SELECT count(*) FROM cloud_tasks WHERE owner_id=0 AND collector_started_at >= $3) < $4))
			OR (owner_id>0 AND $2))
		AND (owner_id<>0 OR state<>'uncertain' OR updated_at<now()-interval '10 minutes')
        AND (state<>'queued' OR message NOT IN ('等待 115 创建下载目录','私人目录待恢复') OR updated_at<now()-interval '10 minutes')
		AND state IN ('queued','submitting','provider_queued','downloading','indexing','publishing','uncertain')
	), batch AS (
		(SELECT * FROM active WHERE state='queued' ORDER BY updated_at,id LIMIT 1)
		UNION ALL
		(SELECT * FROM active WHERE state<>'queued' ORDER BY updated_at,id LIMIT 32)
	)
	SELECT `+cloudColumns+` FROM batch ORDER BY (state='queued') DESC,updated_at,id`, collectorEnabled && open, privateEnabled, start, collectorDailyLimit)
}

func (s *Store) cloudRows(query string, args ...any) ([]CloudTask, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CloudTask{}
	for rows.Next() {
		task, err := scanCloud(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, task)
	}
	return out, rows.Err()
}

func (s *Store) UpdateCloud(task CloudTask, next, message string) (bool, error) {
	if task.Owner == 0 && next == "submitting" {
		if task.State != "queued" {
			return false, nil
		}
		return s.reserveCollector(task, time.Now)
	}
	if task.Files == nil {
		task.Files = []CloudFile{}
	}
	files, err := json.Marshal(task.Files)
	if err != nil {
		return false, err
	}
	// Only consecutive, successful, stationary provider samples count. A missing
	// sample, a changed percentage or any transfer resets the timer.
	if next != "downloading" || task.Owner == 0 {
		task.Rate, task.Peers = nil, nil
	}
	res, err := s.db.Exec(`UPDATE cloud_tasks SET state=$2,folder_id=$3,progress=$4,files=$5::jsonb,message=$6,updated_at=now(),output_id=$8,
    download_rate=$9,peer_count=$10,
    idle_since=CASE WHEN $9::bigint=0 AND $4::double precision IS NOT NULL THEN
        CASE WHEN state='downloading' AND progress=$4 AND updated_at>now()-interval '2 minutes'
             THEN COALESCE(idle_since,now()) ELSE now() END
        ELSE NULL END
    WHERE id=$1 AND state=$7`, task.ID, next, task.Folder, task.Progress, string(files), message, task.State, task.OutputID, task.Rate, task.Peers)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}
