// Package connector 注册所有能在已登录浏览器中使用的平台。
package connector

import (
	"context"

	pw "github.com/mxschmitt/playwright-go"

	"postpock/internal/connector/fanbox"
	"postpock/internal/connector/internal/site"
	"postpock/internal/connector/x"
)

type (
	Info           = site.Info
	Account        = site.Account
	Author         = site.Author
	Profile        = site.Profile
	Post           = site.Post
	PostRange      = site.PostRange
	File           = site.File
	Batch          = site.Batch
	Draft          = site.Draft
	Key            = site.Key
	Limiter        = site.Limiter
	RateLimitError = site.RateLimitError
)

var (
	ErrSignedOut     = site.ErrSignedOut
	ErrChallenge     = site.ErrChallenge
	ErrRateLimited   = site.ErrRateLimited
	ErrIncomplete    = site.ErrIncomplete
	ErrNetwork       = site.ErrNetwork
	ErrGone          = site.ErrGone
	ErrNoAccess      = site.ErrNoAccess
	RetryAfter       = site.RetryAfter
	WithWaitReporter = site.WithWaitReporter
)

// Account 和 Authors 在同一页顺序执行。部分站点在首页只提供当前用户名，
// Authors 验证名单归属后会补齐稳定账号 ID。失败时不返回部分名单。
type Platform interface {
	Info() Info
	Account(context.Context, pw.Page) (Account, error)
	Authors(context.Context, pw.Page, *Account, func(int)) ([]Author, error)
	Profile(context.Context, pw.Page, string) (Profile, error)
	Posts(context.Context, pw.Page, Author, PostRange, *Limiter, func(int)) ([]Post, error)
	// 范围只用于提前结束时间线浏览，未在范围内找到的编号仍要单独读取。
	OpenBatch(Author, []string, PostRange) Batch
	PostID(rawURL string) (string, bool)
}

func All() []Platform { return []Platform{fanbox.Platform{}, x.Platform{}} }

// AuthorProfiler can check the page against a previously known author ID.
// Some pages only identify the author in the timeline request.
type AuthorProfiler interface {
	ProfileFor(context.Context, pw.Page, Author) (Profile, error)
}

func ReadProfile(ctx context.Context, p Platform, page pw.Page, a Author) (Profile, error) {
	if known, ok := p.(AuthorProfiler); ok && a.StableID() != "" {
		return known.ProfileFor(ctx, page, a)
	}
	return p.Profile(ctx, page, a.Handle)
}

func Lookup(id string) (Platform, bool) {
	for _, p := range All() {
		if p.Info().ID == id {
			return p, true
		}
	}
	return nil, false
}

func IdentifyPost(rawURL string) (platformID, remoteID string, ok bool) {
	for _, p := range All() {
		if id, found := p.PostID(rawURL); found {
			return p.Info().ID, id, true
		}
	}
	return "", "", false
}
