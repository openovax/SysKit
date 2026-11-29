# SysKit 真机验收记录（2026-11-29）

本文记录一次对本机（macOS）全部 CLI 与桌面功能的真机验证：跑了什么、怎么对账、
发现了什么、修了什么，以及哪些现象确认不是缺陷。

## 环境

| 项目 | 值 |
| --- | --- |
| 系统 | macOS，`darwin/amd64` |
| Go | `go1.27.3` |
| 机器规模 | 约 560–580 进程；17 个 TCP 监听端口；7 个 UDP 端口；80–140 条 TCP 连接 |
| 账号 | 普通用户（非 root），系统进程的指标多数不可读 |
| 代码 | 分支 `dev`，工作区含未提交改动 |

## 自动化验证

| 检查 | 命令 | 结果 |
| --- | --- | --- |
| 格式 | `gofmt -l ./cmd ./internal` | 无输出 |
| 编译 | `go build ./...` | 通过 |
| 静态检查 | `go vet ./...` | 通过 |
| 单元测试 | `go test ./...` | 全部包通过 |
| 竞态 | `go test -race ./internal/desktopui ./internal/service ./internal/cli` | 通过 |
| 交叉编译 | `GOOS=linux/windows/darwin GOARCH=amd64 CGO_ENABLED=0 go build ./...` | 三个平台均通过 |

真机驱动测试（读取运行它的机器，默认跳过）：

```bash
SYSKIT_REAL=1 go test ./internal/desktopui -run TestRealMachineDrive -count=1 -v
```

它用真实的 `app.Container`、`desktop.Controller` 和与窗口相同的视图，覆盖：
概览统计、进程搜索 / 点表头排序 / 选中行详情 / 终止确认后取消、端口页、网络页、
按已打开文件查持有者、按 PID 查句柄、主题切换、更新弹窗文案、中英文切换。
本机实测：约 570 个进程、17 个 TCP 端口、7 个 UDP 端口、约 80 条连接、文件与句柄查询均返回真实数据。

截图渲染（不启动窗口）：

```bash
SYSKIT_SCREENSHOTS=/tmp/shots go test ./internal/desktopui -run TestRenderScreenshots -count=1
SYSKIT_SCREENSHOTS=/tmp/shots-zh SYSKIT_SCREENSHOTS_LANG=zh-Hans \
  go test ./internal/desktopui -run TestRenderScreenshots -count=1
```

## CLI 功能与实测

| 功能 | 命令 | 实测 |
| --- | --- | --- |
| 版本 | `syskit version [--json]` | 正确（dev、go1.27.3、darwin/amd64） |
| 环境自检 | `syskit doctor` | 进程/网络/文件/句柄扫描均 ok；能力与提权提示正确 |
| 概览 | `syskit overview` | 计数、网络累计量与速率、Top CPU/内存、按应用的磁盘与网络排行（JSON 里另有按应用的 CPU/内存排行） |
| 进程列表 | `syskit process list` | 约 570 行；`--name` 过滤生效 |
| 进程详情 | `syskit process info <pid>` | 字段完整；无权限进程的指标显示 `unknown` |
| 进程搜索 | `syskit process search <text>` | 与窗口搜索同一套匹配规则 |
| 端口 | `syskit port list` / `syskit port <n>` | `--protocol all/tcp/udp`、`--port`、`--search` 均生效 |
| 连接 | `syskit network connections` | 已建立 / 关闭中的连接；`--search` 生效 |
| 文件持有者 | `syskit file owners <path>` | 文件、目录、符号链接、`/dev/null` 均正确 |
| 进程打开的文件 | `syskit file list <pid>` | 与 `lsof -p` 逐 fd 一致 |
| 进程句柄 | `syskit handle list <pid>` | 文件 / socket / 管道等类型正确 |
| 补全 | `syskit completion bash\|zsh\|fish\|powershell` | 四种脚本均生成 |

输出格式：

- `--json`：带 `data`、`collected_at`、`source`、`complete`，部分结果带 `warnings`，
  例如 `file owners` 在无法读取部分进程时 `complete=false` 并列出原因。
