package store

import (
	"os"
	"testing"
)

func TestStallProgressReset(t *testing.T) {
	dsn := os.Getenv("CILIHUB_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	s, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	task, _, err := s.QueueCloud(801, "stall-test", "unused", "", "demo", "")
	if err != nil {
		t.Fatal(err)
	}
	zero := int64(0)
	positive := int64(1000)
	pct := float64(30)
	tick := func(speed *int64, wantSlow bool) {
		t.Helper()
		task.Progress = &pct
		task.Rate = speed
		task.Peers = &zero
		ok, err := s.UpdateCloud(task, "downloading", "115 下载中")
		if !ok || err != nil {
			t.Fatal("update", err)
		}
		task, err = s.CloudTask(801, task.ID)
		if err != nil || (task.IdleSeconds >= 300) != wantSlow {
			t.Fatal("wrong idle timer", task.IdleSeconds, err)
		}
	}
	age := func() {
		if _, err := s.db.Exec("UPDATE cloud_tasks SET idle_since=now()-interval '7 minutes' WHERE id=$1", task.ID); err != nil {
			t.Fatal(err)
		}
	}
	tick(&zero, false)
	age()
	tick(&zero, true)
	pct++
	tick(&zero, false)
	age()
	tick(&positive, false)
	tick(&zero, false)
	age()
	tick(nil, false)
	tick(&zero, false)
	age()
	if _, err := s.db.Exec("UPDATE cloud_tasks SET updated_at=now()-interval '1 hour' WHERE id=$1", task.ID); err != nil {
		t.Fatal(err)
	}
	tick(&zero, false)
}
