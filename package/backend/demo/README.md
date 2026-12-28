# PostPock 登录演示

独立的 Windows 命令行程序。只需要本机 Chrome 或 Edge，首次连接会准备 Playwright 驱动。无需启动 React、Python 或其他 PostPock 服务。

## 首次使用

在 `package/backend/demo` 目录运行 `.\postpock-demo.exe`。如果从源码开始，先按下方步骤构建。

1. 输入 `1` 登录 Fanbox，或输入 `2` 登录 X。
2. 在新开的专用窗口完成官网登录、验证码和二次验证。Fanbox 完成 Pixiv 登录后，请回到 Fanbox 首页。X 登录后请进入首页。
3. 回到终端按回车确认「我已登录」。输入 `q` 再回车可取消本次尝试。
4. 程序会请求关闭这个专用窗口。如果出现关窗提示，请手动关闭该专用窗口及其弹窗。窗口退出后，Playwright 只启动一次校验浏览器，默认使用无头模式，在同一会话里确认身份、读取名单并保存结果。
5. 重启后输入 `3` 刷新 Fanbox，或输入 `4` 刷新 X，验证保存的会话可以复用。`5` 和 `6` 可以离线看名单，`7` 和 `8` 可以断开对应平台的本地连接。

登录等待上限为 10 分钟。遇到验证码、访问限制或登录限制时请按平台提示处理。演示程序不会代填账号密码，也不会自动反复提交登录。

## 构建与运行

在 Windows 上使用 Go 1.26 和支持 CGO 的 GCC 工具链。以下命令在本目录的 PowerShell 执行。

```powershell
go build -tags sqlite_fts5 -trimpath -ldflags "-s -w" -o postpock-demo.exe .
.\postpock-demo.exe
```

也可以直接运行 `go run -tags sqlite_fts5 .`。如需提前准备驱动，执行 `.\postpock-demo.exe setup`。程序使用系统已安装的 Chrome 或 Edge，不下载浏览器。

## 单独执行命令

```powershell
.\postpock-demo.exe login fanbox
.\postpock-demo.exe login x
.\postpock-demo.exe status
.\postpock-demo.exe authors fanbox
.\postpock-demo.exe refresh x
```

- `login` 每次都使用新的临时配置，可用来切换账号。同一平台在一个数据目录中保留一个账号。
- `status` 和 `authors` 只读本地数据，反映上次检查结果。`refresh` 在线复用会话并更新名单。
- `disconnect x` 或 `disconnect fanbox` 立即删除该平台在演示数据库内的会话和名单。此操作不会退出其他浏览器的账号。
- 选项放在命令之前。`-browser` 支持 `auto`、`chrome` 和 `msedge`。自动选择时优先使用受支持的 Windows 默认浏览器，刷新时优先使用上次登录的浏览器。
- `-headed` 让登录后的校验和刷新名单使用有界面浏览器。普通登录窗口不受此选项影响。此设置只对本次启动生效。
- `-proxy` 接受不含账号密码的 HTTP、HTTPS 或 SOCKS5 代理地址。只用于这次运行的浏览器，不修改系统设置，不影响驱动下载。
- 默认数据库为当前工作目录的 `data\connections.sqlite`。从不同目录启动时可以通过 `-data-dir` 指向同一目录。

```powershell
.\postpock-demo.exe -browser chrome login fanbox
.\postpock-demo.exe -browser msedge -proxy http://127.0.0.1:7890 login x
.\postpock-demo.exe -data-dir D:\PostPockDemo\data status
```

## X 登录成功后首页返回 HTTP 403

同一个网络出口下，普通浏览器能打开 X 首页，无头浏览器仍可能收到空白的 HTTP 403。此时 Chromium 可能同时报告 `net::ERR_HTTP_RESPONSE_CODE_FAILURE`。程序会优先显示主文档的 HTTP 状态和失败页面，保留已保存的会话及名单。

先在原来运行 demo 的目录下执行以下命令。已连接时选 `4` 刷新 X，首次登录或换号选 `2`。校验窗口会自动访问个人资料和关注页，请等待窗口自行关闭。

```powershell
.\postpock-demo.exe -headed
```

如果之前使用了 `-data-dir`、`-browser` 或 `-proxy`，请沿用原来的值。若有界面模式依然收到 403，请按网站提示检查访问限制或验证要求。遇到 `net::ERR_TUNNEL_CONNECTION_FAILED` 等网络错误时，检查代理地址及连接状态。程序不会自动轮换代理或重复登录。

## 登录与数据边界

- Fanbox 从当前用户的首页信息确认身份，分别翻页读取关注和赞助名单，按 `creatorId` 合并并保留两个来源。
- X 从首页响应和账号导航确认身份。部分页面直接打开关注页时已包含首屏内容，只有后续翻页才发出接口请求。遇到这种布局时，程序从站内导航依次进入个人资料和关注页，以便从第一页开始读取 `followingQuery`。两种布局均核对名单归属、按用户 ID 去重并检查结束标记，忽略不可用账号。结果范围限于网页实际返回的账号。
- 登录阶段使用新建的专用配置，不读取日常浏览器目录。程序仅向本次启动的浏览器进程请求正常关窗。正常结束时清理临时目录。若窗口始终未退出，程序会提示残留目录，关窗后请清理该目录。
- 只保留对应平台域名范围内的 Cookie 和网页本地存储。账号、作者名单和会话一起使用当前 Windows 用户的 DPAPI 加密，以一条 SQLite 记录原子写入。不要分享数据库或临时配置。换电脑或 Windows 用户后通常需要重新登录。
- 新登录失败、网络中断、名单不完整或限流时保留旧记录。只有复用旧会话时平台明确返回未登录才会标记失效。HTTP 403 单独报告访问限制。
- 本演示依赖网站当前页面及其响应结构，站点改版可能影响识别。未实现投稿下载、远程登录或多账号并行。

## 测试

```powershell
go test -tags sqlite_fts5 ./...
go vet -tags "sqlite_fts5 integration windowtest" ./...
.\postpock-demo.exe setup
go test -tags "sqlite_fts5 integration" -run TestBrowserLoginFlow -count=1 -v .
go test -tags "sqlite_fts5 windowtest" -run TestManualHandoff -count=1 -v .
```

集成测试用真实浏览器运行拦截后的模拟页面，涵盖两种 X 导航和分页方式、登录、凭证复用、空白 403、网络超时、限流和过期。可设置 `$env:POSTPOCK_TEST_HEADED='1'` 测试有界面校验。窗口测试会短暂打开一个普通浏览器窗口，访问本机测试页并自动关闭，随后验证无头浏览器能恢复测试标记且临时目录已清理。两项测试均使用临时目录和模拟数据，不需要平台账号。可用 `$env:POSTPOCK_TEST_BROWSER='chrome'` 或 `'msedge'` 指定测试浏览器。
