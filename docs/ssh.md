# SSH 页面：落地文档

状态：**Phase 1–4 已实现**（密钥、编辑、绑定、托管 Host 块的新建/编辑/删除、远端免密、连接验证、`-L/-R/-D` 隧道、常用命令弹窗）。`ssh -G` 的逐行规则解释未做；密钥选择为下拉框。其余部分是设计约定。

目标：让 SysKit 成为本机 SSH 工作台——按用途隔离的多把密钥、主机免密的可视化绑定、端口转发与反向隧道的可视化监管，并且**页头的"常用命令"弹窗集中列出常用场景的等价命令，可直接复制**。

---

## 1. 原则（不可协商）

1. **默认只读**：已有的 `~/.ssh` 内容只展示元数据与指纹；任何修改都要显式进入"编辑"模式并确认。
2. **改动前备份**：写 `~/.ssh/config`、改密钥文件、删密钥、改远端 `authorized_keys`，都先留时间戳备份（或等价的可回滚措施）。
3. **不保存秘密**：口令只在内存中短暂存在；不记录、不落盘、不进进程参数；不读取或展示私钥内容，只展示指纹与元数据。
4. **命令透明**：页头的"常用命令"弹窗列出常用场景的等价命令，可直接复制粘贴，且**永远不包含口令**。
5. **不越权执行**：不执行 `~/.ssh/config` 里的 `ProxyCommand`/`Match exec`；不后台自动连接远端；不内置终端模拟器、SFTP 图形客户端。

---

## 2. 页面结构

侧栏新增独立页 **SSH**（与 Hosts 同级的独立页面），顶部分段切换三个视图：

```
[ 密钥 | 主机 | 隧道 ]
```

### 2.1 密钥（Keys）

表格列：名称 / 用途 / 类型 / 指纹 / 权限 / 关联主机 / 操作。

- 只读展示：类型与位数、`SHA256:` 指纹、注释、是否有 `.pub`、权限是否合规（Unix `0600`；Windows ACL 是否仅当前用户）、ssh-agent 是否已加载、被哪些 Host 引用。
- 操作：编辑、复制公钥、删除。
- 生成入口在页面主按钮"生成密钥"：

  生成对话框字段：用途预设（GitHub / GitLab / Gitea / 通用）、名称（自动建议，如 `github_work`）、算法（默认 ed25519；可选 RSA 4096）、注释（默认 `user@host`）、口令（可选，留空=无口令）。
  预览区展示：将写入的私钥/公钥路径、等效命令。生成后展示公钥全文 + 复制 + "到 GitHub → Settings → SSH and GPG keys 粘贴"的指引。
- 编辑（在线修改）：
  - 改注释（重写公钥注释，私钥同步）；
  - 改口令（旧口令解密 → 新口令重加密；留空默认保留，勾选「移除口令」才去掉）；
  - 重命名/移动（同步更新受管 config 片段中的 `IdentityFile`）；
  - 修权限；
  - 删除（确认 + 备份；被 Host 引用时先提示解除绑定）。
  - 原地重写（注释/口令/权限）前会保留一份 `.syskit-backup-<时间戳>` 副本；备份不会出现在密钥列表里。
  - 重命名/删除会被"你自己的 `~/.ssh/config` 引用了该密钥"阻止（本工具不重写你的配置）；删除还会被引用该密钥的隧道预设阻止。

### 2.2 主机（Hosts）

解析 `~/.ssh/config`（含 `Include`），以及本工具管理的 `~/.ssh/config.d/syskit.conf`：

表格列：Host / HostName / User / Port / IdentityFile / 操作。

