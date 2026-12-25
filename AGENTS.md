# AGENTS.md — 给 AI 代理与开发者的协作指引

本文档面向在本仓库内修改代码的开发者与 AI 代理（agent），记录**关键约定、易踩的坑
与必须遵守的规则**，以降低误改风险、保持一致风格。风格与 `dsh` 仓库的 AGENTS.md 对齐。

> 文档分工：本文件是**规则与索引**；逐条踩坑细节在 `docs/gotchas-*.md`，改对应代码前先读。

---

## 1. 项目本质

- 本仓库是**本地 Web 终端**：Go 后端 + Vue 3 前端，最终产物是**单个自包含 Go 二进制**
  （前端 `dist` 经 `//go:embed` 打入 `backend/embed` 编译进二进制，产物 `backend/terminal`）。
- 它**只**通过 **Unix Socket** 访问（nginx/caddy 等前置反代把 HTTP/WS 转到该 socket 的
  baseurl 前缀），**无任何 TCP 监听**；baseurl 由后端运行时注入 `<base href>`。
- 部署以 **root** 运行，方能 setuid 以「当前登录用户（`X-Trim-Userid` 指定）」或
  root 运行终端会话。

---

## 2. 构建约定（重要）

- 前端用**相对 base**（`base: './'`）构建，**禁止**把 baseurl 硬编码进产物；真实
  baseurl 由后端在运行时注入 `<base href>`（见 `admin.go` 的 `rewriteIndexBase`）。
- 前端资源/API/WS 路径统一基于 `document.baseURI` 解析（`src/serverapi/index.ts` 的
  `runtimeBase()` / `wsUrl()`），不要依赖构建时的相对 `BASE_URL`。
- `Makefile` 与 `build.sh` 等价：前端 `dist` → `backend/embed` → `go build -o backend/terminal`，
  结束时 `rm -rf backend/embed`（**embed 目录构建后不存在属正常**）。
- 每次前端改动后在说“已生效”之前必须**重新构建**（`make dev`）并验证实际 URL；
  仅改源码不构建不会让已嵌入的二进制更新。
- **版本号经 `-ldflags` 注入**（`make release V=x.y.z` / `-X main.terminalVersion=`），
  不要改代码常量。
- 后端 `go clean -cache` 在每次构建前执行，是刻意行为（保证 embed 资产被编译进去）。
- **终端字体是内置资产**：`@automann/maple-mono-cn`（**只 import `regular.css` = Regular 400**）
  经 Vite 打进 `dist/assets/*.woff2`（约 220 个 unicode-range 切片、合计 ~9.4MB），
  因此 `dist` 约 11MB、最终二进制约 20MB，别再往里加字重（每加一个字重 +~9MB）。
  界面**不再从 CDN 拉字体**（index.html 里那几条 Google Fonts / Fontshare 链接已删除，
  不要加回来）；非终端区域一律用系统字体栈。

---

## 3. 架构要点与模块职责

**后端（Go，`backend/`）**

- `main.go` — 入口：解析环境 → 建目录 → unix socket **先绑定成功再进信号等待**
  （`listenAdminSocket`，失败即 `os.Exit(1)`；旧实现 bind 失败只打日志，进程会「活着但没有任何
  socket」）→ 等信号：先 `srv.Close()` 停入口，再终止全部会话、删 socket、**删会话临时目录**。
  另有**每进程唯一的 `bootID`**（经 `/api/info` 下发，见
  docs/gotchas-ui.md「前端不自行进入 bash」）。
- `config.go` — `RuntimeEnv` 全部来自环境变量（`TERMINAL_ADMIN_SOCK/BASEURL`、
  `QUICK_CMDS_FILE`、`SESSION_DIR`、`APP_HOME_TEMPLATE`、
  `APPCENTER_CLI`、`SHELL`、HOME/PATH/LANG）。
