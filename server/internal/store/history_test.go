package store

import (
	"os"
	"testing"
)

func TestClearCloudHistory(t *testing.T) {
	dsn := os.Getenv("CILIHUB_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	s, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, err = s.db.Exec(`INSERT INTO cloud_tasks(owner_id,info_hash,magnet,folder_key,state)
 SELECT 902,'history-'||i,'unused','history-'||i,CASE WHEN i<=105 THEN 'ready' ELSE 'downloading' END FROM generate_series(1,106) i`)
	if err != nil {
		t.Fatal(err)
	}
	for i, state := range []string{"queued", "submitting", "provider_queued", "indexing", "publishing", "uncertain", "failed", "no_mp4", "cancelled"} {
		_, err := s.db.Exec("INSERT INTO cloud_tasks(owner_id,info_hash,magnet,folder_key,state) VALUES(902,$1,'unused',$1,$2)", "test-"+state, state)
		if err != nil {
			t.Fatal(i, err)
		}
	}
	if n, err := s.CloudHistoryCount(902); n != 108 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := s.ClearCloudHistory(0); n != 0 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := s.ClearCloudHistory(902); n != 108 || err != nil {
		t.Fatal(n, err)
	}
	remaining, err := s.CloudTasks(902, 0, nil)
	if err != nil || len(remaining) != 7 {
		t.Fatal(len(remaining), err)
	}
	if n, err := s.ClearCloudHistory(902); n != 0 || err != nil {
		t.Fatal(n, err)
	}
}