- 托管块（本工具写入的块）可新建、编辑、删除：字段为 Host、HostName、User、Port、IdentityFile（从已列出的密钥里下拉选择或"不绑定"）。用户自己的块只读，本工具只在 `~/.ssh/config` 末尾维护一行 Include。
- 操作：绑定/解除绑定密钥（下拉选择密钥）、免密配置、验证。验证弹窗默认选中该主机绑定的密钥、密码留空，直接开始即等同于"仅用密钥验证免密"；要排查更复杂的连接再改用户/端口/密码。托管块另有编辑与删除。通配模式（`*`、`?`、`!`）不提供密钥绑定。被隧道预设用作 SSH 主机的块不能改名或删除（先改预设）。
- 新主机的免密登录：在"主机"视图点"新建 Host"添加块（例如 `lab`、`HostName 10.0.0.5`、`User root`），保存后行内即出现"免密配置"。免密成功后会同时把公钥写入远端、**把服务器主机密钥写入 known_hosts**，并**在本机绑定该密钥**。成功后还会自动做一次**仅密钥（不带密码）复检**：通过则提示"已用仅密钥登录复检通过"，失败则在弹窗内说明原因，不必再手动验证。验证遇到尚未记录的主机密钥时只说明原因，不会提供安装。
- 绑定只改本机配置；要能登录，服务器必须已接受该密钥（用"免密配置"安装，或手动写 `authorized_keys`）。
- 隧道以 `BatchMode=yes` 运行：服务器拒绝登录时状态列会直接提示"认证失败：请先做免密配置"，最近一行仍保留原始 stderr。

### 2.3 隧道（Tunnels）

预设：名称 / 类型（本地 `-L`、远程 `-R`、动态代理 `-D`）/ 目标 / 主机 / 状态 / 最近一行日志 / 操作。窄窗口下隐藏"主机"和"最近输出"两列，日志弹窗仍保留完整内容。

- 类型：本地转发 `-L`、反向隧道 `-R`、动态代理 `-D`（SOCKS）。
- 预设字段：名称、类型、绑定地址与端口、目标主机与端口（`-L`/`-R`）、主机（SSH 服务器）、密钥（可选 `-i`，默认走 config）、keepalive（`ServerAliveInterval=30`、`ExitOnForwardFailure=yes`）。
- 操作：启动、停止、编辑、日志（完整命令与全部 stderr，可选中复制）、测试（行内与日志弹窗都有；运行中才可点）。
- 验证：「日志」弹窗里的「测试」会对 `-L`/`-D` 的监听端口发起一次 TCP 连接并报告可连接/不可连接（连上只证明监听建立，目标连接由 ssh 按需建立）；通配绑定（`0.0.0.0`/`::`/`*`）按回环拨测，刚启动时会短暂重试再判定；`-R` 的监听在服务器端，本机无法直连，运行中即代表远端监听已建立。
- 校验与提示：保存时端口必须是 1–65535 的数字，SSH 主机/用户/绑定地址/目标主机必须是 ssh 不会当作选项或破坏 `-L` 语法的普通值；启动后认证被拒提示「认证失败：请先给该主机做免密配置」，主机密钥未记录提示「请先做一次验证」；命令行带 `ConnectTimeout=10`，不会无限等待。密钥改名后，引用它的预设路径会自动更新。
- `known_hosts` 无法解析时会直接报错（不会当成"所有主机都未记录"）。
- 消息呈现：操作结果与错误统一用顶部居中的 toast（成功绿色约 4s、错误红色约 8s、信息用强调色；可点 × 提前关闭），页面与弹窗内不再保留提示行；顶部居中避开两侧的页头操作与表格操作列。Toast 的面和文字对指针穿透，只有关闭按钮接收点击，所以提示出现时下面的页面仍可操作。复制类消息只报"已复制：名称"（如公钥、指纹），不把整段内容塞进 toast；过长的消息会截断显示，完整内容仍在提示记录里。服务器主机密钥变更属于安全事件，用告警弹窗要求确认。删除/解绑/暴露/信任指纹等确认仍是弹窗，隧道状态列、最近一行等属于状态数据，不是消息。
- 安全默认：绑定地址默认 `127.0.0.1`；绑定 `0.0.0.0`/`::` 时弹确认并说明暴露范围。
- 生命周期：应用退出时停止由它启动的隧道（Windows 用 Job Object 兜底，防止残留进程）；后续可加"退出后保持运行"。

---

## 3. 数据与文件布局

| 内容 | 位置 | 说明 |
| --- | --- | --- |
| 生成的密钥 | `~/.ssh/syskit/<用途>_<算法>`（+ `.pub`） | 目录 0700；私钥 0600；Windows 收紧 ACL |
| 受管 config 片段 | `~/.ssh/config.d/syskit.conf` | 由本工具写入；每个绑定的 Host 块 `IdentityFile` + `IdentitiesOnly yes` |
| 用户 config 的接入 | `~/.ssh/config` 中的一行 `Include ~/.ssh/config.d/*` | 首次写入前确认并备份；已有 Include 则不重复 |
| 隧道预设 | `%AppData%/syskit/ssh.yaml`（Linux/macOS 对应配置目录） | 解析严格，未知键报错；只存预设，不存口令 |
| 密钥元数据 | 不单独存储 | 从文件名、指纹、config 引用、agent 状态推导 |