- `admin.go` — Admin mux：`/api/*` 路由（info / sessions / apps / session /
  session/clear / quickcmds）+ SPA（baseurl 注入 + `serveBytes` 逐类设 `Cache-Control`）
  + WebSocket `/terminal` 分发。`/api/info` 除运行时信息外还下发 **`bootId`**（进程实例
  标识）；`/api/apps` 返回弹窗用的应用用户列表（含 `homeTemplate`，前端据此提示家目录，
  不硬编码路径）；`GET/POST /api/home` 检测 / 创建**当前登录用户**在 passwd 里登记的
  家目录（见 `home.go`）。
- `sessions.go` — 会话管理：每个会话一个 PTY + 历史临时文件（**必须以 `O_RDWR` 打开**，
  否则 attach 回放 / history API 读会 EBADF）；`resolveRunUser` 解析 `user=` 参数与
  `X-Trim-Userid` 头（root / `app:<APP NAME>` 应用用户 / 指定 uid / NAS 用户；
  应用名非法或解析失败会**返回错误**，不再静默回退），非当前 uid 用 `syscall.Credential`
  切换用户；`attach` 在 `histMu` 内“回放历史 + 接管实时流”，保证字节不重不漏，并返回
  **被顶掉的旧连接**（单挂载点，见 docs/gotchas-backend.md）；
  `writeInput`/`resize` 只接受当前操作端的请求
  （`isOwner`，非操作端返回 `errNotOwner`）；
  pump 协程持续读 PTY → 追加历史文件 + 广播到已挂载连接（**写带超时**，见
  docs/gotchas-backend.md「会话清理与消息上限」）；`close()` 把「Kill 后被信号杀死」视为
  **正常终止**（否则 `DELETE` 会对运行中的会话回 404）。`user=` 里的未知值/非法 `X-Trim-Userid` 一律报错，不再静默回退。
- `home.go` — 登录用户的家目录：fnOS 安装后不一定建出 `/home/<用户>`，而 `/etc/passwd`
  里登记的路径本身是对的。`GET /api/home` 只读检测（返回 `dir` 与 `exists`）；`POST /api/home`
  在用户确认后创建并 `Chown` 给该用户（幂等，需 root；**只建请求用户自己**在 passwd 里的
  目录，不接受任意路径）。不复制 `/etc/skel`、不改权限，应用用户不走这条（见
  docs/gotchas-backend.md「登录用户的家目录可能不存在」）。
- `terminal.go` — WS 握手（自实现帧编解码）→ `id` 为空则新建（先发 `\x1b]id;<id>\x07`）
  或 `attach`（回放 + `\x1b]ready\x07`）；OSC 控制消息：`resize` / `ping` 不进 PTY；
  客户端断开**只解挂载不杀会话**；挂载成功即成为唯一操作端，旧连接由 `kickDetached`
  （`\x1b]detached\x07` + WS close 4001，持 `histMu` 写以免与 pump 的广播交错）通知并关闭。
  帧长/消息/`resize` 行列都有上限，会话不存在时附 `\x1b]gone\x07` 控制帧（见
  docs/gotchas-backend.md）。
- `quickcmds.go` — 快捷指令整体保存（tmp + rename 原子写，兼容旧明文/裸数组），请求体限 1MB；
  **命令内容 AES-256-GCM 加密落盘**（v2，AAD 绑定指令 id，见 `secret.go`）。
- `apps.go` — 应用用户（NAS 应用）支持：执行 `appcenter-cli list` 解析 **APP NAME**，
  过滤 `trim.*` 系统软件与「无同名系统用户 / 家目录不存在」的应用，按名排序后供
  `/api/apps` 返回；`resolveAppRunUser` 把 `app:<APP NAME>` 解析为 uid/gid/HOME
  （模板 `TERMINAL_APP_HOME_TEMPLATE`，默认 `/var/apps/%s/home`）。
  **该目录必须真实存在**——它是 `cmd.Dir` 与 `HOME`，不存在会导致 `pty.Start` 失败。
  `listAppUsers` 做**短缓存**（`appListTTL`）+ 命令超时（`appListTimeout`），失败不写缓存；
  并发用 `appListInflight` 单飞、**锁不覆盖子进程执行**（旧实现整段 CLI 期间持锁，连命中的
  缓存请求也被堵住）。

