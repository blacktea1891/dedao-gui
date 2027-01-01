package services

import (
	"context"
	"testing"
)

func TestPageRequestCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if waitForPageRequest(ctx) != context.Canceled {
		t.Fatal("cancelled request entered the limiter")
	}
	_, err := withRetryContext(ctx, func() (int, error) {
		t.Fatal("cancelled request started")
		return 0, nil
	}, "test")
	if err != context.Canceled {
		t.Fatal(err)
	}
}
