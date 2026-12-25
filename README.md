# Terminal — 本地 Web 终端

一个**本地终端**应用：Go 后端 + Vue 3 前端，仅通过 **Unix Socket** 访问（nginx 等
前置服务把 HTTP/WS 反代到该 socket 的 baseurl 前缀），类似 dsh 控制台的 Web 终端，
但独立运行、无侧边栏与底栏，聚焦多标签终端体验。

> 参考自 `dsh` 目录控制台项目的终端实现（`dsh/backend/terminal.go`、
> `dsh/frontend/src/views/TerminalView.vue` 与 `genesis-DESIGN.md` 设计语言）。

---

## 功能特性

- **标签显示运行用户** — 默认标签名为 `终端N:<用户>`（如 `终端1:niubi`、`终端2:root`、
  `终端3:terminal`），用户取会话**实际**运行的用户（NAS 用户名 / `root` / 应用 APP NAME）；
  恢复的会话按后端上报的用户显示。标签宽度随标题文本自适应（超长用户名才会省略）。
- **弹窗尺寸（所有弹窗共用）** — 快捷指令（列表 / 编辑）/ 新建终端 / 设置 / 确认框都在
  **终端区域内垂直居中**，
  高度随内容自适应、上限为终端区域的 90%（上下各留 5%）。「终端区域」= 壳层高度 − 顶栏
  （移动端含第二行）− 移动端底部辅助键条，因此弹窗既不会被顶栏压住、也不会盖住底部键条，
  键盘弹起时随可视视口一起收缩。
- **提示气泡（toast）** — 顶部横向居中，**垂直居中于顶栏第一行**（标签条那一行）：带高取
  该行**实测高度**（`--tabbar-primary-h`），桌面 / 平板 / 移动端都一样，不会骑跨到标签栏
  与终端之间的分隔线上，也不会被移动端第二行功能键带偏；多条同时出现时整组堆叠，
  放不下就从第一行顶部向下扩展（不会溢出到屏幕顶部之外）。
- **多标签终端** — 顶部标签栏「+」常驻左侧新开会话（每个标签一个独立 PTY 会话）；
  标签条支持**鼠标拖动 / 滚轮横向滚动**，双击标签可重命名，关闭按钮常驻显示
  （已有会话关闭需二次确认）；全部标签关闭后弹「新建终端」选人窗（**不自动建会话**）。
- **新建终端选择用户** — 点顶栏「+」弹出「新建终端」窗口，选择会话以哪个用户进入 bash：
  **当前登录用户**（按钮直接显示该 NAS 用户名，如 `niubi`；网关 `X-Trim-Userid` 指定）/
  `ROOT`（红边框红字，点击需二次确认「root用户操作需谨慎。」）/ **应用用户**
  （「应用用户」标题旁即为刷新按钮，不显示数量）。点 × 按钮或窗口外侧即关闭并
  **取消本次新建**（不会建立会话）。用户是**标签级**属性，已有会话保持原用户。
- **前端不自行进入 bash** — 冷启动（含后端重启后刷新页面）若**没有会话可恢复**，
  不再自动以某个用户建会话，而是直接弹出「新建终端」选人窗（与关掉最后一个标签
  同一交互）；用户若关掉弹窗就停在无标签状态，点「+」可再选。只有用户明确选人、
  或后端已有会话可挂载时才会出现 bash。`/api/sessions` 请求失败（连不上后端）同样
  只弹选人窗、不猜用户。
- **后端重启的自动收场** — 后端进程重启后旧会话全部消失（会话临时目录在退出时
  整目录删除）。页面还开着时，前端靠自己 WS 掉线（或点「重连」拿到
  `session not found`）主动探测 `/api/info` 的**进程实例标识 `bootId`**：变了即认定
  后端重启，**清空全部标签并弹出选人窗**（提示「后端已重启，原有会话已失效」），
  不会拿旧 id 静默重建会话。若只是某个会话被其他设备关掉（`bootId` 未变），则只
  清掉那一个标签，其他标签不受影响。
