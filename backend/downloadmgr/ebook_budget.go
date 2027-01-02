package downloadmgr

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/yann0917/dedao-gui/backend/services"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Local resource budget, shared across books and workers. This is not a
// service quota. Store only timestamps, never account, book or request data.
const (
	hourlyPageLimit = 200
	pageLimit       = 500
)

type ebookAttempt struct {
	ID int64
	At int64 `gorm:"index"`
}

type ebookHold struct {
	ID     int
	Code   string
	Reason string
	Until  int64
}

type EbookStats struct {
	Hour       int    `json:"hour"`
	HourLimit  int    `json:"hourLimit"`
	Day        int    `json:"day"`
	Limit      int    `json:"limit"`
	Reason     string `json:"reason"`
	Until      int64  `json:"until"`
	Confirm    bool   `json:"confirm"`
	CanConfirm bool   `json:"canConfirm"`
}

func (r *Repository) initBudget() error {
	if err := r.db.AutoMigrate(&ebookAttempt{}, &ebookHold{}); err != nil {
		return err
	}
	// On upgrade adopt outstanding pauses from the previous 403-only build.
	// Never recreate an acknowledged hold from old, still-paused tasks.
	var count int64
	if err := r.db.Model(&DownloadTask{}).Where("biz_type = ? AND status = ? AND error_code = ?",
		BizTypeEbook, StatusPaused, "EBOOK_FORBIDDEN").Count(&count).Error; err != nil {
		return err
	}
	hold := ebookHold{ID: 1}
	if count > 0 {
		hold.Code, hold.Reason = "EBOOK_FORBIDDEN", "上次下载时网页端拒绝访问（HTTP 403）"
	}
	if err := r.db.Clauses(clause.OnConflict{DoNothing: true}).Create(&hold).Error; err != nil {
		return err
	}
	return r.db.Where("at <= ?", time.Now().Add(-24*time.Hour).Unix()).Delete(&ebookAttempt{}).Error
}

func readBudget(db *gorm.DB, now time.Time) (EbookStats, error) {
	stats := EbookStats{Limit: pageLimit, HourLimit: hourlyPageLimit}
	var hold ebookHold
	if err := db.First(&hold, 1).Error; err != nil {
		return stats, err
	}
	// One bounded, newest-first list also handles upgrades with more
	// than 200 prior requests in the last hour. The 200th newest request
	// must expire before another one is permitted, not just the oldest.
	var attempts []int64
	if err := db.Model(&ebookAttempt{}).Where("at > ?", now.Add(-24*time.Hour).Unix()).
		Order("at DESC").Pluck("at", &attempts).Error; err != nil {
		return stats, err
	}
	stats.Day = len(attempts)
	cutoff := now.Add(-time.Hour).Unix()
	for _, at := range attempts {
		if at <= cutoff {
			break
		}
		stats.Hour++
	}
	if hold.Code != "" {
		stats.Confirm, stats.Reason, stats.Until = true, hold.Reason, hold.Until
	}
	addLimit := func(reason string, until int64) {
		if stats.Reason != "" {
			stats.Reason += "。"
		}
		stats.Reason += reason
		stats.Until = max(stats.Until, until)
	}
	if stats.Hour >= hourlyPageLimit {
		addLimit("已达到本机近 1 小时的分页请求上限", attempts[hourlyPageLimit-1]+3600)
	}
	if stats.Day >= pageLimit {
		addLimit("已达到本机近 24 小时的分页请求上限", attempts[pageLimit-1]+86400)
	}
	stats.CanConfirm = stats.Confirm && stats.Until <= now.Unix()
	return stats, nil
}

func (r *Repository) EbookStats() (EbookStats, error) {
	return readBudget(r.db, time.Now())
}

func checkBudget(db *gorm.DB, now time.Time) error {
	stats, err := readBudget(db, now)
	if err != nil {
		return err
	}
	if stats.Reason != "" {
		return errors.New(stats.Reason + "。请查看下载任务面板")
	}
	return nil
}

func (r *Repository) reservePage(now time.Time) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		// Acquire the SQLite write lock before checking the count.
		if err := tx.Where("at <= ?", now.Add(-24*time.Hour).Unix()).Delete(&ebookAttempt{}).Error; err != nil {
			return err
		}
		if err := checkBudget(tx, now); err != nil {
			return err
		}
		return tx.Create(&ebookAttempt{At: now.Unix()}).Error
	})
}

func retryUntil(raw string, now time.Time) int64 {
	raw = strings.TrimSpace(raw)
	if seconds, err := strconv.ParseUint(raw, 10, 32); err == nil {
		return now.Unix() + int64(seconds)
	}
	if at, err := http.ParseTime(raw); err == nil && at.After(now) {
		return at.Unix()
	}
	return 0
}

// Acknowledging restored access never requeues a book or erases the counters.
func (r *Repository) ConfirmEbookAccess() error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		stats, err := readBudget(tx, time.Now())
		if err != nil {
			return err
		}
		if !stats.CanConfirm {
			return errors.New("当前无需确认，或仍在等待期内")
		}
		return tx.Save(&ebookHold{ID: 1}).Error
	})
}

func (r *Repository) pauseDeniedEbooks(id string, cause error) ([]DownloadTask, error) {
	if cause == nil {
		return nil, errors.New("缺少电子书暂停原因")
	}
	var paused []DownloadTask
	var status *services.HTTPStatusError
	code, reason := "EBOOK_PAUSED", cause.Error()
	err := r.db.Transaction(func(tx *gorm.DB) error {
		if errors.As(cause, &status) {
			code, reason = "EBOOK_FORBIDDEN", "网页端拒绝访问（HTTP 403）"
			if status.Code == http.StatusTooManyRequests {
				code, reason = "EBOOK_LIMITED", "网页端请求过多（HTTP 429）"
			}
			hold := ebookHold{ID: 1, Code: code, Reason: reason, Until: retryUntil(status.RetryAfter, time.Now())}
			if err := tx.Save(&hold).Error; err != nil {
				return err
			}
			reason += "。请确认网页可正常阅读后再继续"
		}
		return tx.Model(&paused).Clauses(clause.Returning{}).
			Where("biz_type = ? AND (status IN ? OR (id = ? AND status = ?))",
				BizTypeEbook, []string{StatusPending, StatusQueued}, id, StatusRunning).
			Updates(map[string]interface{}{
				"status": StatusPaused, "next_retry_at": nil, "updated_at": time.Now(),
				"error_code": code, "error_message": reason,
			}).Error
	})
	if err != nil {
		return nil, fmt.Errorf("保存电子书暂停状态失败: %w", err)
	}
	return paused, nil
}