- `--csv`：表头与 JSON 字段名对应；内嵌换行的单元格正确加引号（物理行数 > 记录数）。
- `--json --csv` 同时使用报错退出 1。

退出码实测：

| 场景 | 退出码 |
| --- | --- |
| 成功 / 无监听端口的负答案 | 0 / 5 |
| 用法错误、非法参数、非法 PID/端口/协议 | 1 |
| 权限不足 / 平台不支持 / GUI 启动参数错误 | 2 / 3 / 2（代码映射；本轮实机触发的是 GUI 参数错误） |
| 超时或被取消 | 4 |
| 进程不存在、端口无监听 | 5 |
| 采集失败（`collectionError`） | 6 |

## 与系统工具对账

| 对照 | 方法 | 结果 |
| --- | --- | --- |
| 监听端口 | `syskit port list` vs `lsof -nP -iTCP -sTCP:LISTEN -iUDP` | 唯一（协议, 端口）集合 **24/24 完全一致** |
| 进程 fd | `file list` + `handle list` vs `lsof -p <pid>` | fd 一一对应，含 `/dev/null`、目录 fd 与只读标志 |
| 访问模式 | `lsof` 的 `r` / `w` / `u` | 与 `read` / `write` / `read-write` 一致 |
| 连接 | `syskit network connections` vs `netstat -an -p tcp` | 同一量级；差异来自两次扫描间的 TIME_WAIT 与连接抖动 |
| 按应用网络量 | 概览的应用合计 vs `nettop -P -L 1 -x` 对应 PID 行相加 | 一致（同一时刻误差在正常增长范围内） |

## 桌面功能与实测

- 6 个页面在真实窗口中渲染正常（中文、英文各一套截图）：概览、进程、端口、网络、文件、设置。
- 概览卡片：进程 / TCP 端口 / UDP 端口 / 连接四张小卡等宽等高；CPU、内存、磁盘、网络
  四张排行卡一律按应用统计（含子进程，名字旁的 `· N` 是合计覆盖的进程数），
  卡下不再有说明行。
- 进程页：搜索、点表头排序（再次点击反向）、选中行查看详情、终止确认对话框（取消不动作）。
- 端口页：按应用分组、展开/折叠、同一应用下无端口的子行有明确说明。
- 文件页：三种问法（谁占用了路径 / 进程打开了什么 / 进程持有哪些句柄），
  查询失败时显示“无法回答”而不是“请先提出查询”。
- 设置页：明暗主题、语言（中/英）、自动刷新与间隔；`tab`、窗口尺寸、主题、语言在退出时写回配置。
- 启动参数：`--page`、`--file`、`--pid`、`--help`；非法页面 / PID / 未知参数给出明确信息并退出 2。
- 退出：窗口关闭按钮在有托盘时收起到托盘；托盘 Quit、Cmd-Q、SIGINT、SIGTERM 走同一条退出路径并真正结束进程。
- 更新检查：未配置更新源时，弹窗如实说明，而不是假装已经是最新版。
- 详情卡（点击行内的 PID、名称、路径、端口、地址等文字弹出）：一次点击只弹出一张卡，
  卡贴着被点的那一行；再点同一处、按 Esc 或点别处都会关闭。6 个页面逐一验证，
  包括同一值出现在多行的情况（文件页同一路径被两个进程持有、网络页 12 条连接共用
  `127.0.0.1:7890`、端口页 `*:53` 的 TCP 与 UDP 两行、进程页 4 个同名
  `chrome_crashpad_handler`）：都只有一张卡，且卡里是所点那一行的数据（PID、远端地址等）。

## 本轮发现并修复的问题