- **应用用户置顶** — 「新建终端」弹窗里每个应用条目**内部右侧**有置顶开关（仅图标）：
  置顶的排在列表上方（先置顶的更靠上），取消置顶回到原位；名单只缓存在浏览器
  localStorage（`terminal-pinned-apps`），不写入后端。
- **以应用用户启动（NAS 应用）** — 「新建终端」弹窗会列出本机已安装应用：
  后端执行 `appcenter-cli list` 解析 **APP NAME**（即系统里的应用用户名），
  过滤系统软件（`trim.*`）与没有同名系统用户 / 家目录的应用，按名称排序后返回；
  选中即以该用户进入 bash，**`HOME` 与工作目录都设为应用家目录
  `/var/apps/<APP NAME>/home`**（模板可经 `TERMINAL_APP_HOME_TEMPLATE` 覆盖），
  因此进入后 `~` 即该目录。系统不会给应用用户设置 HOME，必须由本终端赋予。
  后端需以 root 运行方可 setuid 到应用用户。
- **单设备占用** — 一个会话同时**只在一台设备上**可用：另一台设备打开（挂载）该会话时，
  前一端会收到「已被接管」通知（`\x1b]detached\x07` + WS close `4001`），该标签显示
  「会话已在其他设备打开」并可点「重连」夺回；**其他会话的连接不受影响**。被顶掉只是
  解挂载，会话进程与历史继续保留。
- **会话持久化与恢复** — 每个会话的终端输出实时镜像到**临时文件**（目录来自环境变量
  `TERMINAL_SESSION_DIR`），**应用停止时整目录自动清除**；前端刷新后从临时文件恢复
  会话历史并重新挂到原会话。**清屏同步清空**该临时历史文件，重连/刷新不再回放旧内容。
  **shell 已退出的会话不再恢复成标签**（后端在 `/api/sessions` 的 `exited` 字段里标出，
  前端据此过滤），后端保留 10 分钟（`exitedGrace`）供回放后自动回收它——运行中的会话
  仍然只能由关标签（`DELETE /api/session?id=`）终止。
- **搜索** — 桌面端顶栏搜索按钮（移动端屏蔽）弹出悬浮搜索框：输入即增量搜索，
  支持 ↑/↓ 或 Enter/Shift+Enter 跳转，显示匹配计数（如 `2/7`），黄（普通）/橙（当前）
  高亮，关闭时清除高亮；基于 xterm SearchAddon。
- **功能名折叠/展开** — 桌面端《》按钮常驻搜索按钮左侧手动折叠/展开功能名
  （搜索/粘贴/清屏/重连/快捷指令/设置），标签溢出（标签页变多）时自动收起；
  展开仅手动触发（展开时标签可视区变窄属预期）。
- **仅终端区域可选中文本** — 除终端区域外全局禁用文本选择（含 iOS 长按弹出的原生菜单）；
  终端内复制仍走 xterm 自绘选区 + 自动复制，输入框/文本域保留可选择性以便编辑。
- **鼠标选中自动复制** — 桌面端框选/双击选词后自动复制进剪贴板并 toast 提示，
  移动端由系统文字工具取代复制按钮（点击/长按终端文本即调起原生粘贴/选择菜单，
  并桥接输入到会话，可正常键入）；复制按钮已完全移除。
- **快捷指令** — 终端快捷命令持久化到文件（`TERMINAL_QUICK_CMDS_FILE`），弹窗顶部
  提供「新增 / 关闭」，支持编辑 / 删除 / 一键执行（可勾选自动回车执行），执行后光标
  聚焦回终端；弹窗在**终端区域内垂直居中**、高度随内容自适应（上限终端区域的 90%）。
  **命令内容加密落盘**（AES-256-GCM，主密钥见下文「快捷指令的命令内容加密」），
  名称 / 是否自动回车仍是明文；API 收发的始终是明文内容，命令内容与格式逐字节不变。
- **设置弹窗** — 顶部一行「主题（图标+当前模式，点击循环浅色/深色/跟随系统）与语言」；
  终端字号（左减右加 10–26，默认 16，存浏览器 localStorage 即时生效）；
  末尾「关于」：标题与「设置」标题同样式，右侧仅一个 GitHub 图标入口（点击新标签打开）。
  弹窗在终端区域内垂直居中，高度上限同为终端区域的 90%。
