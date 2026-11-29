# SysKit M3 文件与 Handle 只读查询设计

**日期：** 2026-11-28  
**状态：** 已确认边界，待实施

## 1. 目标

在 M1+M2 的 CLI、进程、端口和统一结果契约之上，增加三条按需、只读的资源查询命令：

```text
syskit file owners <path>
syskit file list <pid>
syskit handle list <pid>
```

M3 只回答“谁打开了这个文件”“某进程打开了哪些文件”“某进程有哪些系统资源句柄”。它不关闭、解锁、终止或修改任何进程与资源。

非目标：GUI、配置文件、遥测、后台服务、数据库、公共 SDK、进程终止、强制关闭文件或句柄、完整锁协商与强制解锁。

## 2. 核心决策

1. **只读优先。** 所有平台适配器只查询内核状态；不得调用关闭、终止、解锁或删除接口。
2. **锁状态必须可表达未知。** M3 不采集锁，因此 `FileOwner.LockState` 始终为 `"unknown"`；不得把未查询编码为 `"unlocked"`。
3. **平台语义保持独立。** Windows `HANDLE`、Linux FD、macOS FD 共用展示模型，但原生 ID 统一保存在字符串 `HandleID`，不声称它们是同一种资源。
4. **全量查询按需执行。** `file owners` 会枚举进程资源，必须检查取消上下文；不在启动时执行，不缓存，不后台轮询。
5. **不因竞态误报。** 单进程扫描前后核对进程启动时间；PID 被复用或进程退出时丢弃该 PID 的本次结果。
6. **部分成功保留数据。** 权限不足、单个 FD 读取失败和进程竞态返回已确认的数据，同时标记 `Complete=false` 并给出聚合警告。
7. **进程名由 Service 关联。** 平台适配器只填充原生 PID；Service 调用现有进程查询能力补全 `Process`。
8. **不记录敏感输入。** 不写日志、不发送遥测；命令行路径、用户名和资源名只出现在用户主动请求的标准输出中。

## 3. 能力矩阵

| 能力 | Linux | macOS | Windows |
|---|---|---|---|
| `file list` | `/proc/PID/fd` + `fdinfo` | libproc FD 列表 + vnode path | 系统 Handle 表 + File 对象 |
| `file owners` | 枚举 PID 与 FD | 枚举 PID 与 libproc FD | 枚举 PID 与系统 Handle 表 |
| `handle list` | 全部 FD 的类型与目标 | 全部 FD 的类型与可得路径 | 系统 Handle 表中该 PID 的句柄 |
| 文件访问模式 | `/proc/PID/fdinfo` 标志 | `fi_openflags` | Handle 授权掩码（可得时） |
| 文件锁状态 | `unknown` | `unknown` | `unknown` |
| 强制关闭/解锁 | 不提供 | 不提供 | 不提供 |

Windows 的 Handle 查询不依赖 Restart Manager；Restart Manager 只服务特定文件，不等价于完整 Handle 枚举。Windows 上无法确认类型的 Handle 保留为 `"unknown"`，无法取得名称时 `Name` 为空。

`ErrUnsupported` 表示当前平台完全不具备该能力，不用于单条数据失败。M3 的三个受支持平台均提供上述只读能力；未知 `GOOS` 仍由构建约束排除，不增加额外平台兼容层。

## 4. 领域模型

### 4.1 FileOwner

```go
const (
    FileLockStateUnknown = "unknown"
    FileLockStateLocked  = "locked"
    FileLockStateUnlocked = "unlocked"
)

type FileOwner struct {
    PID       int32  `json:"pid"`
    Process   string `json:"process"`
    Path      string `json:"path"`
    FD        string `json:"fd,omitempty"`
    Access    string `json:"access,omitempty"`
    LockState string `json:"lock_state"`
    LockType  string `json:"lock_type,omitempty"`
}
```

- `LockState` 使用三态字符串；M3 永远写入 `FileLockStateUnknown`。
- 删除旧 `Locked bool`，避免 `false` 同时表示“未锁定”和“未检查”。
- `LockType` 在 M3 为空；为后续真实锁检测保留，不提前实现。
- `FD` 是原生文件描述符或 Handle ID 的字符串展示；与 `HandleID` 使用同一原生值。
- `Access` 的规范值为 `"read"`、`"write"`、`"read-write"`；无法判断时省略。
- `Path` 是内核返回的目标路径。Linux 目标中的 `" (deleted)"` 后缀原样保留，避免把已删除对象伪装为当前路径。