| 问题 | 影响 | 修复 |
| --- | --- | --- |
| 关闭按钮“收起到托盘”会阻止所有退出 | 托盘 Quit、Cmd-Q、SIGINT、SIGTERM 都无法退出，进程带托盘图标残留 | `cmd/syskit-gui/main.go`：`OnBeforeQuit` 置退出标记、`OnQuitCanceled` 复位，`hidesOnClose` 区分“关闭按钮”和“退出时的关闭”；单测 `TestAQuitIsNotTakenForTheCloseButton` |
| 分组结束提示拼接错误 | 出现 `Chrome: 3 Process · 1 That process belongs to another user.` | `internal/i18n`（`GroupEnded/GroupRefused/GroupFailed`，中英）+ `kill.go:groupResult`；测试 `TestTheGroupResultReadsAsASentence` |
| 分组命令拼错子命令静默成功 | `syskit process bogus` 打印帮助并退出 0，脚本会误判为成功 | `internal/cli/root.go:group()` 统一构造，未知子命令报 `unknown command …` 并退出 1；测试 `TestAMistypedGroupCommandIsAnError` |
| 配置注释与默认值矛盾 | `AutoRefresh` 注释写“默认关”，实际默认开 | `internal/config/config.go` 注释修正，魔法数字改用 `DefaultRefreshInterval` |
| darwin 文件访问权限标签颠倒 | `read` 显示为 `write` 等，误导判断 | `internal/platform/darwin/resources.go:darwinAccess`；真实 fd 与 `lsof` 对齐 |
| 进程不存在的错误信息含糊 | 用户看不出是进程没了还是扫描失败 | `mapProcError` / `ProcFSProvider` / windows 统一为 `process not found: PID <n>: no such process` |
| 失败的查询显示“请先提出查询” | 与真实状态相反 | `desktopui.emptyForQuery` 按当前段落状态显示“无法回答”；中英文文案 |
| 点击文字弹出的详情卡，遇到相同的值会一次弹出多张 | 多个进程持有同一路径、多个连接共用同一地址、同一端口号出现多行时，点一次会同时弹出几张一模一样的卡，叠在一起遮住列表 | `copyableText` 增加 `cell` 参数，卡片的标识从“值”改为“行”（`value:<行键>:<字段>:<值>`），端口页用端口树节点键，概览排行榜的键里带上 PID；12 处调用一并改过。测试 `TestOneCardOpensForTheRowClickedWhenTwoRowsShareTheValue`、`TestOneCardOpensForTheRowClickedWhenTwoProcessesShareTheName`（把 `cell` 从键里去掉，两条测试立刻报 `a click added 2 showings … want one card`） |

## 确认不是缺陷的现象

- **1970 年启动时间**：本机 VM 启动时时钟接近 epoch，`p_starttime` 确实是 1970，
  `ps -o lstart` / `etime` 与之一致，属环境因素。
- **端口树中“无端口”子行**：同一应用的部分进程不持有端口，保留子行是为了完整展示分组，
  `BuildPortTree` 中已有说明。
- **`file owners` 的部分警告**：普通用户读不到约 200 个系统进程，结果标注 `complete=false`
  并在 stderr 说明；这是“在能读到的范围内没有持有者”，不是扫描失败。
- **CLI 概览中的网络累计量是原始字节**：与 `RSS_BYTES` 等列风格一致，JSON 保留精确值。
- **`syskit-gui` 自身出现在 CPU 排行里**：自动刷新开启时（默认 2s）可见窗口约占单核 8%–18%，
  配置注释中已评估；窗口隐藏或退到后台时暂停采集，实测空闲为 0%。
- **`--port 0` 返回空表**：0 是有效的过滤值；`syskit port 0` 作为单端口问询才以 5 退出。
- **按应用网络量小于整机总量**：`nettop` 只能归因到进程的流量，内核、VPN 隧道等不计入；
  卡片说明中同时给出整机累计量，二者不相等是正常的。

## 已知限制

- 桌面端导出 CSV 走系统保存对话框，无法在无头环境自动化；导出层与 CLI 共用，
  表头、引号与换行规则已在 CLI 侧验证。
- 无法在 Windows / Linux 真机验证；这两个平台仅做了交叉编译检查。
- 更新检查依赖构建时配置的更新源，本构建未配置。
- 点击后弹出详情卡的那些值，在 macOS 辅助功能树里没有名字：表行中的按钮 `name` 为空，
  端口页的树只暴露到单元格一层。VoiceOver 因此无法按名字找到「端口 443」这类值
  （鼠标与键盘操作不受影响）。属于 MyGo 的辅助功能桥接：只在 `Label(...)` 上取名，
  不会从按钮里的文字取名。