- **终端字体** — 终端内容默认使用内置的 **Maple Mono CN**（Regular 400，按 unicode-range
  分片按需加载，字体随二进制一起分发、不访问任何 CDN）；设置里可切换为**系统字体**
  （选择只存浏览器本地，选系统字体时不会加载内置字体切片）；界面其余部分一律系统字体。
- **终端配色** — 深色模式黑底绿字（绿色略暗淡，`#2bd957`）；浅色模式米白底黑字；
  顶栏浅色为温和白色，与终端米白错开。
- **移动端辅助功能键** — 两页胶囊按键条：
  **第一页**第一行 ESC | ↑ | Tab | Ctrl | Alt | Shift | **Insert**，第二行 ← | ↓ | →
  与 `/ - = " .`；**第二页**第一行 `! @ # $ % ^ & *`，第二行依次是 , ; [ ] \ ` ( )。
  手机档**点两侧的细长竖条按钮切页**
  （第一页只在右侧显示「›」→ 第二页；第二页只在左侧显示「‹」→ 回第一页，不循环、不滑动切页）；
  **平板档两页并排同时显示**。
- **Shift 上档锁定** — 点一次 Shift 即锁定（按钮变实心品牌色），此后符号键输出上档字符
  （`.→<` `,→>` `/→?` `;→:` `"→'` `[→{` `]→}` `\→|` `-→_` `=→+`），
  **方向键同时上档**：←→ Home/End、↑↓ PageUp/PageDown（键面显示 **HM / ED / PU / PD**）；
  **键面同步显示上档字符/缩写**并变成品牌色以示「已上档」；
  **一直有效到再点一次 Shift 解除**，可连续输入（长按连发同样走上档序列）。
  方向键支持长按连发；修饰键（Ctrl/Alt/Shift）按下后变色，**输入一次键盘输入后自动解除**。
- **长按选词并复制** — 移动端**长按**终端文本即选中该处的单词并**自动复制**到剪贴板
  （toast 提示）。选中范围按 xterm 的 `wordSeparator` 规则切分，路径/连字符内容
  （如 `foo-bar`）视为一个词。**安卓原有的双击选词+自动复制保持不变**。
  轻触不再调起文字工具。系统文本选择器/原生菜单已按需求移除（iOS 上本就不生效）。
- **虚拟键盘适配（移动端）** — 键盘弹起时整个界面跟随收缩：底部辅助键条整体上抬到键盘之上，
  终端区域自动变小并重排列数（下发 `resize` 给 PTY），键盘收起后原样恢复。实现上监听
  `visualViewport` 把可视视口几何写入 CSS 变量驱动壳层高度（`--vvh`）与位移（`--vvt`），
  因此 **iOS Safari 同样生效**——`interactive-widget=resizes-content` 只被
  Chrome/Firefox for Android 支持，Safari 至今未实现，仅靠 `100dvh` 在 iOS 上不会跟随。
  键盘弹起时底部安全区（home indicator）已被键盘覆盖，键条内边距同步归零，不留多余空隙。
- **移动端单指拖动滚动（含 iOS）** — 在终端区域直接上下滑动即可翻阅回滚历史：拖动终端内容
  滚动（位移超过 30px 判定为滚动，长按则改为选词），也可拖动右侧滚动条。手势按互斥优先级
  判定：位移超阈值 → 滚动；按住不动 500ms → 长按选词；其余 → 轻触（聚焦终端、拉起软键盘）。
  滚动采用 **xterm 6.1.0-beta 自带的触摸手势**（`Gesture` → `SmoothScrollableElement`），
  容器 `touch-action: none` 防止手势被浏览器认领为整页平移（iOS 上就是「页面抖动/橡皮筋回弹」）。
  轻触聚焦由前端完成：beta 的手势层会阻止浏览器把轻触合成为 mousedown，安卓上点终端拉起
  软键盘只能靠这里（阈值与 xterm 的 30px tap 判定对齐，避免漂移时两头都不响应）。
  翻阅历史时后台新输出不会把视图顶回底部（`stickToBottom`：仅跟随底部或用户主动输入时回底）。