### 4.2 Handle

```go
type Handle struct {
    PID      int32  `json:"pid"`
    Process  string `json:"process"`
    Type     string `json:"type"`
    Name     string `json:"name,omitempty"`
    HandleID string `json:"handle_id,omitempty"`
}
```

规范类型：

- `file`：文件或目录等命名文件系统对象。
- `socket`
- `pipe`
- `event`：Windows 事件对象。
- `registry`
- `process`
- `thread`
- `mutex`
- `semaphore`
- `timer`
- `key`
- `unknown`：无法识别或无法查询类型的对象。
- Linux 的 `anon_inode` 保留为 `"anon_inode"`。

`Name` 可为空；空名称不是错误。Handle 查询不得为了补名称而向目标对象发送控制操作。

## 5. 平台实现

### 5.1 Linux procfs

`common.ProcFSProvider` 同时实现 `FileProvider` 与 `HandleProvider`，通过 `procRoot` 注入，默认 `/proc`。把 procfs 读取实现放在无构建标签的 `common` 中，可在 macOS 上用临时目录覆盖真实 proc 布局并执行测试。

- PID：读取 proc 根目录中的正整数目录。
- FD：读取 `<procRoot>/<pid>/fd`，只接受数字文件名。
- 目标：`os.Readlink`。
- 访问模式：解析 `<procRoot>/<pid>/fdinfo/<fd>` 的八进制 `flags`，按 `O_ACCMODE` 的 `0/1/2` 映射读/写/读写。
- Handle 类型：`socket:[...]`、`pipe:[...]`、`anon_inode:[...]`，其余有路径目标为 `file`。
- 文件查询：仅返回有命名路径的目标；`Path` 使用 readlink 原值。
- 进程身份：解析 `/proc/PID/stat` 最后一个 `)` 后的第 22 个字段（starttime ticks），避免进程名中的空格与括号影响解析。
- 权限：proc 根、PID、fd 目录或 fdinfo 的权限错误分类为 `ErrPermissionDenied`；fdinfo 单条缺失只降级 `Access`，不丢弃已确认目标。
- 单条 readlink 失败：计入部分扫描，不静默忽略。
- 路径匹配：先转绝对路径并清理；目标存在时 `EvalSymlinks`，再按规范化路径匹配。为识别硬链接，目标存在时同时使用 `os.SameFile` 比较目标与 FD 的文件身份。目标不存在时只比较清理后的绝对路径。
- `/proc` 不可用：返回 `ErrUnsupported`。

### 5.2 macOS libproc

`darwin.ResourceProvider` 通过 purego 调用 `/usr/lib/libSystem.B.dylib`：

- `proc_pidinfo`：`PROC_PIDTBSDINFO` 获取启动时间；`PROC_PIDLISTFDS` 枚举 FD。
- `proc_pidfdinfo`：`PROC_PIDFDVNODEPATHINFO` 获取 vnode 类型、打开标志和路径。
- `__error`：读取线程本地 errno；调用前后必须 `runtime.LockOSThread`，禁止在 goroutine 之间迁移 errno 所有权。
- FD 列表采用两次调用：先取得字节数，再按 `proc_fdinfo` 大小对齐分配并读取。
- 非 VNODE FD 只生成 Handle，不生成 FileOwner；VNODE 有非空路径时同时可生成 FileOwner。
- 类型映射沿用 libproc 常量：VNODE=`file`、SOCKET=`socket`、PIPE=`pipe`、KQUEUE=`kqueue`、PSHM=`shared_memory`、PSEM=`semaphore`、FSEVENTS=`fsevents`、NEXUS=`nexus`、CHANNEL=`channel`、NETPOLICY=`netpolicy`、ATALK=`atalk`；未知值=`unknown`。
- 打开标志使用 `fi_openflags` 的访问位。
- 路径与 PID 身份识别遵循 Linux 同一规则；macOS 身份为 `pbi_start_tvsec` 与 `pbi_start_tvusec`。
- `purego` 与必要的 `x/sys` 在 M3 提升为直接依赖。

