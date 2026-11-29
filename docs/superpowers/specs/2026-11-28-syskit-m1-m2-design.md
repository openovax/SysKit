# SysKit M1 + M2 设计

日期：2026-11-28

## 1. 目标与范围

在空仓库中建立可编译、可测试、可跨平台构建的 SysKit 核心 CLI。首轮交付：

- `syskit version`
- `syskit process list`
- `syskit process info <pid>`
- `syskit port list [--protocol tcp|udp|all] [--port N]`
- 全局 `--json` 与 `--timeout` 参数
- 进程 CPU、内存、启动时间、用户名和状态采集
- TCP 监听端口、UDP 绑定端口及 PID/进程名关联
- 部分采集结果、权限不足和取消语义
- Windows、Linux、macOS 的构建验证

本轮不实现文件占用、文件锁、Handle 枚举、进程终止命令、MyGo GUI、配置文件、遥测、后台服务或 SDK。文件与 Handle 接口保留明确的不支持实现，为后续里程碑替换。

## 2. 环境与依赖

- Go：`go.mod` 声明 `go 1.27.0`，本机使用 Go 1.27.3 验证。
- Cobra：`github.com/spf13/cobra v1.10.2`。
- gopsutil：`github.com/shirou/gopsutil/v4 v4.26.10`。
- macOS 网络采集通过 gopsutil 调用系统 `lsof`；缺少 `lsof` 或权限不足时返回明确错误，不伪造空结果。
- 不引入数据库、Web 框架、Cgo 或额外并发库。

## 3. 分层与目录

```text
cmd/syskit/main.go
internal/app/container.go
internal/domain/
  process.go
  port.go
  connection.go
  result.go
  errors.go
internal/ports/
  process.go
  network.go
  file.go
  handle.go
  system.go
internal/platform/
  factory.go
  system_windows.go
  system_linux.go
  system_darwin.go
  common/
    process.go
    network.go
    unsupported.go
internal/service/
  process.go
  process_sampler.go
  network.go
internal/cli/
  root.go
  version.go
  process.go
  port.go
  output.go
Makefile
scripts/build.sh
.gitignore
```

职责边界：

- `domain` 只定义跨平台模型、采集结果和 sentinel errors，不引用操作系统或采集库。
- `ports` 只定义能力接口，不包含平台判断。
- `platform/common` 提供首版纯 Go/gopsutil 适配；`platform` 根目录通过构建标签组装当前系统实现。
- `service` 负责 CPU 采样、PID 关联、过滤和部分结果合并。
- `app` 组装依赖，并提供注入入口供测试使用。
- `cli` 只处理命令、参数、格式化和退出行为，不直接调用 gopsutil。

## 4. 数据模型

### 4.1 Process

包含 PID、PPID、名称、可执行路径、命令行、用户名、CPU 使用率、RSS、内存百分比、线程数、启动时间和状态。

额外字段 `CPUTimeSeconds` 仅供服务层计算区间 CPU，JSON 输出为 `-`。所有缺失的单字段读取为空或零值，不阻断进程条目输出。

### 4.2 Port 与 Connection

Port 和 Connection 使用统一字段：协议、本地地址与端口、远端地址与端口、状态、PID；Port 额外包含进程名。IPv6 地址保留原始形式，展示端点时使用方括号避免歧义。

### 4.3 Result

服务层返回泛型 `domain.Result[T]`：

- `data`：业务数据。
- `collected_at`：本次采集完成时间。
- `source`：采集来源。
- `complete`：是否所有请求数据均成功获取。
- `warnings`：可读的部分失败原因，可能为空。

CLI 的 JSON 模式直接输出该对象；表格模式将数据写入 stdout，将 warnings 写入 stderr。部分成功仍以退出码 0 结束，完全失败、参数错误和取消以非零退出码结束。

### 4.4 Errors

定义 `ErrPermissionDenied`、`ErrUnsupported`、`ErrProcessNotFound`、`ErrPartialResult`。平台错误在适配层尽可能归类；服务层使用 `errors.Is` 判断。底层返回部分数据时保留数据并标记 `Complete=false`，不得把部分结果静默丢弃。

## 5. 平台能力

### 5.1 进程

使用 gopsutil 枚举进程。每个进程独立读取字段；进程退出视为可忽略的瞬时失败，其他字段权限错误保留条目并累计警告。读取过程检查 context，使用有界并发避免大型服务器上串行读取过慢，同时限制 goroutine 数量。

`KillProcess` 在接口和适配层存在，但首轮不注册 CLI 命令；未来暴露该命令时必须增加二次确认。

### 5.2 网络

使用 `gnet.ConnectionsWithContext(ctx, "all")`，只保留 TCP/UDP：

