# PostPock 登录与 X 文章同步演示

Windows 命令行程序。运行时需要本机 Chrome 或 Edge，无需启动 PostPock 主程序或网页。可执行文件放在本目录时会优先使用相邻 `../bin` 中已安装的配套 Playwright 驱动和媒体工具，缺少驱动时会尝试安装。

## 用真实 X 账号测试有界面模式

在 `package/backend/demo` 目录运行 `.\postpock-demo.exe -headed`。需要代理时，将 `-proxy http://127.0.0.1:7890` 换成实际地址并加到启动选项中。

1. 确认菜单顶部显示“有界面”。没有连接时输入 `2`，按下方登录步骤操作。已连接时可直接获取文章列表，关注名单过期可先用 `4` 刷新。
2. 输入 `9`，选择关注名单中的编号或输入 `@用户名`。日期可填 `7`、`30`、`all`（全部可列出的历史）或 `since`（上次获取以来，首次会读全部）。回车默认最近 30 天，含今天。
3. 等待程序核对账号、作者和时间线。菜单标题带“X 首次获取 v3”的版本会用关注名单中的作者 ID 核对首屏。缺少单独的资料响应时，程序也可以通过时间线确认作者。若窗口自动切到“媒体”再回到“帖子”，请等待它自行操作和关闭。首次获取可能保存作者资料图片，文章媒体等选中后再下载。获取失败会保留旧列表。
4. 列表按时间倒序，每页 15 篇。用 `n`、`p` 翻页。先挑一篇未同步、带图片的文章，输入左侧序号并回车。多篇可输入 `1,3`。直接回车不拉取。限定日期时会合并到旧列表，所以列表里可能还有以前获取的文章。
5. 保存成功后会显示“已同步”、本地正文和媒体文件路径。输入 `0` 可以离线查看已保存文章。再用 `9` 获取同一作者的列表，确认已拉取的条目仍显示已同步。
6. 按 `h` 切换模式，保持浏览器、网络、作者和时间范围一致再试。每次获取和拉取均固定在所选模式，不会自动回退。若要比较两种模式的首次获取，请分别用新的 `-data-dir` 登录。

若再次出现“平台返回的内容不完整”，请记录浏览器模式、最后成功的阶段、已读页数和“错误详情”。反馈时请隐去账号、作者、文章内容和路径，不要发送 Cookie、数据库或完整的网络请求。

## 首次使用

在 `package/backend/demo` 目录运行 `.\postpock-demo.exe`。如果从源码开始，先按下方步骤构建。

1. 输入 `1` 登录 Fanbox，或输入 `2` 登录 X。
2. 在新开的专用窗口完成官网登录、验证码和二次验证。Fanbox 完成 Pixiv 登录后，请回到 Fanbox 首页。X 登录后请进入首页。
3. 回到终端按回车确认「我已登录」。输入 `q` 再回车可取消本次尝试。
4. 程序会请求关闭这个专用窗口。如果出现关窗提示，请手动关闭该专用窗口及其弹窗。窗口退出后，Playwright 只启动一次校验浏览器，默认使用无头模式，在同一会话里确认身份、读取名单并保存结果。
5. 重启后输入 `3` 刷新 Fanbox，或输入 `4` 刷新 X，验证保存的会话可以复用。`5` 和 `6` 可以离线看名单，`7` 和 `8` 可以断开对应平台的本地连接。

登录等待上限为 10 分钟。遇到验证码、访问限制或登录限制时请按平台提示处理。演示程序不会代填账号密码，也不会自动反复提交登录。

## 构建与运行

在 Windows x64 上使用 Go 1.27.5 和支持 CGO 的 GCC 工具链。源码通过 `replace postpock => ..` 直接引用后端，构建时请保留父目录源码。以下命令在本目录的 PowerShell 执行。

```powershell
$env:CGO_ENABLED = '1'
$tags = 'sqlite_fts5,sqlite_vec1,sqlite_dbstat'
go build -tags $tags -trimpath -ldflags "-s -w" -o postpock-demo.exe .
.\postpock-demo.exe -headed
```