原生 ABI 结构必须与 SDK 的 amd64/arm64 布局一致，并添加尺寸与字段偏移测试。测试通过可注入的 libproc 接口验证两次调用、错误分类、短缓冲和 PID 身份变化；真实 libproc 由本机 smoke 验证。

### 5.3 Windows NT Handle 表

`windows.ResourceProvider` 使用 `golang.org/x/sys/windows`：

- `NtQuerySystemInformation(SystemExtendedHandleInformation)` 枚举系统句柄，动态扩容缓冲。
- 仅保留目标 PID 的条目；每条记录包含 `Object`、`UniqueProcessId`、`HandleValue`、`GrantedAccess`、`ObjectTypeIndex`。
- 打开目标进程时使用查询所需的最小权限；用 `DuplicateHandle` 在 syskit 进程内复制句柄，再查询名称与类型。
- File 对象通过 `GetFileType` 与 `GetFinalPathNameByHandle`/File ID 查询路径；权限不足或对象已关闭时保留 Handle 但省略名称并计入部分结果。
- 通过 `ntdll!NtQueryObject(ObjectTypeInformation)` 查询对象类型，并把 Windows 类型名映射为规范 `Type`；类型查询失败时保留为 `unknown` 并计入部分结果。
- 为避免同步命名管道等对象阻塞，M3 只对 File 对象查询最终路径，不对其他对象查询名称；其他 Handle 的 `Name` 为空。
- 使用 `GetProcessTimes` 的创建时间作为 PID 身份，扫描前后核对。
- 不得使用 `CloseHandle` 关闭目标进程原句柄；只关闭 syskit 自己打开或复制的句柄。
- GrantedAccess 可映射为文件访问模式；无法确认时省略 `Access`。
- 缓冲区尺寸与条目边界必须验证，避免越界读取。
- `x/sys` 在 M3 提升为直接依赖。

Windows 当前开发环境无法执行原生测试；至少完成 Windows 交叉编译，并用纯辅助函数测试结构尺寸、访问位和 PID 过滤逻辑。

## 6. Service 契约

新增：

```go
type FileService struct{}
func NewFileService(system ports.System) *FileService
func (s *FileService) FindOwners(context.Context, string) (domain.Result[[]domain.FileOwner], error)
func (s *FileService) ListProcessFiles(context.Context, int32) (domain.Result[[]domain.FileOwner], error)

type HandleService struct{}
func NewHandleService(system ports.System) *HandleService
func (s *HandleService) ListProcessHandles(context.Context, int32) (domain.Result[[]domain.Handle], error)
```

`ports.FileProvider` 与 `ports.HandleProvider` 方法签名保持不变。

共同规则：

- `CollectedAt=time.Now().UTC()`，`Source` 使用平台小写名称：`linux-procfs`、`darwin-libproc`、`windows-nt`。
- 非零 PID 才允许单进程查询；0、负数与非整数在 CLI/Service 边界拒绝。
- 文件路径去除首尾空白后不得为空；不得擅自把目录、设备或 socket 路径排除在用户请求之外。
- 每个唯一 PID 最多调用一次进程信息查询；名称查询失败时保留行、`Process` 为空、`Complete=false`，聚合一条件警告。
- 排序固定为：PID 升序；其次文件 `Path` 升序、`FD` 字符串升序；Handle 按 `HandleID` 字符串升序、`Type`、`Name` 升序。
- Provider 返回数据与 `ErrPartialResult` 时，必须保留数据并合并警告。
- Provider 已返回取消错误，或取消发生在任何前后检查点时，Service 返回 `context.Canceled`/`DeadlineExceeded`，不把数据伪装成成功部分结果。
- 不以 `errors.Join(context error, ErrPartialResult)` 作为部分成功依据；上下文错误优先。
- `ErrUnsupported`、`ErrPermissionDenied`、`ErrProcessNotFound` 原样通过，并由 CLI 转成稳定退出码。

### 6.1 查询语义

- `FindOwners`：Provider 返回所有匹配行后，Service 统一补进程名、排序和聚合警告。
- `ListProcessFiles`：Provider 返回目标 PID 的文件行；若 PID 不存在则返回 `ErrProcessNotFound`。
- `ListProcessHandles`：Provider 返回目标 PID 的 Handle；若 PID 不存在则返回 `ErrProcessNotFound`。
- Provider 内部跨进程扫描遇到权限、单 FD 错误、进程消失或 PID 变化时，返回已确认行和 `ErrPartialResult`；完全无法枚举时返回对应错误且数据为空。

