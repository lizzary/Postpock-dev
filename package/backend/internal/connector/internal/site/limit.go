package site

import (
	"context"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// 同平台的检查和同步共享冷却时间，进度只发给正在等待的任务。
type Limiter struct {
	mu    sync.Mutex
	until time.Time
}

type RateLimitError struct{ ResumeAt time.Time }

func (e *RateLimitError) Error() string { return ErrRateLimited.Error() }
func (e *RateLimitError) Unwrap() error { return ErrRateLimited }

type waitReporter struct{}

func WithWaitReporter(ctx context.Context, report func(time.Time)) context.Context {
	return context.WithValue(ctx, waitReporter{}, report)
}

func RetryAfter(value string) time.Time {
	if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
		return time.Now().Add(time.Duration(seconds) * time.Second)
	}
	at, _ := http.ParseTime(value)
	return at
}

func (l *Limiter) Until(at time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if at.After(l.until) {
		l.until = at
	}
}

func (l *Limiter) Wait(ctx context.Context) error {
	report, _ := ctx.Value(waitReporter{}).(func(time.Time))
	for {
		if err := context.Cause(ctx); err != nil {
			return err
		}
		l.mu.Lock()
		at := l.until
		l.mu.Unlock()
		delay := time.Until(at)
		if delay <= 0 {
			return nil
		}
		if delay > 15*time.Minute {
			return &RateLimitError{at}
		}
		if report != nil {
			report(at)
			defer report(time.Time{})
			report = nil
		}
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-time.After(delay):
		}
	}
}