命名规则：名称只允许 `[a-z0-9_-]`，拒绝路径分隔符与 `..`；存在同名文件时拒绝覆盖。

---

## 4. 命令映射（命令图标内容）

| 场景 | 展示/复制的命令 |
| --- | --- |
| 生成密钥 | `ssh-keygen -t ed25519 -f ~/.ssh/syskit/github_work_ed25519 -C "user@host"`（口令留空时交互式输入；展示的命令不含口令） |
| 指纹 | `ssh-keygen -lf ~/.ssh/syskit/github_work_ed25519.pub` |
| 修权限（Unix） | `chmod 600 ~/.ssh/syskit/github_work_ed25519` |
| 修权限（Windows） | `icacls "<path>" /inheritance:r /grant:r "%USERNAME%:F"` |
| 绑定 Host（片段） | 受管 config 里的四行片段（`Host` / `User` / `IdentityFile` / `IdentitiesOnly yes`） |
| 远端免密（Unix） | `ssh-copy-id -i <key>.pub <user>@<host>` |
| 远端免密（Windows） | `ssh <user>@<host> "mkdir -p ~/.ssh && cat >> ~/.ssh/authorized_keys"`（本工具实际用进程内 SSH 完成，展示等价命令） |
| 本地转发 | `ssh -N -L 127.0.0.1:8080:localhost:80 <host>` |
| 反向隧道 | `ssh -N -R 127.0.0.1:9000:localhost:3000 <host>` |
| 动态代理 | `ssh -N -D 127.0.0.1:1080 <host>` |
| 生效配置 | `ssh -G <host>` |
| 清理已知主机 | `ssh-keygen -R <host>` |

---

## 5. 平台适配

| | Unix（Linux/macOS） | Windows |
| --- | --- | --- |
| 家目录 | `$HOME` | `%USERPROFILE%` |
| 权限设置 | `chmod 600`，目录 0700 | `icacls`：移除继承，仅当前用户完全控制 |
| 权限检查 | `stat` mode 位 | ACL 查询（`golang.org/x/sys/windows`） |
| ssh 客户端 | 系统自带 | Win10+ 可选功能；探测 `ssh.exe`，缺失时明确提示，只保留本地密钥功能 |
| `ssh-copy-id` | 有 | 无 → 进程内 SSH 或展示等价命令 |

---

## 6. 安全与失败处理

- 口令从不离开内存；生成/改口令用进程内 `golang.org/x/crypto/ssh`，避免 `ssh-keygen -P` 命令行泄露。
- 远端免密：先展示服务器主机指纹（`SHA256:`）让用户确认；拒绝时终止；写入前读取远端现有 `authorized_keys`，避免重复追加。
- 写 `~/.ssh/config`：先备份为 `config.syskit-backup-<时间戳>`，只追加/修复 Include 行，其余内容逐字节保留。
- 隧道：启动失败把 stderr 最后 N 行显示在详情卡；停止时先 SIGTERM，超时再强制；应用退出时清理。
- 错误文案区分：找不到 ssh 客户端 / 权限拒绝 / 主机指纹不匹配 / 端口被占用（可复用端口页的占用信息）/ 口令错误。

---

## 7. 代码结构（建议）

```
internal/ports/ssh.go            SSHProvider 接口：路径、生成/解析、权限、agent、执行系统 ssh
internal/platform/common/ssh*.go 共享实现（文件与 config 解析、进程执行）
internal/platform/windows/ssh*.go ACL 与 ssh.exe 探测
internal/service/ssh.go          业务：密钥档案、绑定、隧道预设与进程监管
internal/desktopui/ssh.go        SSH 页面（三个分段视图 + 生成/编辑对话框 + 命令浮层）
internal/i18n/strings.go         新增 SSH 文案（中英）
```

接口草案：

