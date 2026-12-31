// Package config owns the process settings beside postpock.exe.
package config

import (
	"errors"
	"net/url"
	"runtime"
	"strings"
	"time"
)

// Config snapshots own their copy of the attachment list.
type Config struct {
	Database struct {
		ID          string   `toml:"id,omitempty" comment:"上次打开的主数据库标识。用于检测离线或被替换的磁盘。"`
		Attachments []string `toml:"attachments,omitempty" comment:"附加数据库路径备份。实际挂载清单保存在主数据库。"`
		Path        string   `toml:"path" comment:"数据库目录。相对路径从 postpock.exe 所在目录算起。"`
	} `toml:"database"`
	Server struct {
		Port        int  `toml:"port" comment:"起始端口。被占用时依次尝试后续端口，最多尝试 10 次。"`
		LAN         bool `toml:"lan" comment:"开启后监听所有网卡。仅在可信局域网中使用，重启生效。"`
		OpenBrowser bool `toml:"open_browser" comment:"启动后在默认浏览器中打开网页。"`
	} `toml:"server"`
	Security struct {
		PasswordHash      string `toml:"password_hash" comment:"登录密码的 Argon2id 哈希。留空关闭密码登录，请勿填写明文密码。"`
		PasswordChangedAt string `toml:"password_changed_at" comment:"上次设置密码的时间（RFC 3339），由程序填写。"`
	} `toml:"security"`
	MCP struct {
		Enabled bool `toml:"enabled" comment:"MCP 开关。"`
	} `toml:"mcp"`
	Performance struct {
		Parallelism int `toml:"parallelism" comment:"0 表示自动选择并行度，也可以手动指定 1 至 32。"`
	} `toml:"performance"`
	Browser struct {
		Choice string `toml:"choice" comment:"登录平台使用的浏览器，可选 auto、chrome、msedge。"`
	} `toml:"browser"`
	Models struct {
		Directory string `toml:"directory" comment:"模型目录。多个实例可指定同一个本机目录共享权重。相对路径从 postpock.exe 所在目录算起。"`
	} `toml:"models"`
	Sources struct {
		HuggingFace string `toml:"huggingface"`
		NuGet       string `toml:"nuget"`
		NPM         string `toml:"npm"`
		Node        string `toml:"node"`
	} `toml:"sources" comment:"模型和依赖的下载地址，可以改为可信的镜像地址。"`
	Log struct {
		Level    string `toml:"level" comment:"最低日志级别，可选 debug、info、warn、error。"`
		KeepDays int    `toml:"keep_days" comment:"日志保留天数，至少保留 1 天。"`
	} `toml:"log"`
	Setup struct {
		Done bool `toml:"done" comment:"是否已完成首次启动引导。"`
	} `toml:"setup"`
}

func (c Config) Parallelism() int {
	if n := c.Performance.Parallelism; n > 0 {
		return n
	}
	return min(8, max(2, runtime.NumCPU()/2))
}

func defaults() Config {
	var c Config
	c.Database.Path = "data"
	c.Server.Port = 6180
	c.Server.OpenBrowser = true
	c.Browser.Choice = "auto"
	c.Models.Directory = "model"
	c.Sources.HuggingFace = "https://huggingface.co"
	c.Sources.NuGet = "https://api.nuget.org/v3-flatcontainer"
	c.Sources.NPM = "https://registry.npmjs.org"
	c.Sources.Node = "https://nodejs.org/dist"
	c.Log.Level = "info"
	c.Log.KeepDays = 14
	return c
}

func (c Config) validate() (key string, err error) {
	for _, dir := range []struct{ key, path string }{
		{"database.path", c.Database.Path},
		{"models.directory", c.Models.Directory},
	} {
		if strings.TrimSpace(dir.path) == "" || strings.ContainsAny(dir.path, "\x00\r\n") {
			return dir.key, errors.New("expected a directory path")
		}
	}
	if c.Server.Port < 1 || c.Server.Port > 65535 {
		return "server.port", errors.New("expected 1 to 65535")
	}
	if c.Security.PasswordChangedAt != "" {
		if _, err := time.Parse(time.RFC3339, c.Security.PasswordChangedAt); err != nil {
			return "security.password_changed_at", errors.New("expected an RFC 3339 timestamp or an empty string")
		}
	}
	if c.Performance.Parallelism < 0 || c.Performance.Parallelism > 32 {
		return "performance.parallelism", errors.New("expected 0 to 32")
	}
	switch c.Browser.Choice {
	case "auto", "chrome", "msedge":
	default:
		return "browser.choice", errors.New("expected auto, chrome or msedge")
	}
	for _, source := range []struct{ key, address string }{
		{"huggingface", c.Sources.HuggingFace}, {"nuget", c.Sources.NuGet},
		{"npm", c.Sources.NPM}, {"node", c.Sources.Node},
	} {
		u, err := url.Parse(source.address)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return "sources." + source.key, errors.New("expected an HTTP or HTTPS base URL")
		}
	}
	switch c.Log.Level {
	case "debug", "info", "warn", "error":
	default:
		return "log.level", errors.New("expected debug, info, warn or error")
	}
	if c.Log.KeepDays < 1 {
		return "log.keep_days", errors.New("expected at least one day")
	}
	return "", nil
}
