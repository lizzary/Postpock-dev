// Package site 供各连接器共享数据类型和页面请求校验。
package site

import (
	"errors"
	"strings"
)

type Info struct {
	ID, Name, URL, LoginURL, AuthorURL string
	Domains                            []string
	FileDomains                        []string
	ParserVersion                      int
	LimitedHistory                     bool
	HeadedFallback                     bool
}

type Account struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Handle string `json:"handle"`
}

type Author struct {
	ID         string `json:"id"`
	Handle     string `json:"handle"`
	Name       string `json:"name"`
	AvatarURL  string `json:"avatarUrl"`
	Following  bool   `json:"following"`
	Supporting bool   `json:"supporting"`
}

// 某些名单只有可更改的主页名。这样的选择键不能用作库中的永久标识。
func (a Author) StableID() string {
	if strings.HasPrefix(a.ID, "creator:") {
		return ""
	}
	return a.ID
}

type Profile struct {
	Author
	URL       string `json:"url"`
	HeaderURL string `json:"headerUrl"`
	Bio       string `json:"bio"`
}

var (
	ErrSignedOut   = errors.New("平台确认未登录")
	ErrChallenge   = errors.New("平台要求额外验证或限制了访问")
	ErrRateLimited = errors.New("平台限制了请求频率")
	ErrIncomplete  = errors.New("无法确认平台数据完整")
	ErrNetwork     = errors.New("无法访问平台")
	ErrGone        = errors.New("文章已删除或不存在")
	ErrNoAccess    = errors.New("当前账号无权查看")
)