**前端（Vue 3，`frontend/`）**

- **强制 Composition API + `<script setup>` + TypeScript**。
- `App.vue` — 壳：TabBar + 终端面板区（标签用 `visibility` 隐藏以保持尺寸/WS 存活）+
  各弹窗（快捷指令 / 设置 / 确认）；启动顺序：`loadInfo` →（预取一次应用用户列表，见
  docs/gotchas-ui.md「应用用户列表缓存」）→ `restore`。
  **用户不再有全局「启动用户模式」**：`restore` 只恢复
  `/api/sessions` 里仍在运行的会话，**无会话可恢复时不再自动建会话**，而是置位 store 的
  `needsUserPick`，由 `TabBar` 弹 `UserPickDialog`（见 docs/gotchas-ui.md「前端不自行进入 bash」）。
- `TabBar.vue` — 顶栏：新建（常驻左侧）、标签条（拖拽/滚轮横滚、双击重命名、常驻
  关闭按钮；**标签宽度随标题文本自适应**，只用 `max-w-[220px] sm:max-w-[280px]` 兜底 +
  `truncate`）、桌面功能名（`labelsOn` 控制显示；《》手动折叠/展开 + 溢出自动收起）、
  移动端第二行功能键；**每次新建前一律弹 `UserPickDialog`** 选择会话用户（登录用户 /
  ROOT / 应用用户，两个常规选项必须在列表上方）。
- 字体：`style.css` 的 `--font-sans/--font-display/--font-mono` **全是系统字体栈**（不再有
  DM Sans / General Sans / JetBrains Mono 这些 CDN 字体）；终端字体是常量
  `TERMINAL_FONT_FAMILY`（`"Maple Mono CN"` + 系统等宽兜底），只在 `TerminalPane` 里用。
- `TerminalPane.vue` — 每个标签一个 xterm 实例 + WS（**单挂载点**：被其他设备接管时进入
  `detached` 状态——`markDetached()` 置状态、写提示行、弹 toast、`connected=false`，
  **不自动重连**，用户点「重连」即显式夺回）；xterm v6 + addons（fit/webgl/
  search/web-links/clipboard/unicode11）。**clipboard addon 是「只写不读」**：
  自定义 provider（`readText` → 空串、`writeText` → 组件自己的 `copyText`），
  因为默认的 `BrowserClipboardProvider` 会在程序发 `ESC]52;c;?BEL` 时用
  `navigator.clipboard.readText()` 读走系统剪贴板、再经 `terminal.input()` 把内容当**键盘输入**
  灌回 PTY——任何被 `cat`/`curl` 出来的内容都能这样拿到你的剪贴板（多数终端默认禁止该「读」）。
  改成只写后，tmux/vim 的「复制到系统剪贴板」照常可用（实测剪贴板确实变成终端里发出的文本），
  而 OSC 52 读不再往 PTY 灌任何字节（实测 inputTotal 不变）；顺带让 http 部署下 OSC 52 写入也不报错。
  注意：顶栏「粘贴」按钮是**另一条独立路径**（直接 `navigator.clipboard.readText()` 后 `sock.send`），
  与这个 addon 无关。**刻意不加载 `SerializeAddon`（无导出需求，要用再加回）**；
  **终端不支持显示图片**：`@xterm/addon-image` 已从依赖中彻底移除，**不要加回来**
  （iip/sixel 默认 `storageLimit` 128MB、pixelLimit 数百万像素：终端里 `cat` 一个恶意文件
  就能驱动解码/缓存；移除前实测推一段 iip 序列会真的生成图片节点）。主题（深色黑底绿字 / 浅色米白
  黑字）、字号（来自 settings store）动态应用；会话控制帧处理（`\x1b]id;` /
  `\x1b]ready\x07` / `\x1b]exit\x07`）；搜索悬浮框；鼠标选中自动复制（桌面端）；
  **移动端长按选词并自动复制**（`handleLongPress` → `selectWordAt`：按触摸坐标算列/行 →
  按 `wordSeparator` 切词 → `term.select()` → 由 `onSelectionChange` 统一复制 + toast。
  系统文本选择器/原生菜单已按需求移除）；**移动端单指触摸滚动自研**（xterm 锁定 6.0.0
  stable 无触摸代码，组件内 `scrollByPixels` 把纵向位移换算成行数调 `term.scrollLines()`，
  详见 docs/gotchas-terminal.md「xterm 锁定 6.0.0」）；**iOS 第三方输入法
  双保险**：`installImeFallback`（composition 补发）+ composition 期键盘守卫
  （`attachCustomKeyEventHandler`，拦替代码键，见 docs/gotchas-terminal.md「xterm 锁定 6.0.0」第 8 条）；辅助功能键
  （`KeypadBar`）按键修饰符输入一次后自动解除；
  向 `paneControls` 注册命令入口（paste/clear/reconnect/search/focus/send）。
  **不要在容器上另挂 paste 监听**：xterm 自己在 `.xterm`/textarea 上监听并 `stopPropagation()`
  （终端路径不冒泡到容器），容器上那份只会截走**搜索框**的粘贴灌进 PTY（已删）。