## 7. CLI 与输出

新增命令组：

```text
syskit file owners <path> [--json]
syskit file list <pid> [--json]
syskit handle list <pid> [--json]
```

复用根命令的 `--timeout`；默认 10 秒。全局标志可放在子命令前后，由 Cobra 现有行为处理。

表格列：

- `file owners`：`PID`、`PROCESS`、`PATH`、`FD`、`ACCESS`、`LOCK_STATE`。
- `file list`：同上。
- `handle list`：`PID`、`PROCESS`、`TYPE`、`ID`、`NAME`。

空结果表格只输出表头；JSON 始终使用现有 `Result[T]` envelope，`data` 为 `[]` 而不是 `null`。警告写到 stderr，不混入 JSON stdout。

退出码：

- 0：完整结果或带警告的部分成功。
- 1：参数或未知命令错误。
- 2：权限不足。
- 3：不支持。
- 4：超时/取消。
- 5：进程不存在。
- 6：其他采集错误。

## 8. 错误与竞态

- 每条 Provider 公共入口先检查上下文。
- 长循环每个 PID/FD 前后检查上下文。
- 权限、不存在、取消、不支持必须通过 sentinel 或 `errors.Is` 可识别；原始错误用 `%w` 保留。
- 单进程扫描前身份读取失败且确认进程不存在时返回 `ErrProcessNotFound`；扫描中消失且已有数据时返回数据 + `ErrPartialResult`；扫描后身份变化时丢弃该 PID 数据并返回 `ErrProcessNotFound`。
- 全系统扫描中单个 PID 的竞态不会让其他 PID 的已确认结果消失；汇总为部分结果。
- 不吞掉 `ErrPartialResult` 的警告，不把单个条目的失败升级为整个命令失败，除非没有任何可用数据且无法继续。
- 资源名称、路径、PID 可出现在 stderr 警告中；不输出访问令牌、命令行全文或用户名清单。

## 9. 应用装配

- `platform.NewSystem()` 在三平台分别装配对应 Provider。
- `app.Container` 新增 `Files *service.FileService` 与 `Handles *service.HandleService`。
- `Container` 继续接受 `ports.System` 注入，不改变现有 `Processes` 与 `Network`。
- 更新工厂与容器测试，删除 M3 已完成能力的 `ErrUnsupported` 期望。
- 不新增并发扫描开关；全局超时是唯一资源预算。

## 10. 测试策略

遵循 TDD：先写失败测试并记录 RED，再实现最小代码并记录 GREEN。

必须覆盖：

1. Domain JSON：`lock_state=unknown`，不再出现布尔 `locked`。
2. Linux procfs：正常 FD、文件/Handle 分类、访问位、硬链接、权限、短读取、进程名含空格/括号、PID 复用、取消、部分扫描。
3. macOS：结构尺寸、FD 两次调用、vnode 路径、非 vnode、errno 映射、权限、进程身份变化、取消、部分扫描。
4. Windows：结构尺寸、缓冲扩容与边界、目标 PID 过滤、访问位、权限、关闭自有句柄、取消、交叉编译。
5. Service：数据保留、进程名关联失败、排序、空切片、部分错误合并、上下文优先、无效 PID、Process not found。
6. CLI：帮助与参数校验、表格、JSON envelope、警告 stderr、部分成功退出 0、各错误退出码、超时。
7. 容器与平台工厂：三平台装配及注入行为。
8. Race 与完整构建门禁。

测试不得终止真实进程、关闭目标资源或写入目标文件。真实 smoke 只读当前测试进程、当前 shell 或临时文件。

## 11. 验收标准

- 三条命令在 Linux/macOS/Windows 可构建；本机 macOS 三条命令真实执行成功。
- `file owners` 能找到 smoke 进程主动打开的临时文件。
- `file list <pid>` 与 `handle list <pid>` 返回非空、结构正确的数据，且 `lock_state=unknown`。
- 权限与部分结果不被误报为完整成功；取消不被误报为部分成功。
- PID 复用测试不会返回旧进程资源。
- 所有测试、race、vet、格式化、依赖整理、本地与交叉构建通过。
- 不产生提交、推送、遥测、目标资源修改或后台任务。