- **iOS 第三方输入法兼容** — 搜狗/百度/微信键盘等第三方 IME 提交候选字后会立即清空隐藏
  textarea，而 xterm 是在 `compositionend` 后用 `setTimeout(0)` 再读 `textarea.value`，此时已读
  到空串，导致**中文候选字发不出去**（原生键盘不受影响）。前端用 `compositionupdate` 的候选
  文本兜底：仅在 xterm 确实没发出时才补发，因此原生键盘与英文路径都不会重复。另加
  **composition 期键盘守卫**：拦截第三方键盘把「、」等标点映射成的替代码键（xterm 会把它
  当普通键发出，PTY 收到 `\` 而非「、」）。
- **WebSocket + PTY** — `creack/pty` 交互式 bash，OSC 控制消息处理 resize 与心跳保活。
- **仅 unix socket 访问** — 无 TCP 监听；baseurl 由后端运行时注入 `<base href>`，
  前端资源与 API/WS 统一基于 `document.baseURI` 解析。

---

## 技术栈

| 层 | 技术 |
| --- | --- |
| 后端 | Go ≥ 1.27（标准库 + `github.com/creack/pty`，按 uid 切换用户） |
| 前端 | Vue 3.5（Composition API / `<script setup>`）+ TypeScript 6 + Vite 8 |
| 前端构建 | Tailwind CSS v4（`@tailwindcss/vite`）、Pinia 4、xterm.js v6（fit/webgl/search/web-links/clipboard/unicode11） |
| 字体 | **终端**：内置 `Maple Mono CN`（`@automann/maple-mono-cn`，仅 Regular 400，unicode-range 切片按需加载）；**界面**：系统字体栈，**不从 CDN 拉字体** |
| 类型检查 | `npm run type-check`（`vue-tsc --noEmit`，覆盖 `.vue` 的 script 与 template + 全部 `.ts`；锁定 TypeScript 6.x，TS 7 与 vue-tsc 不兼容） |
| 通信 | Unix Socket、HTTP JSON API、WebSocket（终端） |
| 运行用户 | **root**（后端为 root 方可 setuid 以 NAS 用户/root 运行会话） |

---

## 目录结构

```
.
├── Makefile                 # make dev / release / clean（前端→embed→Go 单二进制）
├── build.sh                 # 等价构建脚本
├── DESIGN.md                # 设计规范（源自 dsh genesis-DESIGN.md）
├── AGENTS.md                # AI 代理 / 开发协作指引
├── backend/                 # Go 后端
│   ├── main.go              # 入口：环境解析、unix socket 服务、优雅退出（清会话临时目录）
│   ├── config.go            # 运行时环境（环境变量解析）
│   ├── admin.go             # Admin mux：SPA、API 路由、baseurl 注入
│   ├── sessions.go          # 会话管理：PTY 会话（按用户运行/临时历史文件/挂载回放/清空/关闭）
│   ├── terminal.go          # WebSocket 终端处理器（新建会话用户解析、挂载、resize、心跳）
│   ├── quickcmds.go         # 快捷指令持久化 API（命令内容加密落盘 + 旧明文迁移）
│   ├── secret.go            # 主密钥管理 + AES-256-GCM 信封（快捷指令命令内容）
│   └── apps.go              # 应用用户：appcenter-cli list 解析/过滤，app:<APP NAME> 用户解析
└── frontend/                # Vue 3 前端
    ├── index.html           # 注入 <base> 由后端运行时改写
    ├── vite.config.ts       # 相对 base（./assets/...）+ @tailwindcss/vite
    └── src/
        ├── main.ts / App.vue / style.css
        ├── i18n/            # zh / en 文案
        ├── composables/     # useTheme / useI18n
        ├── stores/          # Pinia：sessions / settings / quickCmds / toast / paneControls / appUsers
        ├── serverapi/       # 运行时 baseurl 感知的 API / WS 客户端
        └── components/      # TabBar / TerminalPane / KeypadBar / SettingsDialog /
                             # UserPickDialog / QuickCmds*Dialog / ConfirmDialog / Toast
