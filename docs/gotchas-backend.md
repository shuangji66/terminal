# Terminal — 后端会话 / 用户 / 应用（gotchas）

> 从 `AGENTS.md` 第 5 节拆出（主文件只留标题索引）。改相关代码前先读本文件：
> 每条都是踩过的坑与实测结论，不要凭直觉改回去。

- **历史文件必须以 `O_RDWR` 打开**：`O_WRONLY` 打开后 attach 回放 / history API 读取
  会得到 `bad file descriptor`（EBADF）。

- **PTY 按用户切换依赖 root**：非 root 进程对 `user=root` 或不同 uid 会 `permission
  denied`，属预期；沙箱/CI 中只能验证「当前用户」路径与 API 层。

- **会话清理与消息上限（后端，别只改一半）**：① `exited`（shell 已退出）的会话**不恢复成
  标签**（`restore()` 按 `/api/sessions` 的 `exited` 过滤）——PTY 已死、`\x1b]exit\x07` 只在退出
  那一刻发给当时挂载的连接，重新挂载只会得到「状态点变绿、打字没人接」的僵尸标签；
  后端 `reapWhenExited` 在退出满 `exitedGrace`（10 分钟）后回收它，**只回收已退出的**，
  运行中的仍只能 `DELETE /api/session`。② 帧与请求体都有上限：`maxFrameBytes`(1MB，先校验
  再 `make`)、`maxMessageBytes`(4MB 分片累积)、`maxTermDimension`(1000，否则 `uint16` 截断)、
  `/api/quickcmds` 的 `MaxBytesReader`(1MB→413)。③ **向连接的写必须带写超时**：广播在
  `histMu` 内做，一个不读数据的客户端会让 `Write` 永久阻塞并占住 `histMu`，把同会话的
  `attach`/`history`/`clear` 全堵死——`connWriteTimeout`(5s) / `kickDetached`(1s) 超时即
  `detach` + 关连接。deadline 是持续的：设过之后任何裸 `conn.Write` 都会立刻失败，新写走
  `writeFramed`。
  ④ **历史文件滚动截断**：`trimHistoryLocked`（超 1MB+512KB 丢最旧、留末尾约 1MB；回放 30s
  超时）。别退回「只追加、回放时截断」：慢链路下 `attach` 会超时。`O_APPEND` 文件只能
  `Truncate(0)` 后重写，见 `backend/sessions_test.go`。

- **会话控制帧不写入 PTY**：`\x1b]resize;...\x07`、`\x1b]ping\x07` 与 `\x1b]id;` /
  `\x1b]ready\x07` / `\x1b]exit\x07` / `\x1b]detached\x07` / `\x1b]gone\x07` 均为前后端
  约定的 OSC 控制序列。**`\x1b]gone\x07`（会话在后端不存在）必须按控制帧判定，不能匹配
  人类可读文本**：曾经前端匹配 `"session not found"`，于是在终端里 `echo session not
  found`（或日志、grep 结果）就会把活会话的标签误删。

- **`/api/sessions` 必须按创建时间排序**：`SessionManager.sessions` 是 map，Go 的
  `for range` 顺序是**随机化**的，直接遍历返回会让前端 `restore()` 建出的标签顺序每次
  都不同（表现为「重进前端 / 多设备打开时标签顺序乱跳」）。`list()` 里按 `createdAt`
  **纳秒精度原值**升序（同一时刻再按 id 兜底），不要按 JSON 里的 `CreatedAt`
  （RFC3339 秒级）比较——同一秒内建的多个会话会并列。`backend/sessions_test.go` 的
  `TestListSortedByCreatedAt` 覆盖此点（多轮执行，规避 map 随机顺序的偶然通过）。

- **单挂载点（一个会话只在一台设备上进行）**：`Session.attach()` 先回放历史+发 ready，
  再在 `histMu`/`connMu` 内**原子换主**并返回旧连接；`terminal.go` 的 `kickDetached(s, c)`
  给旧连接发 `\x1b]detached\x07`（先）与 **close 码 4001**（后，双保险，帧被代理吞掉也能
  靠码判定），写带 1s 超时——旧连接 TCP 缓冲可能已满，**绝不能让这次写阻塞新端的挂载**；
  写时持 `histMu`，避免与 pump 对同一连接并发写导致帧交错。
  前端 `detached` 状态**不自动重连**（否则两端互抢），「重连」= 夺回。
  顶号只作用于该会话：同一设备上其他标签的 WS 不受影响。
  验证方式：`net.Pipe` 单测 attach/isOwner/detach 语义 + 假 WS 后端（Node，实现同样的
  顶号协议）+ 两个浏览器上下文端到端跑「A 打开 → B 打开顶掉 A → A 不自动重连 →
  A 点重连只夺回被点的那个会话」；沙箱里 PTY 建不起来（`open /dev/ptmx: permission denied`），
  真会话只能部署后真机验证。

- **验证会话环境时的沙箱陷阱（曾导致误判）**：在沙箱/CI 里验证 `buildSessionEnv`，
  测试进程（agent 的 shell）自带 `HOME`/`PWD`，二者会与函数构造的值**同名竞争**而
  掩盖真实行为。部署环境（`trim_app_center.service` 无 `User=`/`Environment=`，
  systemd 不注入 `HOME`）并不会这样。结论：验证这类逻辑必须**显式构造或清除**相关
  变量，不要拿"当前 shell 的环境"当部署环境；也不要仅凭沙箱现象就判定线上有 bug。

