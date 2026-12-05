# SysKit

[English](README.md) | [简体中文](README.zh-CN.md)

[![CI](https://github.com/openovax/syskit/actions/workflows/ci.yml/badge.svg)](https://github.com/openovax/syskit/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/openovax/syskit?display_name=tag&sort=semver)](https://github.com/openovax/syskit/releases/latest)
[![Go](https://img.shields.io/badge/Go-1.27.4-00ADD8?logo=go&logoColor=white)](go.mod)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)
[![Platforms](https://img.shields.io/badge/platforms-macOS%20%7C%20Linux%20%7C%20Windows-lightgrey)](#平台支持)

**一套跨平台的系统查看工具，提供命令行与原生桌面窗口。**

SysKit 展示有哪些进程、谁占着某个端口、当前有哪些连接、某个进程打开了
哪些文件和句柄，以及在不额外提权的前提下能看到什么。Go 内核、只读的命令行
和一个原生桌面窗口共享同一套服务，支持 macOS、Linux 与 Windows。

![SysKit 概览](docs/images/zh/overview.png)

<sub>截图由测试套件用固定数据渲染，并非真实运行时的抓屏。</sub>

## 目录

- [功能](#功能)
- [安装](#安装)
- [快速开始](#快速开始)
- [截图](#截图)
- [命令行](#命令行)
- [桌面应用](#桌面应用)
- [配置](#配置)
- [平台支持](#平台支持)
- [安全与限制](#安全与限制)
- [架构](#架构)
- [开发](#开发)
- [参与贡献与安全](#参与贡献与安全)
- [许可证](#许可证)

## 功能

- **进程** —— 所有进程及其 CPU、内存、磁盘与连接数；可切换表格或父子树，
  支持搜索、排序和详情面板。桌面窗口可以结束当前用户自己拥有的进程，
  操作前会弹窗确认并写明是哪一个。
- **端口与连接** —— 监听中的 TCP/UDP 端口及其占用者，按程序与进程分组；
  有对端的连接单独列出，不和监听端口混在一起。
- **文件与句柄** —— 哪些进程打开着某个路径、某个进程打开了哪些文件，
  以及背后的文件描述符与句柄。Windows 上可以关闭其中一个句柄来解除占用。
- **概览** —— 计数、整机网络流量，以及 CPU、内存和磁盘占用最高的应用；
  子进程会并入启动它们的程序。
- **只读命令行** —— 过滤、JSON（带采集来源信息）与 CSV，退出码有文档；
  不结束进程、不关闭句柄、不解锁文件、不自我提权。
- **主机页** —— 以行或原始文本编辑系统 hosts 文件；保存时请求提权，
  先校验、保留备份，并拒绝覆盖读取后又被改动的文件。
- **SSH 工作台** —— 查看与生成密钥、带备份地编辑、把密钥绑定到主机块、
  配置免密登录、分步验证连接，以及运行本地、远程和动态隧道。
- **签名更新** —— 桌面应用从签名的发布清单更新，有增量包时只下增量，
  新版本在下次启动生效。

## 安装

每个 [Release](https://github.com/openovax/syskit/releases/latest) 都附带
预编译的应用与命令行：

| 平台 | 资产 |
| --- | --- |
| macOS（Apple Silicon / Intel） | `syskit-<版本>-darwin-arm64.dmg` / `-amd64.dmg` |
| Windows（x64 / arm64） | `syskit-<版本>-windows-amd64-setup.exe` / `-arm64-setup.exe` |
| Linux（x64 / arm64） | `.deb`、`.rpm` 与 `.tar.gz` 归档 |
| 命令行（全平台） | `syskit-cli-<版本>-<系统>-<架构>` |

macOS 打开磁盘映像，把 SysKit 拖进“应用程序”。Windows 安装器按当前用户
安装，并记住选择的目录；Linux 用包管理器安装 deb/rpm，或解压归档。命令行
是独立二进制，放到 `PATH` 中（Unix 上需要 `chmod +x`）。

发布包没有使用 Apple 或 Microsoft 证书签名：macOS 为 ad-hoc 签名，Windows
安装器未签名，系统可能在首次启动时要求确认。

### 用 `go install` 安装命令行

需要 Go 1.27.4 或更新版本：

```sh
go install github.com/openovax/syskit/cmd/syskit@latest
```

### 从源码构建

```sh
git clone https://github.com/openovax/syskit.git
cd syskit
make build          # bin/syskit
make gui            # bin/syskit-gui
make run-gui        # 构建并打开窗口
```

没有 `make` 时：

```sh
go build -o bin/syskit ./cmd/syskit
go build -o bin/syskit-gui ./cmd/syskit-gui
./bin/syskit-gui
```

桌面应用用 `make package` 打包；打上标签的版本由 **Release** 工作流构建。

## 快速开始

```sh
syskit doctor                    # 当前权限允许做什么
syskit overview                  # 计数、端口与应用排行
syskit process list --name node  # 查找进程
syskit port 8080                 # 谁占着 8080 端口
```

打开 SysKit 可在窗口中看到同样的数据。侧边栏有八个页面：概览、进程、端口、
网络、文件、主机、SSH、设置。

## 截图

| 进程 | 端口 |
| --- | --- |
| ![进程](docs/images/zh/processes.png) | ![端口](docs/images/zh/ports.png) |
| **网络** | **文件** |
| ![网络](docs/images/zh/network.png) | ![文件](docs/images/zh/files.png) |

## 命令行

```sh
syskit version                      # 这个构建是什么
syskit overview                     # 一页看完：计数、端口、进程和程序排行
syskit doctor                       # 当前权限允许做什么

syskit process list                 # 所有进程
syskit process list --csv           # 给表格软件用
syskit process list --name node     # 按名称、用户、可执行文件、命令行或 PID 过滤
syskit process search "3000"        # 给终端用的搜索框
syskit process info 1234            # 单个进程的全部字段

syskit port                         # 所有打开的端口及其占用者
syskit port 8080                    # 谁占着 8080 端口
syskit port list --protocol tcp --port 8080
syskit port list --search udp       # 在已采集的数据上过滤

syskit network connections          # 有对端的连接（监听端口在 port 里）

syskit file owners ./config.yaml    # 哪些进程打开着这个路径
syskit file list 1234               # 某个进程打开了哪些文件

syskit handle list 1234             # 某个进程的文件描述符和句柄
```

概览里的 `top_cpu_processes` 和 `top_memory_processes` 来自它的摘要扫描，只带
名称、PID 和占用量；用户、命令行、线程数和状态由 `syskit process info` 读取。

单次命令只读一次计数器，所以一次性输出里的 `cpu_percent` 是进程自启动以来的
平均值，而不是当前瞬间；磁盘与网络的每秒速率也没有上一次采样可相减。桌面窗口
会采样两次，显示的是两次采样之间的速率。

### 输出格式

每条列表命令都会打印给人看的表格，或用 JSON、CSV 给脚本用：

```sh
syskit process list --json
syskit port list --csv > ports.csv
syskit file owners ./config.yaml --json
```

CSV 的列只在 `internal/export` 中定义一次，桌面端的“导出”按钮写的是同一组
列：两边导出的文件打开方式完全一样。

JSON 会保留采集的来源信息，脚本因此能区分完整结果和部分结果：

```json
{
  "data": [ ... ],
  "collected_at": "2026-11-28T05:04:09Z",
  "source": "gopsutil/process",
  "complete": false,
  "warnings": ["partial result: process scan: 255× invalid argument"]
}
```

`warnings` 只在 `complete` 为 `false` 时出现。

### 退出码

| 退出码 | 含义 |
| --- | --- |
| 0 | 成功 |
| 1 | 用法错误或其他错误 |
| 2 | 权限不足 |
| 3 | 当前平台不支持 |
| 4 | 超时或已取消 |
| 5 | 未找到（进程不存在，或端口没有监听者） |
| 6 | 采集失败 |

## 桌面应用

窗口有八个页面。文件页回答关于“进程握着什么”的两个问题——打开的文件和
句柄；主机页编辑系统 hosts 文件，是唯一在保存时请求提权的页面。

- **刷新节奏由你决定。** 实时刷新默认开启，每 2 秒一次；窗口隐藏或退到
  后台时自动暂停；想要静止画面就在设置里关掉。
- **搜索只过滤已有数据，并让下一次扫描变宽。** 输入本身不会启动采集，
  只会缩小已采集的行；搜索框里有文字时，下一次刷新会采集完整的进程列表，
  因为搜索要读命令行，而周期扫描并不读它。
- **失败看得见。** 页面会说明为什么无法回答，而不是显示一张空表，并且在
  刷新过程中保留原有的行。
- **文件页先问再做。** 无论查看进程打开的文件还是句柄，都要先提出查询：
  一次性扫描整台机器的所有打开文件，正是这个工具存在的意义——避免不打招呼
  就这么干。
- **导出 CSV** 写的是搜索剩下的行，也就是屏幕上看到的内容。
- **端口页是一棵树。** 程序、它运行的进程、以及每个进程占用的端口，按程序
  逐个展开。
- **结束进程**要经过确认，而不是一次点击。有温和信号的平台先发 SIGTERM，
  只有失败之后才把强制结束作为另一个独立决定提供出来；Windows 没有温和
  信号，会直接以警告弹出强制结束确认。
- **设置**包括外观（跟随系统、浅色、深色）、语言（跟随系统、English、中文）、
  自动刷新周期，以及构建的版本与平台。
- **更新是签名的发行包。** 应用启动后不久检查一次 GitHub 上的新版本，之后
  每天一次，说明改了什么；签名校验通过后就地安装（有增量包时只下增量），
  下次启动生效。勾选“以后自动下载并安装更新”后，后续版本会静默安装。
  装在不可写位置的构建会说明无法自更新。
- **SSH** 列出密钥并可生成按用途隔离的新密钥，带备份地编辑，管理本工具写入
  的主机块，配置免密登录（先展示未记录的服务器密钥，记入 known_hosts），
  分步验证连接，并运行 `-L`、`-R`、`-D` 隧道，带日志与本地拨测。详见
  [docs/ssh.md](docs/ssh.md)。
- **窗口在你指定的地方打开。** `SysKit --page ports`、
  `--file /var/log/system.log`、`--pid 1234`；未知页面会报错并列出真实
  存在的页面。

## 配置

设置保存在用户的配置目录：

- macOS：`~/Library/Application Support/syskit/config.yaml`
- Linux：`~/.config/syskit/config.yaml`
- Windows：`%AppData%\syskit\config.yaml`

```yaml
auto_refresh: true
refresh_interval: 2s
tab: overview
theme: system
language: zh-Hans
window:
  width: 1180
  height: 760
```

`language` 留空表示跟随系统。文件按严格模式解析：出现未知键就是一个指明该键
的错误——悄悄失效的拼写错误比一条报错更糟。文件不存在时使用默认值；文件
损坏时报错，而不是被覆盖。

## 平台支持

| 能力 | Linux | macOS | Windows |
| --- | --- | --- | --- |
| 进程 | gopsutil / procfs | gopsutil / libproc | gopsutil / WinAPI |
| 端口与连接 | gopsutil / procfs | lsof | gopsutil / IP Helper |
| 文件占用 | `/proc/PID/fd` | libproc | 句柄表 |
| 句柄 | 文件描述符 | 文件描述符 | 系统句柄 |

全机扫描总会遇到读不到的进程：macOS 保护自己的进程，Linux 上其他用户的
进程则不可读。这是正常现象，会按原因分别计数汇报，而不是每个进程打一行
日志。

## 安全与限制

SysKit 只结束当前用户自己拥有的进程，绝不会为了结束别人的进程而提权：
“不是你的”会被如实汇报，而不是升级处理。在 Windows 上，它还可以关闭这些
进程对某个文件的句柄来解除占用，并拒绝关闭自身或其他用户进程的句柄。它不
强制删除任何东西。文件页只说明哪些进程打开了该路径，不报告字节范围锁——
这些平台不会把它归属到具体进程（对非提权调用者而言）。

主机页是唯一针对系统文件的写操作。保存时请求系统提权，提权助手只接受本工具
写出的请求——用户临时目录中的固定文件名——并且只写系统目录下的 hosts 文件，
而不是从环境变量推断路径。在 Windows 上，助手会在写入前展示目标、大小、
SHA-256 与前几行。会覆盖读取后被改动文件的保存会被拒绝，原文件以时间戳
备份保留在旁边。

## 架构

```
                 Desktop (MyGo native UI)
                          │
                          ▼
                  Service layer (Go)
                          │
                    Ports (interfaces)
                          │
                 Platform adapters
          Windows / Linux / macOS
                          ▲
                          │
                     CLI (Cobra)
```

桌面端和命令行都不会越过服务层去直接调用平台适配器，平台适配器也不知道
UI 的存在。

### 目录结构

```
cmd/syskit/            CLI 入口
cmd/syskit-gui/        桌面端入口
internal/domain/       所有平台共享的数据模型
internal/app/          两个界面共享的服务容器
internal/ports/        平台必须满足的接口
internal/platform/     共享读取器与按系统区分的适配器
internal/service/      业务逻辑，由各类 provider 组合而成
internal/cli/          命令、渲染、退出码
internal/desktop/      窗口的状态与控制器，不包含任何 UI 类型
internal/desktopui/    MyGo 视图，是状态的函数
internal/export/       CSV 列定义，两个界面共享
internal/config/       设置文件
```

有两条边界最关键。`domain` 为三个系统保存同一个模型，因为平台之间几乎
在别的一切上都不一致。`ports` 是接缝：平台在编译期由构建约束选定，
业务代码永远不会去问自己运行在哪个操作系统上。

## 开发

```sh
make tidy && make fmt && make check   # vet 与测试
make test-race                        # 竞态检测
```

测试覆盖状态机、控制器的取消与单飞规则、设置文件、CSV 写出，以及 CLI 的
输出契约。桌面视图用 MyGo 的 tester 无头测试：它构建真实帧、点击标签并
读回文本。

没有显示器时也可以看各页面：

```sh
SYSKIT_SCREENSHOTS=/tmp/shots go test ./internal/desktopui -run Screenshots
SYSKIT_SCREENSHOTS=/tmp/shots SYSKIT_SCREENSHOTS_LANG=zh-Hans \
  go test ./internal/desktopui -run Screenshots
```

### 打包与发布

```sh
make build-all      # 为六个平台/架构组合构建 CLI
make package PLATFORMS=darwin/arm64,darwin/amd64,windows/amd64
```

`make package` 使用 MyGo 的打包：macOS 上为每种芯片生成 app bundle 和磁盘
映像，Windows 上生成可执行文件和按用户安装的安装器，Linux 上生成可执行
文件、桌面入口和归档。构建目录同时附带 CLI，命名 `syskit-cli`；发布时它
作为独立的 `syskit-cli-…` 资产上传，不放进安装器。可发布
文件会复制到 `dist/`，Windows 安装器带 `-setup`。

版本号来自 `cmd/syskit-gui/mygo.json`。发布时在那里改版本并推送 `vX.Y.Z`
标签：它为 macOS、Windows、Linux 构建安装包与归档，先建草稿，待所有资产
齐备后再发布。标签指向的提交必须已通过 CI；打包步骤用 `MYGO_UPDATER_PRIVATE_KEY`
签署更新清单与归档，缺少该 secret 时发布工作流会拒绝构建。

## 参与贡献与安全

欢迎贡献；构建、测试和提交 PR 的规则见 [CONTRIBUTING.md](CONTRIBUTING.md)，
漏洞报告方式见 [SECURITY.md](SECURITY.md)。CLI 保持只读，桌面端只对当前
用户拥有的进程采取动作，所有界面文案都同时提供英文与中文。

## 许可证

Apache License 2.0——见 [LICENSE](LICENSE) 与 [NOTICE](NOTICE)。

## 致谢

- [MyGo](https://github.com/egoist/mygo) 负责绘制桌面窗口。
- [gopsutil](https://github.com/shirou/gopsutil) 在每个平台上读取进程、
  端口和资源。