```

---

## 构建

> 前置：Go ≥ 1.27、Node.js ≥ 24。

构建会把前端 `dist` 拷入 `backend/embed`，再用 `//go:embed` 打成一个**单文件自包含**
Go 二进制 `backend/terminal`。

```bash
make            # 开发构建（默认）
make release V=1.0.1   # Release 构建 + 版本号
make clean      # 清理构建产物
./build.sh      # 等价脚本（默认 dev）
./build.sh release 1.0.1

cd frontend && npm run dev        # 仅前端热更（配合后端调试）
cd frontend && npm run build      # 前端构建
cd frontend && npm run type-check # 类型检查（vue-tsc：.ts + .vue 的 script 与 template）
```

---

## 运行 / 环境变量

后端**只**监听 Unix Socket，由 nginx / caddy 等把 HTTP 与 WS 反代到该 socket 的
baseurl 前缀下；也可直接 `curl --unix-socket` 访问或本地反代到 127.0.0.1 调试。

| 环境变量 | 说明 | 默认 |
| --- | --- | --- |
| `TERMINAL_ADMIN_SOCK` | Unix socket 路径（唯一访问入口） | `$TMPDIR/terminal/app.sock` |
| `TERMINAL_ADMIN_BASEURL` | 前端资源 baseurl 前缀（空 = 根路径） | 空 |
| `TERMINAL_QUICK_CMDS_FILE` | 快捷指令持久化文件 | `$TMPDIR/terminal/quickcmds.json` |
| `TERMINAL_MASTER_KEY` | 快捷指令命令内容的加密主密钥（32 字节 base64/hex，**优先于**密钥文件） | 空 |
| `TERMINAL_MASTER_KEY_FILE` | 主密钥文件（缺失时自动生成 0600） | 与快捷指令文件同目录的 `master.key` |
| `TERMINAL_SESSION_DIR` | 终端会话临时目录（**应用停止时整目录清除**） | `$TMPDIR/terminal/sessions` |
| `TERMINAL_APP_HOME_TEMPLATE` | 应用用户 HOME / 工作目录模板（`%s` = APP NAME） | `/var/apps/%s/home` |
| `TERMINAL_APPCENTER_CLI` | 列出已安装应用的命令（失败时回退扫描应用根目录） | `appcenter-cli` |
| `TERMINAL_SHELL` | 终端使用的 shell | `/bin/bash` |

新终端会话以「当前登录用户」为默认：网关（nginx 等）在反代 unix socket 时附加
`X-Trim-Userid: <uid>` 请求头，后端按该 uid 运行会话（非 root 进程无法 setuid，因此
后端需以 root 启动）。这个默认值只在**用户于选人窗选了「当前登录用户」**时使用——
前端不会自己按它建会话；新建终端时可另行选择 ROOT 或应用用户。

### 应用用户（NAS 应用）的前置条件

以应用用户（`app:<APP NAME>`）启动会话时：

- **后端必须以 root 运行**：需要 `setuid` 到应用用户，非 root 会 `permission denied`。
- **应用列表来自 `appcenter-cli list`**：该命令需要 `OfficialAppUsers` 组权限（socket
  `/run/trim_app_cgi/rpcbroker`），普通用户直接执行会 panic。命令失败（未安装 / 无权限 /
  输出为空）时后端记录日志并**回退扫描应用根目录**（由 `TERMINAL_APP_HOME_TEMPLATE`
  反推，默认 `/var/apps`），功能不至于完全不可用。
- **应用用户的家目录必须存在**：它同时作为会话的 `cmd.Dir` 与 `HOME`，不存在会让
  `pty.Start` 失败，该应用会从列表中过滤掉。
- **系统不会给应用用户设 HOME**（`/etc/passwd` 里的 `/home/<app>` 并不存在），
  因此由本终端赋予 `HOME=/var/apps/<APP NAME>/home`；`HOME` 与 `cmd.Dir` 取同一路径，
  进入 bash 后 `~` 即该目录。