也可以直接运行 `go run -tags $tags . -headed`。如需提前准备驱动，执行 `.\postpock-demo.exe setup`。程序使用系统已安装的 Chrome 或 Edge，不下载浏览器。

## 单独执行命令

```powershell
.\postpock-demo.exe login fanbox
.\postpock-demo.exe login x
.\postpock-demo.exe status
.\postpock-demo.exe authors fanbox
.\postpock-demo.exe refresh x
.\postpock-demo.exe -headed list x 1 30
.\postpock-demo.exe posts x 1
.\postpock-demo.exe -headed pull x 1 1234567890
.\postpock-demo.exe posts x 1 1234567890
```

- `login` 每次都使用新的临时配置，可用来切换账号。同一平台在一个数据目录中保留一个账号。
- `status` 和 `authors` 只读本地数据，反映上次连接的结果。`refresh` 在线复用会话并更新名单。
- 示例中的 `1` 是作者编号，也可写成带引号的 `'@用户名'`。`list` 在线获取文章列表，`pull` 后跟列表里的真实文章 ID，多篇用空格分隔。`posts` 查看本地文章列表，带文章 ID 时回读正文。命令行使用文章 ID，交互菜单使用序号。
- `disconnect x` 或 `disconnect fanbox` 立即删除该平台在演示数据库内的会话和名单。此操作不会退出其他浏览器的账号。
- 选项放在命令之前。`-browser` 支持 `auto`、`chrome` 和 `msedge`。自动选择时优先使用受支持的 Windows 默认浏览器，刷新时优先使用上次登录的浏览器。
- `-headed` 让登录校验、名单刷新、获取列表和拉取都使用有界面浏览器。普通登录窗口始终显示。设置只对本次启动生效。
- `-proxy` 接受不含账号密码的 HTTP、HTTPS 或 SOCKS5 代理地址。浏览器和文章文件下载共用代理，不修改系统设置，不影响驱动下载。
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
- X 获取列表和拉取使用正式后端的连接器、同步任务、SQLite 和媒体存储。演示文章库按账号隔离，默认位于 `data\x-library\<账号摘要>\`。列表、正文和媒体按普通文章库格式保存在本机，未加密。不会读写主程序的登录记录或文章库。断开连接不会删除已下载内容。
- 仅从当前 X 关注名单选作者，按文章选择拉取。X 时间线只能列出平台提供的部分历史。演示程序只保存还没有的文章，不获取已保存文章的更新。Fanbox 仍仅支持连接与名单。

## 测试

```powershell
$tags = 'sqlite_fts5,sqlite_vec1,sqlite_dbstat'
go test -tags $tags ./...
go vet -tags "$tags,integration,windowtest" ./...
if (Test-Path ..\bin\dependence\playwright\1.64.1) {
    $env:PLAYWRIGHT_DRIVER_PATH = (Resolve-Path ..\bin\dependence\playwright\1.64.1).Path
}
.\postpock-demo.exe setup
foreach ($mode in '0','1') {
    $env:POSTPOCK_TEST_HEADED = $mode
    go test -tags "$tags,integration" -run '^TestBrowser' -count=1 -v .
}
go test -tags "$tags,windowtest" -run TestManualHandoff -count=1 -v .
```

`TestBrowserXSync` 用模拟页面检查只有作者 ID 和时间线的首屏、独立滚动分页、选择第二篇、正文和图片回读、再次获取列表、错误作者导致获取失败、保留旧列表和重开离线查看。文件请求也会在本机拦截。

集成测试用真实浏览器运行拦截后的模拟页面，涵盖两种 X 导航和分页方式、登录、凭证复用、空白 403、网络超时、限流和过期。可设置 `$env:POSTPOCK_TEST_HEADED='1'` 测试有界面校验。窗口测试会短暂打开一个普通浏览器窗口，访问本机测试页并自动关闭，随后验证无头浏览器能恢复测试标记且临时目录已清理。两项测试均使用临时目录和模拟数据，不需要平台账号。可用 `$env:POSTPOCK_TEST_BROWSER='chrome'` 或 `'msedge'` 指定测试浏览器。
