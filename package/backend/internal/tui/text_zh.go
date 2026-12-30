package tui

import (
	"fmt"
	"strings"
	"time"
)

// The Chinese text uses the web app's words for the same things, such as 连接已失效 and 同步状态检查.
var zh = text{
	placeholder: "输入 / 查看命令",
	yesNo:       "Enter 确认 · Esc 取消",
	pageTitles:  [5]string{"主页", "日志", "任务", "访问", "命令"},

	phases:     [3]string{"正在启动", "运行中", "正在关闭"},
	startSteps: [3]string{"正在打开数据库…", "正在启动各项服务…", "正在打开端口…"},
	stopSteps:  [4]string{"正在等待请求完成…", "正在停止任务…", "正在关闭后台浏览器和模型…", "正在关闭数据库…"},
	stopAgain:  "再次输入 /quit 立即退出",
	portMoved: func(wanted, port int) string {
		return fmt.Sprintf("端口 %d 已被占用，改用 %d", wanted, port)
	},
	since: func(clock string, up time.Duration) string {
		return clock + " 启动 · 已运行 " + spanZH(up)
	},
	connection: [3]string{"未连接", "已连接", "连接已失效"},

	libraryDown: "无法打开数据库",
	libraryFix:  "请在网页的设置中选择其他文件夹。",
	problems: [4]string{
		"该文件不是有效的 PostPock 数据库。",
		"它位于网络驱动器上，PostPock 无法使用。",
		"PostPock 无法读写这个文件夹。",
		"无法打开这个文件夹。",
	},
	apiOnly: "仅 API 模式",
	webReasons: [3]string{
		"postpock.exe 旁没有 frontend 文件夹，无法打开网页。",
		"frontend 文件夹中没有 index.html，无法打开网页。",
		"无法读取 frontend 文件夹：",
	},

	library: "数据库", access: "访问", engine: "推理引擎", platforms: "平台",
	postsBy: func(posts, authors int) string {
		return number(authors) + " 位作者 · " + number(posts) + " 篇文章"
	},
	filesSize:     func(files int, size string) string { return number(files) + " 个文件 · " + size },
	counting:      "正在统计占用空间…",
	reach:         [2]string{"仅限本机", "本机和局域网"},
	reachAfter:    [2]string{"重启后仅限本机", "重启后开放局域网"},
	password:      [2]string{"未设置密码", "已开启密码登录"},
	mcp:           [2]string{"MCP 已关闭", "MCP 已开启"},
	engineMissing: "缺少 ONNX Runtime",
	noModel:       "未载入模型",
	inUse:         "使用中",
	idle:          func(d time.Duration) string { return "空闲 " + spanZH(d) },

	tasks: "任务", noTasks: "当前没有任务", canceled: "已取消",
	running: "进行中", waitingTasks: "排队中", finished: "已结束",
	listSep: "、",
	taskCounts: func(running, queued int) string {
		var parts []string
		if running > 0 {
			parts = append(parts, fmt.Sprintf("%d 个进行中", running))
		}
		if queued > 0 {
			parts = append(parts, fmt.Sprintf("%d 个排队中", queued))
		}
		return strings.Join(parts, " · ")
	},
	moreTasks: func(n int) string { return fmt.Sprintf("还有 %d 个任务 · /tasks", n) },
	types: map[string]string{
		"status-check": "同步状态检查", "sync": "同步", "update-check": "更新检查", "ingest": "保存文章",
		"import": "导入文章",
		"index":  "索引", "export": "导出", "model-download": "下载模型",
		"gpu-check": "GPU 环境检查", "gpu-install": "下载 GPU 推理依赖", "gpu-remove": "删除 GPU 推理依赖",
		"snapshot-create": "创建快照", "snapshot-load": "载入快照",
		"snapshot-export": "导出快照", "snapshot-import": "导入快照",
	},
	stages: map[string]string{
		"checking":   "检查 GPU 环境",
		"connecting": "检查连接", "listing": "获取文章列表", "comparing": "比对本地记录",
		"trial": "试读", "downloading": "下载中", "waiting": "等待平台恢复",
		"preparing": "准备文件", "extracting": "提取文档文字", "indexing": "建立索引",
		"importing-posts": "导入文章",
		"loading-model":   "载入模型", "indexing-text": "索引文本", "indexing-images": "索引图片",
		"planning": "规划压缩包", "verifying": "校验文件", "installing": "安装中", "clearing": "清理旧文件",
		"scanning": "检查更改", "writing": "写入快照", "loading": "恢复文件",
		"packing": "打包快照", "reading": "读取文件", "importing": "导入快照", "committing": "提交",
	},
	results: map[string]string{
		"available": "{n} 张显卡可用",
		"indexed":   "已索引 {n} 项",
		"saved":     "已保存 {n} 篇", "updated": "更新了 {n} 篇", "skipped": "跳过 {n} 篇", "kept": "{n} 篇因本地修改而保留",
		"failed": "{n} 项失败", "synced": "{n} 篇已同步", "unsynced": "{n} 篇未同步", "unavailable": "{n} 篇无法获取",
		"status-check.updated": "{n} 篇有更新",
		"update-check.updated": "{n} 篇有更新", "unchanged": "{n} 篇无变化", "hidden": "{n} 篇平台上已不可见",
		"missing": "{n} 篇本地不存在", "posts": "{n} 篇文章", "files": "{n} 个文件", "bytes": "{n}",
		"changes": "{n} 项更改", "snapshots": "{n} 个快照",
	},
	errors: map[string]string{
		"modelRuntime": "ONNX Runtime 不可用",
		"notConnected": "{platform} 未连接", "connectionExpired": "{platform} 连接已失效",
		"network": "无法访问网络", "challenge": "{platform} 要求额外验证",
		"incomplete": "无法识别平台数据", "accountChanged": "平台账号已更换",
		"browserWindow": "无法启动浏览器", "driverDownload": "无法准备浏览器驱动", "browserMissing": "找不到浏览器",
		"gone": "内容已删除", "noAccess": "当前账号无权查看", "fileUnavailable": "无法获取文章文件",
		"rateLimited": "{platform} 限制了请求频率", "diskFull": "磁盘空间不足",
		"checksum": "文件校验失败", "modelGone": "索引模型已被删除",
		"modelMemory": "内存不足以载入模型", "modelMissing": "没有可用的索引模型",
		"gpuUnavailable": "GPU 不可用", "nothingSaved": "没有保存任何文章",
		"nothing": "自上一个快照以来没有更改", "busy": "PostPock 正忙",
		"switching": "正在切换数据库", "databaseUnavailable": "数据库无法打开",
		"internal": "意外错误 · 详见 /log", "conflict": "内容已被修改", "notFound": "目标已不存在",
		"invalid": "请求不合法", "tooLarge": "内容超出大小限制",
	},
	units:   [5]string{"", "篇", "个文件", "", "位作者"},
	unitSep: " ",
	andMore: func(names string, _, total int) string { return fmt.Sprintf("%s 等 %d 位作者", names, total) },
	authors: func(n int) string { return number(n) + " 位作者" },
	queued: func(place int) string {
		if place <= 1 {
			return "排队中 · 下一个"
		}
		return fmt.Sprintf("排队中 · 第 %d 位", place)
	},
	waiting: func(platform, clock string) string { return "等待 " + platform + " 恢复 · " + clock },
	left:    func(d time.Duration) string { return "还需 " + spanZH(d) },
	startedAt: func(clock string, ago time.Duration) string {
		if ago < time.Minute {
			return clock + " 开始"
		}
		return clock + " 开始 · 已进行 " + spanZH(ago)
	},
	ranFrom: func(clock string, took time.Duration) string { return clock + " 开始 · 用时 " + spanZH(took) },
	ago: func(at, now time.Time) string {
		switch d := now.Sub(at); {
		case d < 45*time.Second:
			return "刚刚"
		case d < time.Hour:
			return fmt.Sprintf("%d 分钟前", int(d.Minutes()+0.5))
		case sameDay(at, now):
			return at.Format("15:04")
		}
		return at.Format("1月2日 15:04")
	},
	thePlatform: "平台",

	levels:     [4]string{"调试", "信息", "警告", "错误"},
	levelWidth: 4,
	levelFrom: func(i int) string {
		return [4]string{"全部日志", "信息及以上", "警告和错误", "仅错误"}[i]
	},
	noLog: "还没有日志",
	below: func(n int) string {
		if n == 0 {
			return "↓ End 回到最新"
		}
		return fmt.Sprintf("↓ %d 条新日志 · End", n)
	},

	addresses: "访问地址", thisComputer: "本机", scan: "用手机扫码打开",
	network: "局域网", noNetwork: "没有找到可用的网络连接。", passwordTitle: "密码登录",
	networkState: [2]string{
		"已关闭：只有本机可以打开 PostPock。",
		"已开启：同一网络中的手机、平板和电脑都可以打开 PostPock。",
	},
	networkAfter: [2]string{"重启 PostPock 后关闭。", "重启 PostPock 后开启。"},
	networkHint:  [2]string{"/server on", "/server off"},
	passwordState: [2]string{
		"未开启：能访问 PostPock 的人都可以直接打开。",
		"已开启：每台设备都需要输入密码。",
	},
	mcpState: [2]string{"已关闭", "已开启"},
	mcpHint:  [2]string{"/mcp on", "/mcp off"},

	keysHome:      "/help 帮助 · Ctrl+C 退出",
	keysLog:       "↑↓ PgUp PgDn 滚动 · End 最新 · Esc 主页",
	keysScroll:    "↑↓ PgUp PgDn 滚动 · Esc 主页",
	keysAccess:    "↑↓ 切换地址 · Esc 主页",
	commandsTitle: "命令",
	keysTitle:     "按键",
	keys: [][2]string{
		{"/", "开始输入命令，菜单随输入筛选"},
		{"Tab", "补全命令"},
		{"Enter", "执行"},
		{"↑ ↓", "在菜单中选择、滚动页面，或查看之前输入过的命令"},
		{"PgUp PgDn", "翻页"},
		{"Home End", "跳到最早或最新的日志"},
		{"Esc", "清空输入，或返回主页"},
		{"Ctrl+C", "退出 PostPock"},
	},
	commandDesc: map[string]string{
		"help": "查看全部命令和按键", "home": "返回主页", "log": "查看日志，可指定最低级别",
		"tasks": "查看进行中、排队中和已结束的任务", "access": "查看访问地址、服务器模式、密码和 MCP",
		"open": "在浏览器中打开 PostPock", "server": "开关服务器模式，重启后生效",
		"mcp": "开启或关闭 MCP 服务", "reset_pwd": "关闭密码登录并结束所有网页会话",
		"quit": "退出 PostPock",
	},
	argNames: map[string]string{"log": "级别"},
	argDesc: map[string]string{
		"log debug": "全部日志", "log info": "信息及以上", "log warn": "警告和错误", "log error": "仅错误",
		"server on": "重启后开放局域网访问", "server off": "重启后仅限本机访问",
		"mcp on": "开启 MCP", "mcp off": "关闭 MCP",
	},
	unknown: func(line string) string { return "没有命令“" + line + "” · 输入 /help 查看全部命令" },
	usage: func(name string, args []string) string {
		if name == "log" {
			return "用法：/log，或 /log 加上 " + strings.Join(args, "、") + " 之一"
		}
		return "用法：/" + name + " " + strings.Join(args, " 或 /"+name+" ")
	},
	failed:        func(err string) string { return "失败：" + err },
	notYet:        "PostPock 还没有开始监听",
	opened:        "已在浏览器中打开",
	noPassword:    "当前没有设置密码",
	serverAlready: [2]string{"服务器模式已经设为关闭", "服务器模式已经设为开启"},
	serverSaved:   [2]string{"服务器模式将在重启后关闭", "服务器模式将在重启后开启"},
	serverKept:    [2]string{"服务器模式保持关闭", "服务器模式保持开启"},
	mcpAlready:    [2]string{"MCP 已经关闭", "MCP 已经开启"},
	mcpDone:       [2]string{"MCP 已关闭", "MCP 已开启"},
	askReset:      "关闭密码登录并结束所有网页会话？",
	resetDone:     "已关闭密码登录，所有网页会话已结束",
	askQuit:       "退出 PostPock？",
	askQuitTasks: func(n int) string {
		return fmt.Sprintf("还有 %d 个任务未完成，退出会中断它们。退出 PostPock？", n)
	},
}

// spanZH writes a duration the way people say it: 45 秒、3 分钟、2 小时 14 分、3 天 2 小时.
func spanZH(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d 秒", max(0, int(d.Seconds())))
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟", int(d.Minutes()))
	case d < 24*time.Hour:
		if m := int(d.Minutes()) % 60; m > 0 {
			return fmt.Sprintf("%d 小时 %d 分", int(d.Hours()), m)
		}
		return fmt.Sprintf("%d 小时", int(d.Hours()))
	}
	if h := int(d.Hours()) % 24; h > 0 {
		return fmt.Sprintf("%d 天 %d 小时", int(d.Hours())/24, h)
	}
	return fmt.Sprintf("%d 天", int(d.Hours())/24)
}