- **`HOME`/`PWD` 会从继承环境中剔除后再写入**：环境变量重复时后者生效，而父进程
  （appcenter 脚本经 bash 启动）自带 `HOME`/`PWD`，若不清除会顶掉目标用户的值，
  导致 `HOME` 错误、且符号链接家目录下提示符显示完整物理路径而非 `~`。

以 root 运行，例如：

```bash
export TERMINAL_ADMIN_SOCK=/tmp/terminal/app.sock
export TERMINAL_ADMIN_BASEURL=/app/terminal
./backend/terminal
```

nginx 反代示例（HTTP + WebSocket 都转发到 socket，并附加 NAS 用户头）：

```nginx
location /app/terminal/ {
    proxy_pass http://unix:/tmp/terminal/app.sock:/;
    proxy_http_version 1.1;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
    proxy_set_header Host $host;
    proxy_set_header X-Trim-Userid $uid;   # 网关传递当前 NAS 用户 uid
}
```

---

## 快捷指令的命令内容加密

用户往快捷指令里放的常常是 `mysql -uroot -p<密码>`、带 token 的 curl 这类东西，
所以**命令内容加密落盘**（AES-256-GCM），名称 / 是否自动回车仍是明文——名称是给人看的
标签，加密它反而让文件没法排查。

```jsonc
// $TERMINAL_QUICK_CMDS_FILE（版本 2）
{
  "version": 2,
  "commands": [
    { "id": "…", "name": "数据库", "auto": true,
      "content": { "v": 1, "ct": "<base64(nonce||ciphertext)>" } }
  ]
}
```

- **密钥**：优先 `TERMINAL_MASTER_KEY`（32 字节 base64/hex，由启动脚本 / 容器 secret
  注入），否则用 `TERMINAL_MASTER_KEY_FILE`（默认与快捷指令文件同目录的 `master.key`，
  缺失时自动生成，权限 0600）。**丢了主密钥，已加密的命令内容就解不回来**——备份数据
  目录时要连 `master.key` 一起备份。
- **AAD 绑定指令 id**：密文 AAD 是 `terminal:v1:quickcmd:<指令 id>:global`。把某条指令的
  密文剪到另一条指令上（或换主密钥）都会**解密失败并明确报错**（不会静默给一个空内容，
  否则用户一点保存就把服务端那份覆盖成空的）。
- **加密边界只在落盘那一层**：`GET/POST /api/quickcmds` 收发的 `content` 始终是明文，
  前端完全不需要知道这件事。
- **内容与格式逐字节不变**：只 trim 名称，命令内容原样保留（前导/行尾空格、tab、CRLF、
  多行都是命令的一部分）。
- **旧明文自动迁移**：旧版（版本 1 的明文 `content`，甚至更早的裸数组文件）**读到时就地
  加密重写**，进程启动时还会主动迁一次——前端只在打开快捷指令弹窗时才请求列表，光靠读时
  迁移兜不住「用户几个月不点它」。迁移保住内容与 `auto` 不变；内容为空或加密失败的条目会
  被换成**加密后的占位文案**「命令加密失败已清空，请重新添加」并关掉「自动回车」——
  磁盘上不会再留下明文的命令内容；迁移写不进去时读接口**报错**（而不是把明文端出去）。
- **威胁模型（如实写清，别夸大）**：这一层防的是「拿到磁盘快照 / 备份 / 卷拷贝的人直接读到
  明文命令」。它**不防**「已经能以同权限读取数据目录的攻击者」——`master.key` 就在密文旁边。
  想避免密钥与密文同放，用 `TERMINAL_MASTER_KEY` 从外部注入。
- **主密钥不可用时**（文件损坏 / 读不出来）：进程照常启动（终端是这台 NAS 的带外入口，
  不该为一条快捷指令把整个终端停掉），但快捷指令的读取与保存都会明确报错，
  **绝不退化成写明文**；日志里会有一行「快捷指令加密不可用」。

---

## HTTP API