```go
Generate(ctx, spec KeySpec) (Key, error)          // 算法、名称、注释、口令
Keys(ctx) ([]Key, error)                          // 类型、指纹、注释、权限、引用
EditKey(ctx, name, changes KeyChanges) error      // 注释/口令/重命名/权限
DeleteKey(ctx, name) error                        // 备份后删除
Hosts(ctx) ([]Host, error)                        // config 解析 + ssh -G 生效值
BindKey(ctx, host, key string) error              // 受管片段
UnbindKey(ctx, host string) error
InstallAuthorizedKey(ctx, target Target, key Key, confirm func(fingerprint string) bool) error
StartTunnel(ctx, preset TunnelPreset) (Tunnel, error)
StopTunnel(id string) error
Tunnels() []TunnelStatus
```

---

## 8. 分期与验收

### Phase 1 · 密钥只读 + 生成（纯本地，无网络）

- [x] SSH 页签与密钥表；只读元数据、指纹、权限状态、agent 状态
- [x] 生成 ed25519/RSA 密钥；可选口令；同名拒绝；0600/ACL
- [x] 复制公钥、查看/复制生成命令（不含口令）
- [ ] 权限不合规的行有徽标与修复提示（修复动作留到 Phase 2）
- 验收：在 Windows 与 Linux 上生成两把隔离密钥，复制的公钥可粘贴到 GitHub 并使用；权限合规检查与 `ssh-keygen -lf` 输出一致。

### Phase 2 · 在线编辑 + Host 绑定

- [x] 编辑注释/口令/重命名/修权限/删除（均备份 + 确认）
- [x] 受管 `config.d/syskit.conf` 与 Include 接入（备份、逐字节保留其余内容）
- [x] Host 表与"绑定密钥"；托管 Host 块可新建、编辑、删除；用户 config 保持只读
- [x] 常用命令弹窗（含 `ssh -G` 示例）
- 验收：绑定后 `ssh -G github.com` 的 `identityfile` 指向受管密钥；解绑后恢复；篡改片段外的 config 内容不被重写。

### Phase 3 · 远端免密 + 生效配置解释

- [x] 进程内 SSH 追加 `authorized_keys`（主机指纹确认、去重）
- [ ] 生效配置解释：指出决定 user/port/key 的规则行
- [x] 连通性验证（DNS → TCP → 握手 → 认证，分步耗时）
- 验收：在测试容器/虚拟机上一次成功下发；拒绝指纹时不建立连接；认证失败给出可读原因。

### Phase 4 · 隧道

- [x] `-L/-R/-D` 预设 CRUD 与启动/停止
- [x] 状态、运行时长、最近日志；端口占用预检
- [x] 非回环绑定确认；退出清理（含 Windows Job Object）
- 验收：三条隧道各自可用；端口冲突与认证失败有明确提示；退出应用后无残留 `ssh` 进程。

---

## 9. 测试策略

- 单元测试用临时 `HOME`/`USERPROFILE` 与临时目录，不触碰真实 `~/.ssh`。
- 系统 `ssh`/`ssh-keygen` 调用通过接口替换为假实现；进程监管测试用可控的假命令。
- Windows ACL 的检查逻辑单测（icacls 输出解析），CI 的 Windows 任务可覆盖。
- 页面测试沿用 MyGo tester：生成对话框、只读/编辑切换、命令浮层的复制内容。

## 10. 风险

| 风险 | 缓解 |
| --- | --- |
| 重写用户 config 导致连接中断 | 只写受管片段；Include 行追加前备份；不解析/不重排其余内容 |
| 口令经命令行泄露 | 进程内加解密，不拼 argv |
| 隧道进程残留 | 退出清理 + Windows Job Object；状态表显示 PID |
| `ssh -G` 不可用（无 OpenSSH） | 降级静态解析并在页面说明差异 |
| 远端写操作误伤 | 指纹确认、去重、失败即停 |
| 产品边界滑向 SSH 客户端 | 不做终端/SFTP；所有操作可映射为一条可复制命令 |

## 11. 待确认

- "反向代理"按 `-D`（SOCKS）实现、"反向隧道"按 `-R` 实现——若语义不同需调整命名与预设。
- 新增依赖 `golang.org/x/crypto/ssh`（进程内生成/编辑密钥与远端免密）。落地前先验证最小用例（生成、改口令、解析 OpenSSH 私钥）。
