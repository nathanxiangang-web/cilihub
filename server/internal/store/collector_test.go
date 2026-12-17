package store

import (
	"fmt"
	"os"
	"sync"
	"testing"
	"time"
)

func TestCollectorBoundariesAndName(t *testing.T) {
	start := time.Date(2026, 12, 15, 19, 0, 0, 0, time.UTC)
	for _, offset := range []time.Duration{-1, 0, 59*time.Minute + 59*time.Second, time.Hour, 22 * time.Hour} {
		end, open := CollectorDeadline(start.Add(offset))
		if open != (offset >= 0 && offset < time.Hour) || (open && !end.Equal(start.Add(time.Hour))) {
			t.Fatalf("boundary %v: %v %v", offset, open, end)
		}
	}
	if CollectorName(" \tclip/中文 A B.MP4 ") != CollectorName("X:\\中文ab.mp4") || CollectorName("  ") != "" {
		t.Fatal("filename normalization failed")
	}
}

func TestCollectorPersistentBudget(t *testing.T) {
	dsn := os.Getenv("CILIHUB_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	db, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	start := time.Date(2026, 12, 16, 3, 0, 0, 0, beijing)
	at := func() time.Time { return start }
	var tasks []CloudTask
	for i := 0; i < 26; i++ {
		task, created, err := db.QueueCloud(0, fmt.Sprintf("%040x", 1000+i), "magnet", "", "", fmt.Sprintf("folder/ Clip %02d.MP4", i))
		if err != nil || !created {
			t.Fatal(i, err)
		}
		tasks = append(tasks, task)
	}
	if existing, created, err := db.QueueCloud(0, "differenthash", "magnet", "", "", "clip00.mp4"); err != nil || created || existing.ID != tasks[0].ID {
		t.Fatal("duplicate accepted", err)
	}
	if _, err = db.CollectorNames(); err != nil {
		t.Fatal(err)
	}
	for _, offset := range []time.Duration{-1, time.Hour} {
		when := start.Add(offset)
		if todo, err := db.pendingCloudAt(true, false, when); err != nil || len(todo) != 0 {
			t.Fatal("outside queue", err)
		}
		if ok, err := db.reserveCollector(tasks[0], func() time.Time { return when }); ok || err != nil {
			t.Fatal("outside slot", err)
		}
	}
	if todo, err := db.pendingCloudAt(true, false, start); err != nil || len(todo) != 1 || todo[0].ID != tasks[0].ID {
		t.Fatal("queue selection", err)
	}
	for i := 0; i < 24; i++ {
		if ok, err := db.reserveCollector(tasks[i], at); err != nil || !ok {
			t.Fatal(i, err)
		}
	}
	if ok, err := db.reserveCollector(tasks[0], at); err != nil || ok {
		t.Fatal("double reservation", err)
	}
	results := make(chan CloudTask, 2)
	var wg sync.WaitGroup
	for _, task := range tasks[24:] {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := db.reserveCollector(task, at)
			if err != nil {
				t.Error(err)
			}
			if !ok {
				results <- task
			}
		}()
	}
	wg.Wait()
	close(results)
	if len(results) != 1 {
		t.Fatalf("quota race: %d deferred", len(results))
	}
	deferred := <-results
	again, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if ok, err := again.reserveCollector(deferred, at); ok || err != nil {
		t.Fatal("restart reset budget", err)
	}
	pending, err := again.pendingCloudAt(true, false, start)
	if err != nil || len(pending) != 25 {
		t.Fatal("pending after quota", len(pending), err)
	}
	for _, job := range pending {
		if job.State == "queued" {
			t.Fatal("queued past limit")
		}
	}
	first := tasks[0]
	first.State = "submitting"
	if ok, err := again.UpdateCloud(first, "publishing", ""); !ok || err != nil {
		t.Fatal("publish setup", err)
	}
	first.State = "publishing"
	if ok, err := again.reserveCollector(first, at); !ok || err != nil {
		t.Fatal("charged twice for same video", err)
	}
	tomorrow := func() time.Time { return start.AddDate(0, 0, 1) }
	if ok, err := again.reserveCollector(deferred, tomorrow); !ok || err != nil {
		t.Fatal("next day blocked", err)
	}
	if ok, err := again.reserveCollector(first, tomorrow); !ok || err != nil {
		t.Fatal("carry over blocked", err)
	}
	var count int
	if err := again.db.QueryRow("select count(*) from cloud_tasks where collector_started_at >= $1", tomorrow()).Scan(&count); err != nil || count != 2 {
		t.Fatal("next-day total", count, err)
	}
}
