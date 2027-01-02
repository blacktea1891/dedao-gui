package downloadmgr

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/yann0917/dedao-gui/backend/services"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestEbookForbidden(t *testing.T) {
	denied := fmt.Errorf("chapter: %w", &services.HTTPStatusError{Code: 403})
	if !ebookAccessDenied(BizTypeEbook, denied) || ebookAccessDenied(BizTypeCourse, denied) ||
		ebookAccessDenied(BizTypeEbook, &services.HTTPStatusError{Code: 500}) {
		t.Fatal("incorrect handling of wrapped HTTP error")
	}
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&DownloadTask{}); err != nil {
		t.Fatal(err)
	}
	r := &Repository{db: db}
	if err := r.initBudget(); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	tasks := []DownloadTask{
		{ID: "current", BizType: BizTypeEbook, Status: StatusRunning, Progress: 37},
		{ID: "waiting", BizType: BizTypeEbook, Status: StatusPending, NextRetryAt: &now},
		{ID: "buffered", BizType: BizTypeEbook, Status: StatusQueued},
		{ID: "other", BizType: BizTypeCourse, Status: StatusQueued},
		{ID: "done", BizType: BizTypeEbook, Status: StatusSuccess},
		{ID: "cancelled", BizType: BizTypeEbook, Status: StatusCanceled},
	}
	if err := db.Create(&tasks).Error; err != nil {
		t.Fatal(err)
	}
	paused, err := r.pauseDeniedEbooks("current", denied)
	if err != nil || len(paused) != 3 {
		t.Fatalf("paused %d: %v", len(paused), err)
	}
	for _, task := range paused {
		if task.Status != StatusPaused || task.ErrorCode != "EBOOK_FORBIDDEN" || task.NextRetryAt != nil {
			t.Fatal(task)
		}
	}
	if err := r.MarkStartupRecover(); err != nil {
		t.Fatal(err)
	}
	for i, original := range tasks {
		got, err := r.GetTask(original.ID)
		want := []string{StatusPaused, StatusPaused, StatusPaused, StatusPending, StatusSuccess, StatusCanceled}
		if err != nil || got.Status != want[i] || got.Progress != original.Progress {
			t.Fatalf("task %s: %v %v", original.ID, got, err)
		}
	}
	if started, err := r.startQueued("buffered"); err != nil || started {
		t.Fatal("stale queued copy started", err)
	}
	if err := r.ResumeTask("current"); err == nil {
		t.Fatal("resumed before manual confirmation")
	}
	if err := r.ConfirmEbookAccess(); err != nil {
		t.Fatal(err)
	}
	if err := r.ResumeTask("current"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ClaimPendingTasks(4); err != nil {
		t.Fatal(err)
	}
	if started, err := r.startQueued("current"); err != nil || !started {
		t.Fatal("manual resume failed", err)
	}
}

