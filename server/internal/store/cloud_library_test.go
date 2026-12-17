package store

import (
	"os"
	"testing"
)

func TestPlayableMagnets(t *testing.T) {
	dsn := os.Getenv("CILIHUB_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	s, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	exec := func(q string) {
		t.Helper()
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO works(id,title,created_at,updated_at) VALUES(87001,'Example','','')`)
	exec(`INSERT INTO work_files(work_id,file_id,source_path,file_name,size_bytes,first_seen_at,last_seen_at)
       VALUES(87001,87002,'library/story.mp4','story.mp4',123456789,'','')`)
	exec(`INSERT INTO cloud_tasks(owner_id,info_hash,magnet,folder_key,state,files) VALUES
        (0,'example','unused','match-test','ready','[{"name":"story.mp4","size":123456789}]'),
        (15,'private','unused','private-test','ready','[{"name":"story.mp4","size":123456789}]')`)
	check := func(want bool) {
		t.Helper()
		items, err := s.PlayableMagnets([]string{"example", "private"})
		if err != nil || (items["example"].FileID == 87002) != want || items["private"].FileID != 0 {
			t.Fatalf("matches %v, err %v", items, err)
		}
	}
	local := func(query string, n int) {
		t.Helper()
		items, err := s.QuickVideos(query)
		if err != nil || len(items) != n {
			t.Fatalf("local %q got %d err %v", query, len(items), err)
		}
	}
	local("Ex-Ample", 1)
	local("STORY", 1)
	local("%", 0)
	local("_", 0)
	check(true)
	exec(`UPDATE works SET visible=false WHERE id=87001`)
	check(false)
	local("story", 0)
	exec(`UPDATE works SET visible=true WHERE id=87001`)
	exec(`UPDATE work_files SET present=false WHERE file_id=87002`)
	check(false)
	exec(`UPDATE work_files SET present=true,size_bytes=123456780 WHERE file_id=87002`)
	check(false)
	exec(`UPDATE work_files SET size_bytes=123456789,source_path='cilihub-private-user-12/story.mp4' WHERE file_id=87002`)
	check(false)
	local("story", 0)
	exec(`UPDATE work_files SET source_path='library/story.mp4' WHERE file_id=87002`)
	exec(`INSERT INTO work_files(work_id,file_id,source_path,file_name,size_bytes,first_seen_at,last_seen_at)
       VALUES(87001,87003,'another/story.mp4','story.mp4',123456789,'','')`)
	check(false)
}