- `ListConnections` 返回全部 TCP/UDP 连接。
- `ListPorts` 只返回 TCP `LISTEN` 和 UDP 绑定项，不把已建立的 TCP 连接误显示为监听端口。
- 协议和端口过滤由服务层完成，便于 fake provider 测试。
- 进程名关联失败时保留端口数据，并返回部分结果警告。

### 5.3 文件与 Handle

返回 `ErrUnsupported`。不实现枚举占位数据，不提供强制关闭句柄或文件的能力。

## 6. CPU 采样

`ProcessSampler` 在内存中维护采样，键为 PID + 进程启动时间，值为累计 CPU 秒数和采样时间。

- 第一次样本使用 gopsutil 的生命周期平均 CPU。
- 后续样本按累计 CPU 时间差和实际时间差计算百分比。
- 启动时间变化视为 PID 复用，旧样本立即作废。
- 累计时间或时钟倒退时重置样本，避免负数。
- 进程列表采集后清理已消失的样本；单进程查询不清理其他进程样本。
- 采样器只被单个服务实例顺序调用，不引入额外锁。

## 7. CLI 行为

### 7.1 根命令

- 程序名：`syskit`。
- `--json`：输出结构化 JSON。
- `--timeout duration`：单次命令采集超时，默认 10 秒。
- 运行时错误由 main 统一打印一次，不重复输出 Cobra 错误和 usage。
- 捕获 `os.Interrupt` 并取消采集。

### 7.2 version

表格模式输出版本、Go 版本、操作系统和架构；JSON 模式输出同名字段。默认开发版本为 `dev`，可通过 `-ldflags -X` 注入发布版本。

### 7.3 process

- `list`：按 PID 升序输出 PID、PPID、名称、CPU%、RSS、内存%、用户名、状态。
- `info <pid>`：输出单个进程完整字段。
- PID 必须为正整数；不存在时返回 `ErrProcessNotFound`。

### 7.4 port

- `list`：按协议、本地端口、本地地址、PID 排序。
- `--protocol`：`all`（默认）、`tcp` 或 `udp`。
- `--port`：0 到 65535 的整数。
- 输出协议、本地端点、PID、进程名和状态。
- 非法协议或端口返回参数错误。

## 8. 并发、超时与安全

- 所有采集 API 接收并检查 context。
- 根命令超时和中断取消传播到 service 与 platform。
- 普通查询默认不需要管理员权限。
- 不记录或上传命令行、路径和用户名。
- 不提供遥测、后台常驻和远程接口。
- 文件与 Handle 能力保持只读边界，首轮不支持。

## 9. 测试策略

遵循测试先行：

- Domain：JSON 字段、错误 sentinel、结果完整性。
- Sampler：首次样本、区间计算、PID 复用、时间倒退、样本清理。
- Service：进程不存在、部分失败、PID 关联、协议与端口过滤、关联失败保留端口。
- CLI：命令路由、参数校验、JSON 输出、警告走 stderr、超时和取消。
- Platform：转换逻辑通过可注入依赖测试；macOS 做真实系统冒烟测试。
- 不使用需要真实终止进程的自动化测试。

验证门禁：

```bash
gofmt -l .
go test ./...
go test -race ./...
go vet ./...
go build -o bin/syskit ./cmd/syskit
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o bin/syskit.exe ./cmd/syskit
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o bin/syskit ./cmd/syskit
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o bin/syskit-darwin-arm64 ./cmd/syskit
```

macOS 实机至少运行：

```bash
./bin/syskit version
./bin/syskit process list --json
./bin/syskit process info <current-pid>
./bin/syskit port list --protocol tcp
./bin/syskit port list --port 8080 --json
```

端口 8080 没有结果也是有效结果，但必须确认 JSON 结构和 `complete` 字段正确。

## 10. 验收标准

1. 仓库从空状态可执行 `go mod tidy`、`go test ./...` 和本地构建。
2. CLI 不直接引用 gopsutil，业务逻辑通过 service 层。
3. `process list` 能展示真实进程且 JSON 结构稳定。
4. `process info` 对存在 PID 返回详情，对不存在 PID 返回明确错误。
5. `port list` 只展示监听 TCP 和绑定 UDP，过滤参数生效，PID 能关联进程名。
6. 权限或单进程失败不会静默丢弃其他可用结果；JSON 中 `complete=false` 且 warnings 非空。
7. CPU 采样不会把 PID 复用误判为同一进程。
8. Windows/Linux/macOS 目标均可交叉编译，macOS 实机命令可运行。
9. 本轮不包含 GUI、文件/Handle 查询、强制关闭或未实现的占位命令。