func TestEbookBudget(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.db")
	open := func() (*Repository, func()) {
		db, err := gorm.Open(sqlite.Open(path), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		sqlDB, err := db.DB()
		if err != nil {
			t.Fatal(err)
		}
		sqlDB.SetMaxOpenConns(1)
		if err := db.AutoMigrate(&DownloadTask{}, &DownloadTaskLog{}); err != nil {
			t.Fatal(err)
		}
		r := &Repository{db: db}
		if err := r.initBudget(); err != nil {
			t.Fatal(err)
		}
		return r, func() { sqlDB.Close() }
	}
	r, closeDB := open()
	now := time.Now()
	if err := r.reservePage(now); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 3; i++ {
		if _, err := r.CreateTask(CreateTaskRequest{BizType: BizTypeEbook, BizID: i}); err != nil {
			t.Fatal(err)
		}
	}
	books, err := r.ClaimPendingTasks(10)
	if err != nil || len(books) != 1 {
		t.Fatalf("parallel ebook workers allowed: %v %v", books, err)
	}
	if ok, err := r.startQueued(books[0].ID); err != nil || !ok {
		t.Fatal("unable to start book", err)
	}
	if tasks, err := r.ClaimPendingTasks(10); err != nil || len(tasks) > 0 {
		t.Fatal("second ebook started", err)
	}
	deny := fmt.Errorf("chapter: %w", &services.HTTPStatusError{Code: 429, RetryAfter: "3600"})
	if !ebookAccessDenied(BizTypeEbook, deny) || ebookAccessDenied(BizTypeCourse, deny) {
		t.Fatal("wrong scope for 429")
	}
	if tasks, err := r.pauseDeniedEbooks(books[0].ID, deny); err != nil || len(tasks) != 3 {
		t.Fatal("429 did not pause the queue", err)
	}
	if err := r.ClearTasks(true); err != nil {
		t.Fatal(err)
	}
	closeDB()
	r, closeDB = open()
	defer closeDB()
	stats, err := r.EbookStats()
	if err != nil || stats.Hour != 1 || stats.Day != 1 || !stats.Confirm || stats.CanConfirm || stats.Until < now.Unix()+3600 {
		t.Fatalf("lost persistent protection: %+v %v", stats, err)
	}
	if r.ConfirmEbookAccess() == nil || r.reservePage(now) == nil {
		t.Fatal("Retry-After ignored")
	}
	if _, err := r.CreateTask(CreateTaskRequest{BizType: BizTypeEbook, BizID: 7}); err == nil {
		t.Fatal("new request allowed while restricted")
	}
	if _, err := r.CreateTask(CreateTaskRequest{BizType: BizTypeCourse, BizID: 7}); err != nil {
		t.Fatal(err)
	}
	if err := r.db.Model(&ebookHold{}).Where("id = ?", 1).Update("until", now.Unix()-1).Error; err != nil {
		t.Fatal(err)
	}
	if r.reservePage(now) == nil {
		t.Fatal("elapsed time alone must not remove HTTP hold")
	}
	if err := r.ConfirmEbookAccess(); err != nil {
		t.Fatal(err)
	}
	older := now.Add(-2 * time.Hour)
	rows := make([]ebookAttempt, pageLimit-1)
	for i := range rows {
		rows[i].At = older.Unix()
	}
	if err := r.db.CreateInBatches(rows, 100).Error; err != nil {
		t.Fatal(err)
	}
	stats, err = readBudget(r.db, now)
	if err != nil || stats.Confirm || stats.Hour != 1 || stats.Day != pageLimit ||
		stats.Until != older.Unix()+86400 || r.reservePage(now) == nil {
		t.Fatalf("incorrect rolling limit: %+v %v", stats, err)
	}
	if err := r.reservePage(older.Add(24 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	if retryUntil(now.Add(time.Hour).UTC().Format("Mon, 02 Jan 2006 15:04:05 GMT"), now) != now.Unix()+3600 {
		t.Fatal("HTTP date ignored")
	}
}

func TestEbookHourlyBudget(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&DownloadTask{}); err != nil {
		t.Fatal(err)
	}
	r := &Repository{db: db}
	if err := r.initBudget(); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	seed := func(count int, at time.Time) {
		rows := make([]ebookAttempt, count)
		for i := range rows {
			rows[i].At = at.Unix()
		}
		if err := db.CreateInBatches(rows, 100).Error; err != nil {
			t.Fatal(err)
		}
	}
	seed(hourlyPageLimit-1, now.Add(-50*time.Minute))
	if err := r.reservePage(now); err != nil {
		t.Fatalf("last allowed request failed: %v", err)
	}
	if err := r.reservePage(now); err == nil {
		t.Fatal("201st request allowed")
	}
	// Existing installs may have more than 200 recent attempts.
	seed(4, now.Add(-55*time.Minute))
	stats, err := readBudget(db, now)
	if err != nil || stats.Hour != 204 || stats.HourLimit != 200 || stats.Day != 204 ||
		stats.Until != now.Add(10*time.Minute).Unix() || stats.Confirm || stats.Reason == "" {
		t.Fatalf("wrong hourly window: %+v %v", stats, err)
	}
	if err := r.reservePage(now.Add(10*time.Minute - time.Second)); err == nil {
		t.Fatal("early hourly reset")
	}
	if err := checkBudget(db, now.Add(10*time.Minute)); err != nil {
		t.Fatalf("expired requests still counted: %v", err)
	}
	seed(pageLimit-204, now.Add(-2*time.Hour))
	stats, err = readBudget(db, now)
	if err != nil || stats.Day != pageLimit || stats.Hour < hourlyPageLimit ||
		stats.Until != now.Add(22*time.Hour).Unix() {
		t.Fatalf("did not wait for both windows: %+v %v", stats, err)
	}
	if err := db.Save(&ebookHold{ID: 1, Code: "EBOOK_LIMITED", Reason: "HTTP 429", Until: now.Add(30*time.Hour).Unix()}).Error; err != nil {
		t.Fatal(err)
	}
	stats, err = readBudget(db, now)
	if err != nil || stats.Until != now.Add(30*time.Hour).Unix() || stats.CanConfirm {
		t.Fatalf("server wait shortened: %+v %v", stats, err)
	}
}