| 方法 & 路径 | 说明 |
| --- | --- |
| `GET /api/info` | 运行时信息（socket/baseurl/会话目录/shell/home/版本/**进程实例 `bootId`**/nasUser/trimUid/currentUid） |
| `GET /api/sessions` | 活动会话列表（id/创建时间/最近活动/历史大小/是否退出/**运行用户显示名 `user`**） |
| `GET /api/apps` | 可选的应用用户列表（`appcenter-cli list` 的 APP NAME，已过滤 `trim.*` 与不可用项） |
| `GET /api/home` | 当前登录用户的家目录与是否存在（只读；`dir` 取自 `/etc/passwd`，`exists` 为磁盘上是否真有该目录） |
| `POST /api/home` | 创建当前登录用户的家目录（用户确认后调用；幂等；只会建请求用户自己在 `passwd` 里的目录，需 root 权限） |
| `GET /api/session/history?id=` | 会话历史内容（取末尾 ≤4MB） |
| `POST /api/session/clear?id=` | **清空**会话历史临时文件（前端"清屏"同步调用） |
| `DELETE /api/session?id=` | 终止会话（唯一终止路径；关闭标签页时调用） |
| `GET /api/quickcmds` / `POST /api/quickcmds` | 快捷指令列表 / 整体保存（原子写；`content` 明文收发、密文落盘） |

### 静态资源缓存

前端资源由后端直出并逐类设置 `Cache-Control`：

| 资源 | 缓存头 | 原因 |
| --- | --- | --- |
| `index.html`（含 SPA 回退） | `no-cache, must-revalidate` | 运行时才注入 `<base href>`，缓存住会把旧页面钉在浏览器里 |
| `assets/**`（Vite 产物） | `public, max-age=31536000, immutable` | 文件名带内容哈希，内容变则文件名变 |
| 根级其它静态文件 | `public, max-age=86400` | 文件名无哈希，给一天折中 |

---

## 终端协议（前端 ↔ 后端）

- **单挂载点**：一个会话同一时刻只有一个操作端。新挂载顶掉旧端：旧端先收到
  `\x1b]detached\x07`，随后以 WS **close 4001**（reason `detached`）关闭；被顶掉端的
  输入与尺寸请求在服务端被丢弃。前端据此进入 `detached` 状态并**不自动重连**，
  需要用户点「重连」显式夺回。
- **连接**：`WS /terminal?id=<id>`；`id` 为空时后端新建会话，并先回一帧
  `\x1b]id;<id>\x07` 通知前端取得会话 id；`id` 存在则先回放历史文件内容（≤4MB，
  每帧 ≤32KB），再发 `\x1b]ready\x07` 后进入实时流。
- **新建会话的用户**：`WS /terminal?user=root` → 以 root 运行；`user=app:<APP NAME>` →
  以该 NAS 应用用户运行（`HOME` 与工作目录均为 `/var/apps/<APP NAME>/home`）；
  不带 `user` 参数 → 以网关 `X-Trim-Userid` 指定的 NAS 用户运行；`user=<uid>` → 指定 uid。
  解析失败（应用名非法 / 无同名系统用户 / 家目录不存在 / 非法 uid / 非数字的
  `X-Trim-Userid`）时回一帧错误文本并关闭连接；**不再静默回退**成某个默认用户。
- **数据**：文本帧双向；`\x1b]resize;<cols>;<rows>\x07` 调整 PTY 尺寸；
  `\x1b]ping\x07` 心跳不写入 PTY；进程退出时后端发 `\x1b]exit\x07` 控制帧；
  挂载时后端发现该会话已不存在，会回一帧错误文本 + `\x1b]gone\x07`（前端**只认这个
  控制帧**，不按文本匹配）。单帧 ≤1MB、整条消息（分片累积）≤4MB、`resize` 行列 ≤1000，
  超限即断开；`POST /api/quickcmds` 请求体 ≤1MB（超限 413）。
- **关闭**：浏览器断开只解除挂载、**不杀会话**（会话继续在服务器端运行并写入历史
  文件），刷新页面后重新挂载即恢复；关闭标签页调用 `DELETE /api/session?id=` 才终止。

---

## 许可

[MIT](LICENSE)