- `KeypadBar.vue` — 移动端辅助键条（**两页**：第一页 ESC/Tab/Ctrl/Alt/Shift/Insert/←↓→/符号
  `/-=".`（`.` 在 `"` 右侧）；
  第二页第一行 `!@#$%^&*`，第二行依次是 , ; [ ] \ ` ( )（8 个；反引号在 `\` 与 `(` 之间））；
  方向键与符号键都带 `data-key`（基础字形/字符，上档时键面会变，脚本按它定位）；
  两侧的切页控件是**竖长条按钮**（`navCls`：`w-4` + `self-stretch` → 宽 16px、与两行按键
  等高，浅底 + 圆角，带 `title`/`aria-label`），**不是纯 glyph 提示**。
  **Shift 是上档锁定**（不是「输入一次自动解除」）：锁定时符号键发上档字符
  （`.→<` `,→>` `/→?` `;→:` `"→'` `[→{` `]→}` `\→|` `-→_` `=→+`，见 `SHIFT_MAP`），
  **方向键也上档**：←→ Home/End、↑↓ PageUp/PageDown（`SHIFT_CURSOR`，键面显示两字母缩写
  **HM/ED/PU/PD**，序列 `\x1b[H` / `\x1b[F` / `\x1b[5~` / `\x1b[6~`，与 xterm 真实键盘一致；
  长按连发走的也是上档序列）。方向键按钮**只监听 mouse/touch 的 down/up，没有 @click**——
  脚本测试必须用**真实鼠标点击**（`page.mouse.click`），`element.click()` 派发不到 mousedown，
  会误判成「没发出序列」。
  并给这些键加 `!bg-brand/15 !text-brand` 着色表示「已上档」；**键面文字也换成上档字符**
  （`label(ch)`，与发出的字符始终一致——不要只改颜色或只改文字，两者都要），
  一直有效到再点一次 Shift。符号键带 `data-key`（基础键，不随上档变化）：脚本/测试按它定位，
  别按键面文字找（上档时会变）。
  因此 `TerminalPane.vue` 里「修饰键输入一次后自动解除」**必须排除 shift**（只清 ctrl/alt）。
  显隐由 `v-if="mobileLayout"`（`useMobileLayout()`）控制，**不用 `md:hidden`**
  （iPad 宽度 ≥768px 会被宽度断点判成桌面而丢掉整条键条，见 docs/gotchas-ui.md「大屏触屏」）；
  **切页**：`useKeypadPage()`（模块级共享的当前页，切标签不跳页）提供 `step(±1)`，
  `step` **夹取不循环**（到边界即停）。切页**只靠点按钮**：**第一页只在右侧**显示「›」
  （进入第二页），**第二页只在左侧**显示「‹」（回到第一页）——两侧不同时出现，因此结构上
  不存在循环。**不要加回触摸滑动切页**（`@touchstart.prevent.stop` 要保留原样，只做阻止
  浏览器合成鼠标/长按菜单，不再兼记录滑动起点）。
  **平板档（`useWideLayout()`，即 md 断点 ≥768px）两页并排同时显示、无切页按钮**。
  键码显示用完整 `Insert`（不是 `Ins`）。
  长按连发；修饰键（Ctrl/Alt/Shift）变色指示按下态，输入一次后自动解除；
  所有非长按键采用 `@click` + `@touchstart.prevent` 双保险确保移动端可靠触发；
  底部内边距用 `--kb-safe-bottom`（键盘弹起时为 0，见下条）。
  ⚠️ 两页的按键要**各自只写一遍**（用 `v-if="wide || page === N"` 控制显隐，而不是把两套
  模板复制到「手机档」和「平板档」两支里）；新增标点/按键时只改数据数组，别复制按钮。
  ⚠️ 根节点的 `@touchstart.prevent.stop` 必须保留：它阻止浏览器把触摸合成为鼠标事件与
  长按菜单（单次按键的 `@click` + `@touchstart.prevent` 双保险依赖这一点），与切页无关。
  **高度上报**：根节点带 `data-keypad-bar`，挂载时用 `syncKeypadHeight()`
  （`composables/useKeypadHeight.ts`）把自己的实测高度写进 `--keypad-h`，并用
  ResizeObserver 跟踪（键盘弹起会改 padding-bottom）；卸载后 nextTick 再同步一次
  （多实例：每个标签一个键条，先卸载的那个不能直接把变量清零）。
- `main.ts` — 入口：`import '@automann/maple-mono-cn/regular.css'`（内置终端字体）+
  `document.fonts.load('16px "Maple Mono CN"', 'Aa中0')` 提前预热（App 挂载/会话恢复/握手
  期间通常已就绪）。框架条件：**设置里选的是「系统字体」（localStorage 的
  `terminal-font-family === 'system'`）时不预热**，那几百 KB 的 woff2 切片根本用不到。
  **终端字体只在这里 import 一次**，别在别处再引其它字重。
- `composables/useKeypadPage.ts` — 辅助键条的**当前页**（0/1）与翻页 `step(±1)`；
  `step` **夹取不循环**（到边界即停）；模块级共享，所有标签的键条同步同一页。
- `composables/useMobileLayout.ts` — 两个布局判据：
  **`useMobileLayout()`：是否按移动端（触屏）布局渲染**（当前唯一使用者是 `KeypadBar`）：
  判据 = 窄视口（<768px，保留旧行为）**或**触屏（`(hover:none) and (pointer:coarse)`，
  另有「移动/平板 UA + `maxTouchPoints > 0`」兜底，覆盖接了触控板后主指针变
  `pointer: fine` 的情况）。**`useWideLayout()`：是否宽布局（md 断点 ≥768px）**，
  供键条「平板档两页并排」判断（与 TabBar 桌面功能行同一条线，别另发明断点数值）。
  两者都是模块级单例 ref + matchMedia change 监听，无生命周期钩子。
- `composables/useKeypadHeight.ts` — **底部辅助键条高度（`--keypad-h`）**：由
  `KeypadBar.vue` 调用，取任一可见键条实例的实测高度写入 `<html>`（无键条时 0）。
  弹窗的「终端区域」要扣掉它，见 docs/gotchas-ui.md「浮层与终端区域对齐」。
- `composables/useViewportHeight.ts` — **虚拟键盘适配（App 壳层调用一次）**：监听
  `visualViewport` 的 `resize`/`scroll`，把可视视口几何写入 `<html>` 的 CSS 变量：
  `--vvh`（可视视口高度 = `.app-shell` 高度）、`--vvt`（可视视口相对布局视口的位移 =
  `.app-shell` 的 `top`）、`--kb-safe-bottom`（键盘弹起时 0，覆盖键条的安全区内边距）、
  `--tabbar-h`（**实测**顶栏高度，见 docs/gotchas-ui.md「浮层与终端区域对齐」）、
  `--tabbar-primary-h`（**实测顶栏第一行**＝标签条那一行的高度，toast 的定位带，
  ResizeObserver 同时观察 `header` 与 `.tabbar-primary`，见 docs/gotchas-ui.md「toast 垂直定位」）。
  不用 `100dvh` 的原因见 docs/gotchas-ui.md「虚拟键盘适配」。
- `stores/` — `sessions`（标签 + userSpec + userLabel + 恢复/关闭 + **后端重启探测**
  `bootId`/`probeBackend`/`watchBackendRestart`/`handleSessionGone` + **`needsUserPick`**
  选人窗信号，默认标题为 `终端N:<用户>`，见 docs/gotchas-ui.md「标签上的用户标注」、
  「前端不自行进入 bash」）、`settings`（**终端字号 + 终端字体**，
  都只存 localStorage：`terminal-font-size` / `terminal-font-family`）、`quickCmds`、
  `toast`、`paneControls`（**按标签 uid 的注册表**，
  顶栏按钮通过激活 uid 解析，避免后台标签覆盖）、`appUsers`（应用用户列表**内存缓存** +
  **浏览器本地的置顶名单**，冷启动预取一次，见 docs/gotchas-ui.md「应用用户列表缓存」）。
- `serverapi/index.ts` — `runtimeBase()` / `wsUrl(id?, user?)` / `api.*`。
- `i18n/zh.ts` `en.ts` — 文案集中管理；`composables/useTheme.ts` `useI18n.ts`。

---

## 4. 必须遵守的规则（Agent 优先）

1. **不要破坏“运行时 baseurl”机制**：前端资源/API/WS 一律走 `runtimeBase()` /
   `document.baseURI`；后端 SPA 服务统一走 `rewriteIndexBase`。
2. **不要硬编码平台路径**：一律经 `TERMINAL_*` 环境变量（socket / baseurl / 各类文件）。
3. **会话用户逻辑不可回归**：**没有全局「启动用户」设置**，用户是**标签级**的
   `Tab.userSpec`（`wsUrl` 的 `user=` 参数：`nas` 不带参数 / `root` / `app:<APP NAME>`）；
   恢复/挂载的会话保持原用户；**每次新建终端**必须弹 `UserPickDialog`
   （登录用户 / ROOT / 应用用户列表，**两个常规选项必须保留在列表上方**：
   登录用户按钮直接显示当前 NAS 用户名（`/api/info` 的 `nasUser.username`，解析不到才退回
   文案），ROOT 右侧「应用用户」标题旁紧邻刷新按钮、不显示数量）；
   **冷启动/刷新时无会话可恢复 → 不建会话，改为弹选人窗**（见
   docs/gotchas-ui.md「前端不自行进入 bash」）。
   `UserPickDialog` 的关闭（× 按钮 / 点弹窗外侧）**只关弹窗、不建会话**（新建只发生在
   `@pick`）；ROOT 选项红边框红字、点击后二次确认。
   选中「登录用户」后先 `GET /api/home` 检测家目录，缺失时弹 ConfirmDialog 让用户确认，
   确认后 `POST /api/home` 创建再建会话；取消则不建会话（见 docs/gotchas-backend.md
   「登录用户的家目录可能不存在」）。
4. **关标签 = 终止「运行中」会话的唯一路径**：调用 `DELETE /api/session?id=`；浏览器断开
   只是“解挂载”，会话继续运行并写历史文件（**已退出**的会话由后端自动回收，见
   docs/gotchas-backend.md）。
5. **清屏必须同步**：前端 `term.clear()` 同时调用 `/api/session/clear` 截断历史文件。
6. **前端状态**：优先 Composition API；共享状态进 Pinia；可复用逻辑进 composables；
   i18n / 主题 / 字号 / **应用置顶名单**只存 localStorage（都不持久化到后端）。
7. **v-model 禁止绑定表达式**：如 `v-model:visible="x !== null"` 会编译报错，
   改用 `:visible` + `@update:visible`。
8. **中文注释习惯**：现有代码中文注释为主，新注释保持项目风格。
9. **文本选择只在终端区域可用**：`style.css` 在 `body` 上全局 `user-select: none`
   （另加 `-webkit-touch-callout: none` 关掉 iOS 长按原生菜单），仅 `.term-container`
   与表单控件（`input`/`textarea`/`select`/`[contenteditable]`）恢复 `text`。
   终端内的复制走 xterm 自绘选区（不依赖原生选择），**不要**为了「能选中」把
   `user-select: text` 加回 `.xterm` 及其祖先/后代——那会在 DOM 渲染器下产生
   「原生高亮 + xterm 选区」双重高亮；表单控件那条也不能删，否则输入框无法编辑。
10. **一个会话同时只有一个操作端（单挂载点，语义不可回归）**：后端 `Session.conn` 就是
   唯一挂载点，`attach` 换主并返回旧连接，handler 用 `kickDetached` 通知旧端
   （`\x1b]detached\x07` + close 4001）；被顶掉端的输入/尺寸在服务端被丢弃。
   前端收到后进 `detached` 状态（提示 + **不自动重连**，否则两端会互相顶号），
   点「重连」= 显式夺回。**只影响这一个会话**：其他会话的 WS 一律不动。
   不要改成「多端同时挂载」，也不要给 detached 加自动重连。
11. **后端日志只在异常/失败时输出（用户明确要求安静）**：`logger().Printf` 只用于
    失败/降级/权限类信息（建目录失败、socket 被占用、admin server 报错、chmod 失败、
    `appcenter-cli list` 失败回退目录扫描、resize/写入报错…）。**不要再加生命周期或
    例行信息日志**：启动横幅（version/pid）、`listening on unix socket … baseurl …`、
    每个被过滤应用的 `skip … in picker`、`session … started/closed`、收到信号/停止——
    这些都已经删过一轮，别加回来。排查问题请临时加日志，而不是常驻 Printf。
12. **前端资源缓存头只在 `serveBytes` 设**：`index.html`（含 SPA 回退）必须
   `no-cache`（运行时才注入 `<base href>`），`assets/**` 强缓存 `immutable`。
   不要给 index.html 加长缓存，也不要把缓存头搬到 socket/反代层去配死。

---

## 5. 常见的坑（Gotchas）

条目较多，已按主题拆到 `docs/`：**改对应代码前先读对应文件**（主文件只留标题索引，
细节与实测记录都在子文件里）。

| 主题 | 文件 |
|---|---|
| 终端渲染 / 输入 / 触摸 | `docs/gotchas-terminal.md` |
| 布局 / 浮层 / 标签 | `docs/gotchas-ui.md` |
| 后端会话 / 用户 / 应用 | `docs/gotchas-backend.md` |
| 前端工程 / 工具链 | `docs/gotchas-frontend.md` |

### 终端渲染 / 输入 / 触摸（`docs/gotchas-terminal.md`）

- **addon-canvas 不要加回**
- **iframe 内必须用 xterm 内置 DOM 渲染器（`preserveDrawingBuffer` 压不住）**
- **iframe 里「移动窗口」型拖动，子文档收不到任何事件**
- **WebGL 上下文丢失必须摘掉 addon**
- **渲染器调试开关 `?nogl=1`**
- **xterm 锁定 6.0.0 stable（已从 6.1.0-beta 回退），触摸滚动/滚动条自行处理**
- **桌面端中文输入重复 = xterm 把同一次组合提交投递两遍，已在组件层去重**
- **终端字体可在设置里切换（Maple Mono / 系统字体），切换必须重测字符尺寸**
- **终端用的是内置 webfont，`open()` 前必须等它就绪（xterm 不会自己重测）**
- **移动端触摸与滚动的版本无关约束**

### 布局 / 浮层 / 标签（`docs/gotchas-ui.md`）

- **浮层与「终端区域」对齐（弹窗的尺寸依据）**
- **toast 垂直定位（定位带 = 顶栏第一行，不要写死 top 值）**
- **面板内的提示气泡要用本面板的 ref，不能 `document.querySelector`**
- **标签重命名：模板 ref 在 `v-for` 里会变成数组 + 「点别处」不能只靠 blur**
- **标签上的用户标注（`终端N:<用户>`）**
- **前端不自行进入 bash（没有会话就弹选人窗，后端重启就清空全部标签）**
- **标签恢复的时序**
- **功能名折叠**
- **应用用户列表缓存（不要改回「每次打开弹窗都请求」）**
- **大屏触屏（iPad）不能被宽度断点判成桌面**
- **虚拟键盘适配（iOS 底栏不跟随的根因）**

### 后端会话 / 用户 / 应用（`docs/gotchas-backend.md`）

- **历史文件必须以 `O_RDWR` 打开**
- **PTY 按用户切换依赖 root**
- **会话清理与消息上限（后端，别只改一半）**
- **会话控制帧不写入 PTY**
- **单挂载点（一个会话只在一台设备上进行）**
- **验证会话环境时的沙箱陷阱（曾导致误判）**（`buildSessionEnv` 的 HOME/PWD 同名竞争）
- **`appcenter-cli` 需要权限**
- **应用用户的 HOME 必须自己赋予**
- **HOME/PWD 必须唯一且不可被继承值覆盖**
- **登录用户的家目录可能不存在**（按 passwd 说的位置建出来，不另找替代目录）
- **部分应用没有同名系统用户**
- **外部部署行为**

### 前端工程 / 工具链（`docs/gotchas-frontend.md`）

- **TypeScript 锁 6.x，不要升到 7**
- **`tsconfig.json` 的 `include` 要含 `src/**/*.vue`**
- **`env.d.ts` 的 `declare module '*.vue'` shim 不会削弱检查**
- **快捷指令：保存失败的回滚快照必须在「改动之前」拍**
- **`useTheme()` 的媒体查询监听必须在闭包里持有自己的 MQL**
- **paneControls 按 uid 注册**
- **`crypto.randomUUID()` 是 SecureContext-only，http 部署不可用**

## 6. 命令速查

```bash
make dev              # 开发构建（默认）；make release V=x.y.z / make clean
./build.sh            # 等价脚本
cd frontend && npm run dev / build / type-check
cd backend && go vet ./...    # 需要 backend/embed 存在（可先放占位文件或直接 make）
```

## 7. 新增/修改时建议的自查清单

- [ ] 前端资源与 API/WS 是否走 `runtimeBase()` / `wsUrl()`？
- [ ] 是否硬编码了 platform 路径 / baseurl？
- [ ] 会话用户逻辑（`Tab.userSpec` → `user=` 参数：`nas` / `root` / `app:<APP NAME>`）是否保持
      「新建一律弹窗选择、**无会话/后端重启时弹窗而不自动建会话**、已有会话保持原用户」？
- [ ] 应用用户：`HOME`、`PWD`、`cmd.Dir` 是否都取 `TERMINAL_APP_HOME_TEMPLATE` 的同一路径
      （不一致会导致提示符不显示 `~`）？新增环境变量是否会被继承值覆盖？
- [ ] 应用列表：新增过滤条件是否同步了 `usableAppUsers` 与 `/api/apps` 的语义？
- [ ] 关闭标签 / 清屏是否走了对应 API？
- [ ] 标签默认标题（`终端N:<用户>`）新建走 `labelForSpec`、恢复走后端 `user` 字段？
- [ ] 前端改动是否已重新构建（`make dev`）并验证？
- [ ] 新增 Pinia store / composable 是否遵循现有结构？
- [ ] `npm run type-check`（vue-tsc）与 `vite build` 是否都通过？
- [ ] 版本号是否经 `-ldflags` 注入？