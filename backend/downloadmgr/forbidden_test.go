package downloadmgr

import (
	"fmt"
	"testing"
	"time"

	"github.com/yann0917/dedao-gui/backend/services"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestEbookForbidden(t *testing.T) {
	err := fmt.Errorf("chapter: %w", &services.HTTPStatusError{Code: 403})
	if !ebookAccessDenied(BizTypeEbook, err) || ebookAccessDenied(BizTypeCourse, err) ||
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
	paused, err := r.pauseDeniedEbooks("current")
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