- **`appcenter-cli` 需要权限**：普通用户直接执行会
  `panic: dial unix /run/trim_app_cgi/rpcbroker: permission denied`（该 socket 属
  `OfficialAppUsers` 组）；后端以 root 运行时可正常执行，失败时 `apps.go` 会记录日志并
  **回退扫描 `/var/apps`**，功能不至于完全不可用。

- **家目录不能直采 `/etc/passwd`（NAS 用户曾因此完全无法开终端）**：fnOS 给 NAS 用户写
  的家目录是 `/home/<用户>`，而磁盘上**并不存在**这个目录（实测 `soulcaoyue` uid 1000、
  `ClaudeCode` uid 994 均为 MISSING），真实落点是 `/vol1/<uid>`、`/vol2/<uid>`（属主即该
  uid，mode 700）。旧实现把 passwd 的 `HomeDir` 直接赋给 `cmd.Dir`，子进程在 chdir 那一步
  失败，内核按 **ENOENT 回报**，错误于是显示成
  `create session failed: fork/exec /bin/bash: no such file or directory`——**bash 明明存在**，
  字面却指向它，极易误判成 shell 缺失。规避方式（`backend/home.go`）：

  ① **候选链**而非单点：`TERMINAL_USER_HOME_TEMPLATE`（`%d`=uid / `%s`=用户名，可选）→
  passwd `HomeDir` →（仅当目标就是进程自己）继承的 `$HOME` → `/home/<用户名>` →
  `/vol1|/vol2/<uid>` → `/vol1|/vol2/<用户名>`，`cleanCandidates` 去重保序。
  **继承的 `$HOME` 只对进程自身 uid 生效**——它是后端的运行环境，不是别人的家目录。
  ② **身份探测**决定 `cmd.Dir`：`pickSessionHome` 先用 `os.Stat` 滤掉不存在的候选（不 fork），
  再对剩下的以**目标用户身份**真跑一次 chdir（`/bin/bash -c 'exit 0'` 带同一个
  `SysProcAttr`）。因为 fork 后的顺序是 `setgroups → setgid → setuid → chdir`
  （`syscall/exec_linux.go`），内核会把目标用户的权限与卷上 ACL 一起算进去；
  只按后端自身权限 `os.Stat` 会漏掉「目录存在但该用户进不去」（`/root` 就是例子）。
  ③ **全部候选落空时退回 `/` 并记一条日志，不让会话创建失败**：终端是 NAS 的带外入口，
  不该因为「passwd 与磁盘对不上」整体不可用。`sessionStartError` 把
  「用户 / 工作目录 / shell」一并摊进错误文本，避免再次被那个假 ENOENT 带偏。
  覆盖测试：`backend/home_test.go`（含 `TestPickSessionHomeSkipsUnenterableDir`，验证
  「存在但 000 权限的目录不得被选中」——这是身份探测与单纯 stat 的分界）。

- **凭据切换要连补充组一起带**：`sessionSysProcAttr` 统一构造 `SysProcAttr`，非当前 uid 时
  填 `Credential.Groups = u.GroupIds()`。`Groups` 留空会**清空子进程的补充组**，目标用户
  丢掉 `/etc/group` 里的附加组，表现为「属主对、组权限却用不上」的莫名 EACCES。
  探测与正式会话必须用同一份配置，否则探测通过不代表会话起得来。

- **应用用户的 HOME 必须自己赋予**：系统不会给应用用户设 HOME（`/etc/passwd` 里是
  `/home/<app>`，但该目录同样并不存在）。`resolveAppRunUser` 的候选链是
  「`TERMINAL_APP_HOME_TEMPLATE` 展开结果（默认 `/var/apps/<APP NAME>/home`，软链到
  `/vol<N>/@apphome/<APP>`）→ passwd `HomeDir`」，模板优先。`buildSessionEnv` 把
  `HOME`/`PWD` 都设为选中目录——它既是 `cmd.Dir`，也是 `~` 的落点。两者必须一致，
  否则 bash 提示符不会显示 `~`。

- **HOME/PWD 必须唯一且不可被继承值覆盖**：环境变量重复时**后者生效**。后端由
  appcenter 脚本经 bash 启动，父进程会导出 `HOME`/`PWD`，若直接 `append(os.Environ())`
  就会顶掉我们设的值（实测后果：`HOME` 错误 + `PWD` 变成软链的物理路径
  `/vol1/@apphome/<app>`，提示符显示完整路径而非 `~`）。故 `buildSessionEnv` 先从
  继承环境里**剔除** `HOME`/`PWD` 再追加目标用户的值——新增需要强制的变量时请照此处理，
  不要直接把 `os.Environ()` 追加到末尾。

- **部分应用没有同名系统用户**（如 `Nvidia-Driver-580`、`fnpackup`、`trim.media`），
  无法 setuid，已在 `/api/apps` 列表中被过滤掉——不要"修好"成显示出来。

- **外部部署行为**：本仓库构建产物可能被外部部署机制移动/重启
  （如 `/vol1/@appcenter/Terminal/bin/terminal`），工作区二进制消失/更新属外部流程，
  不要误判为构建失败。
