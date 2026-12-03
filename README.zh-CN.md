# SysKit

[English](README.md) | [简体中文](README.zh-CN.md)

[![CI](https://github.com/openovax/syskit/actions/workflows/ci.yml/badge.svg)](https://github.com/openovax/syskit/actions/workflows/ci.yml)
[![Go](https://img.shields.io/badge/Go-1.27.4-00ADD8?logo=go&logoColor=white)](go.mod)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)
[![Platforms](https://img.shields.io/badge/platforms-macOS%20%7C%20Linux%20%7C%20Windows-lightgrey)](#平台支持)

一套引擎，两个界面，三个桌面平台。

SysKit 用于查看一台正在运行的机器：有哪些进程、哪个进程占着某个端口、
当前有哪些连接、某个进程打开了哪些文件和句柄，以及在不额外提权的前提下
能看到什么。Go 内核、命令行和一个原生桌面窗口共享同一套服务。

![SysKit 概览](docs/images/zh/overview.png)

<sub>截图由测试套件用固定数据渲染，并非真实运行时的抓屏。</sub>

## 目录

- [它做什么，不做什么](#它做什么不做什么)
- [截图](#截图)
- [安装](#安装)
- [命令行](#命令行)
- [输出格式](#输出格式)
- [退出码](#退出码)
- [桌面应用](#桌面应用)
- [配置](#配置)
- [架构](#架构)
- [平台支持](#平台支持)
- [安全与限制](#安全与限制)
- [开发](#开发)
- [参与贡献与安全](#参与贡献与安全)
- [许可证](#许可证)

## 它做什么，不做什么

默认只读。CLI 提供的每条命令都只做列举、过滤和导出，不会结束进程、
关闭句柄、解锁文件，也不会自我提权。桌面窗口可以结束当前用户自己拥有的
进程，或在 Windows 上关闭句柄来解除文件占用，两者都必须先确认；主机页
可以保存编辑后的 hosts 文件，那一次保存会请求系统提权；SSH 页在自己管理的
目录里生成新密钥，不是它生成的密钥默认只读，打开编辑对话框后才能修改——见
[桌面应用](#桌面应用)。一个系统
工具如果在能解释后果之前就改变状态，就比只做汇报的工具更难让人信任。

`syskit doctor` 会探测这个构建在这台机器上能做到什么，并给出依据，这样
"没有这个进程"和"没有权限看到它"就能区分开。

## 截图

| 概览 | 进程 |
| --- | --- |
| ![概览](docs/images/zh/overview.png) | ![进程](docs/images/zh/processes.png) |
| **端口** | **网络** |
| ![端口](docs/images/zh/ports.png) | ![网络](docs/images/zh/network.png) |

## 安装

### 用 `go install` 安装命令行

需要 Go 1.27.4 或更新版本。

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

窗口和命令行是同一份代码上的两个独立程序。桌面应用用 `make package`
打包（见[构建与打包](#构建与打包)）；打上标签的版本由 **Release** 工作流
构建，发布包出现在
[Releases](https://github.com/openovax/syskit/releases)。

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

### 输出格式

每条列表命令都会打印给人看的表格，或用 JSON、CSV 给脚本用：

```sh
syskit process list --json
syskit port list --csv > ports.csv
syskit file owners ./config.yaml --json
```

CSV 的列只在 `internal/export` 中定义一次，桌面端的"导出"按钮写的是同一组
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

`make run-gui`，或直接运行 `bin/syskit-gui`。侧边栏有八个页面：概览、
进程、端口、网络、文件、主机、SSH、设置。文件页回答关于"进程握着什么"
的两个问题：打开的文件和句柄。主机页编辑系统 hosts 文件，是唯一在保存时
请求提权的页面。

- **刷新节奏由你决定。** 实时刷新默认开启，每 2 秒一次；窗口隐藏或退到
  后台时会自动暂停；想要静止画面就在设置里关掉。一个用来测量机器的工具，
  不能自己变成它所测量的那部分负载。
- **搜索只过滤已有数据，并让下一次扫描变宽。** 输入本身不会启动采集，
  只会缩小已采集的行；搜索框里有文字时，下一次刷新会采集完整的进程列表，
  因为搜索要读命令行，而表格的周期扫描并不读它。标题里的计数说明屏幕上
  有多少条、是什么时候到达的。
- **失败看得见。** 页面会显示 `失败：权限不足` 而不是一张空表，并且在刷新
  过程中保留原有的行。
- **文件页先问再做**，无论查看进程打开的文件还是句柄。一次性扫描整台机器
  的所有打开文件，正是这个工具存在的意义——避免不打招呼就这么干。
- **导出 CSV** 写的是搜索剩下的行，也就是屏幕上看到的内容。
- **端口页是一棵树。** 程序、它运行的进程、以及每个进程占用的端口，
  这样辅助进程的 socket 不会被藏起来，程序名也不会在每行重复。分组
  默认收起：页面先展示持有端口的应用，想看哪个再展开。
- **结束进程**要经过确认，而不是一次点击：对话框会写明进程名、PID 和
  命令行，并提示未保存的工作可能丢失。有温和信号的平台先发 SIGTERM，
  只有失败之后才把强制结束作为另一个独立决定提供出来；Windows 没有温和
  信号，会直接以警告弹出强制结束确认。
- **设置**包括外观（跟随系统、浅色、深色）、语言（跟随系统、English、中文）、
  自动刷新周期，以及构建的版本与平台。修改立即生效并被记住。
- **更新是签名的发行包。** 应用启动后不久检查一次 GitHub 上的新版本，之后每天一次；
  更新窗口会说明改了什么，并提供“跳过这个版本”“稍后提醒我”。更新在签名与内嵌公钥
  校验通过后就地安装（有增量包时只下增量），下次启动生效；勾选“以后自动下载并安装
  更新”后，后续版本会静默安装；自动安装失败会在下次检查时重试。装在不可写位置
  （如由包管理器安装）的构建会说明无法自更新，而不是假装更新。
- **SSH 密钥可以查看、生成，也可以绑定到主机。** 页面读取 `~/.ssh` 和它
  自己在 `~/.ssh/syskit` 下生成的密钥：类型、位数、SHA256 指纹、权限，
  以及 ssh-agent 是否已加载。密钥默认只读，打开编辑对话框后才能改名、
  改注释、改口令、修权限或删除；它生成的密钥按用途隔离、只有本人可读。
  主机视图可以新建、编辑、删除本工具写入的主机块（Host、HostName、
  User、Port、IdentityFile），也能把密钥绑定到任意主机块；它只在
  `~/.ssh/config` 末尾为自己的块追加一行 `Include`（先备份），你自己的
  主机块保持只读。免密登录会先展示尚未记录的服务器密钥、征得信任后才
  写入远端并记入 known_hosts，同时在本机把该密钥绑定到主机，ssh 与隧道
  随即使用它；验证会分步展示连接过程与每步耗时，遇到未记录的主机密钥
  只说明原因、不会顺手安装。`-L`、`-R`、`-D` 三种隧道
  是可在页面上启动和停止的预设：监听端口被占用会拒绝启动，绑定到非回环
  地址前先确认，页面显示进程、运行时长与最近一行输出；应用退出时会停掉
  它启动的全部隧道。密钥选择使用下拉框，页头的"常用命令"弹窗集中列出
  常用场景的 ssh 命令，可直接复制。详见 [docs/ssh.md](docs/ssh.md)。
- **窗口在你指定的地方打开。** 启动器可以指明页面，或直接提问：
  `SysKit --page ports`、`--file /var/log/system.log`、`--pid 1234`。
  未知页面会报错并列出真实存在的页面，而不是悄悄回退。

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

文件按严格模式解析：出现未知键就是一个指明该键的错误——悄悄失效的拼写
错误比一条报错更糟。文件不存在时使用默认值；文件损坏时报错，而不是被
覆盖。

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

## 构建与打包

```sh
make test           # 完整测试
make test-race      # 开启竞态检测
make check          # vet 与测试

make build-all      # 为六个平台/架构组合构建 CLI
make package PLATFORMS=darwin/arm64,darwin/amd64,windows/amd64
```

`make package` 使用 MyGo 自带的打包：macOS 上为每种芯片生成 app bundle
和磁盘映像，Windows 上生成可执行文件和安装器，Linux 上生成可执行文件、
桌面入口和压缩包。每个包目录同时附带 CLI，命名 `syskit-cli`，与 app
并排。可发布的文件会按发布名复制到 `dist/`——`syskit-<版本>-<系统>-<架构>`，
Windows 安装器带 `-setup`，CLI 为 `syskit-cli-<版本>-<系统>-<架构>`——因此
打标签前就能核对。版本号来自 `cmd/syskit-gui/mygo.json`，发布时在那里改
版本并推送 `vX.Y.Z` 标签：它会在 macOS、Windows、Linux 上构建，先建草稿，
待所有资产齐备后再发布。标签指向的提交必须已通过 CI：CI 仍在运行时会等它
跑完，CI 未通过或从未运行过的提交不会发版。

打包步骤同时为更新签名：有了 `MYGO_UPDATER_PRIVATE_KEY` 这个 secret，它会在
每个平台的安装包旁生成更新归档、增量包和 `update-<平台>.json`，已安装的应用
从 release 读取这些文件。缺少该 secret 时发布工作流会拒绝构建。

## 开发

```sh
make tidy && make fmt && make check
```

测试覆盖状态机、控制器的取消与单飞规则、设置文件、CSV 写出，以及 CLI 的
输出契约。桌面视图用 MyGo 的 tester 无头测试：它构建真实帧、点击标签并
读回文本，所以一个关于屏幕上内容的测试，就是一个关于人真正会看到什么的
测试。

没有显示器时也可以看各页面：

```sh
SYSKIT_SCREENSHOTS=/tmp/shots go test ./internal/desktopui -run Screenshots
SYSKIT_SCREENSHOTS=/tmp/shots SYSKIT_SCREENSHOTS_LANG=zh-Hans \
  go test ./internal/desktopui -run Screenshots
```

## 参与贡献与安全

欢迎贡献；构建、测试和提交 PR 的规则见 [CONTRIBUTING.md](CONTRIBUTING.md)，
漏洞报告方式见 [SECURITY.md](SECURITY.md)。

## 许可证

Apache License 2.0——见 [LICENSE](LICENSE) 与 [NOTICE](NOTICE)。

## 致谢

- [MyGo](https://github.com/egoist/mygo) 负责绘制桌面窗口。
- [gopsutil](https://github.com/shirou/gopsutil) 在每个平台上读取进程、
  端口和资源。
