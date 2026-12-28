package site

import (
	"context"
	"time"

	pw "github.com/mxschmitt/playwright-go"
	"postpock/internal/content"
)

// Post 只放可以写入清单的元数据。时间为空表示平台没有提供可靠值。
type Post struct {
	ID, URL, Title, Plan, Reason string
	PublishedAt, UpdatedAt       time.Time
}

// Draft 的正文和封面使用来源标识，保存前再替换为本地文件 ID。
type Draft struct {
	Post
	Subtitle, CoverID string
	Body              content.Body
	Files             []File
	Keys              []Key
}

type File struct {
	SourceID, Name, Extension, Role, URL, Referer string
	Size                                          int64
	Width, Height                                 int
	DurationMS                                    int64
}

type Key struct {
	Kind, ID, Value     string
	Labels, ValueLabels map[string]string
}

// Batch 属于一个作者，可以并发使用。每次调用都有独立页面，重试时可换浏览器。
type Batch interface {
	Read(context.Context, pw.Page, string, *Limiter) (Draft, error)
}
