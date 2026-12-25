# Terminal — 布局 / 浮层 / 标签（gotchas）

> 从 `AGENTS.md` 第 5 节拆出（主文件只留标题索引）。改相关代码前先读本文件：
> 每条都是踩过的坑与实测结论，不要凭直觉改回去。

- **浮层与「终端区域」对齐（弹窗的尺寸依据）**：终端区域 = `.app-shell`
  （高度 `--vvh`、顶部偏移 `--vvt`）**减去顶栏**（`--tabbar-h`，移动端含第二行；
  `useViewportHeight()` 实测 `<header>`，`onMounted` 首测 + `ResizeObserver` 跟踪，
  断点切换/功能名折叠/旋转后自动更新）**再减去底部辅助键条**（`--keypad-h`，移动端才有，
  由 KeypadBar 自报，见上）。**所有弹窗统一用 style.css 的 `.term-region-center`**
  （定位带 = 终端区域本身）：快捷指令列表 / 快捷指令编辑 / 新建终端 / 设置 / 确认框
  （`ConfirmDialog`，含关标签、删除快捷指令、root 二次确认）：`top: calc(var(--vvt,0px) +
  var(--tabbar-h,0px))`、`height: calc(var(--vvh,100dvh) - var(--tabbar-h,0px) -
  var(--keypad-h,0px))`；面板在带内**垂直居中**并用 `max-h-[90%]` 限高
  （= 终端区域的 90%，上下各留 5%）——内容短时保持自然高度（**不与终端区域等高**），
  超出时面板自身滚动。定位带 `px-4`（只留左右内边距）：纵向余量由 90% 上限 + 居中给出，
  再加纵向 padding 会让实际高度小于 90%。
  ⚠️ 定位带横跨整宽、**必须 `pointer-events: none`**，面板侧 `pointer-events: auto`——
  否则「点弹窗外侧关闭遮罩」的点击会被定位带接住，面板四周的点击全部失效（实测如此）。
  不要退回 `fixed inset-0` 居中：它相对布局视口，iOS 键盘弹起时布局视口不缩、弹窗会被
  键盘盖住，也会越过顶栏；也不要用「面板撑满带高」的写法，那正是被废弃的旧行为。
  **不要**用 `100vh/50vh`（iOS 键盘弹起/地址栏收合只改可视视口，vh 会算错）、
  **不要**用 `bottom: 0`（相对布局视口，键盘弹起时壳层底边被 `--vvt` 下移后错位）、
  **不要**在 CSS 里按 TabBar 的 padding/border 拼算顶栏高（改结构即失准；移动端第二行
  实测盒高比 `min-h-10` 多 1px，拼算会差 1px）。三个变量都写了回退值（缺失按 0），
  缺失时不会塌高。
  使用情况：各弹窗都是 `.term-region-center` + 面板 `max-h-[90%] pointer-events-auto`
  （宽度分别是 `max-w-lg`（快捷指令列表）/ `max-w-md`（快捷指令编辑）/ `max-w-sm`
  （新建终端、设置、确认框））；窄屏/键盘弹起时会变成内部滚动，别把 `overflow-y-auto`
  （设置、编辑、确认框）与内层列表的 `flex-1 min-h-0 overflow-y-auto`（快捷指令、选人窗）删掉。

- **toast 垂直定位（定位带 = 顶栏第一行，不要写死 top 值）**：`Toast.vue` 的定位带是
  **顶栏第一行**（标签条那一行）：`top: var(--vvt, 0px)`（与 `.app-shell` 同一基准，
  键盘弹起时不脱节）+ `min-height: var(--tabbar-primary-h, calc(3rem + env(safe-area-inset-top, 0px)))`
  + `flex flex-col items-center justify-center`，toast 在带内垂直居中。**不要退回
  `fixed top-3`**（12px，桌面 48px 高的第一行下会骑跨到标签栏与终端的分隔线上，实测
  用户就是这么反馈的）；**也不要用 `--tabbar-h`**：移动端它含第二行功能键，
  拿它居中会让 toast 落到第二行/分隔线上（实测 390×844 下 `--tabbar-h`=90、第一行=48）。
  `--tabbar-primary-h` 由 `useViewportHeight()` 实测 `.tabbar-primary`（与 `--tabbar-h`
  同一套 ResizeObserver，同时观察 header 与第一行），**不要在 CSS 里拼算**。
  多条同时出现时：装得下就整组居中，装不下时容器靠 `min-height` 向下扩展（第一条贴第一行
  顶部、后续往下排），**不会溢出到屏幕顶部之外**（刘海/状态栏下不会半条看不见）。
  实测（Playwright + 真实产物，桌面 1280×800 / 平板 1024×768 / 移动 390×844 三档）：
  单条 toast 中心 24.0 = 第一行中心 24.0、矩形 5..43 落在第一行 0..48 内；多条（2 条）
  时第一条 top=0、第二条 top=46，无溢出。

- **面板内的提示气泡要用本面板的 ref，不能 `document.querySelector`**：所有标签的面板都留在
  DOM 里（非激活面板只是 `visibility:hidden`），`document.querySelector('.term-copy-toast')`
  永远命中**第一个**标签的气泡 → 提示落在隐藏面板上，用户看不到。用
  `toastEl` 模板 ref（`TerminalPane.vue` 的 `showToast`）。

- **标签重命名：模板 ref 在 `v-for` 里会变成数组 + 「点别处」不能只靠 blur**：`TabBar.vue`
  的重命名输入框写在 `v-for` 内，`ref="renameInput"` 会被 Vue 收集成 `HTMLInputElement[]`，
  `renameInput.value?.focus()` 于是抛 `focus is not a function`（实测控制台报
  `O.value?.focus is not a function`、`document.activeElement === BODY`）→ **输入框拿不到焦点**，
  接着「双击后填不填内容、点别处都不会结束重命名」（没有焦点就没有 blur）。
  两处都别改回去：① 用**函数式 ref**（`setRenameInput(el)`，`el instanceof HTMLInputElement`
  再赋值）；② 结束重命名不只靠 `@blur`，另有捕获阶段的 `document` `pointerdown` 监听
  （`onDocPointerDown`：目标不在输入框内就 `commitRename()`），因为某些点击（xterm 的
  `mousedown` 会 `preventDefault`）不会转移焦点、也就不会有 blur。统一走 `endRename(commit)`：
  `commit=true` 提交（空值 → 恢复默认标题，即取消重命名）、`commit=false` 给 Esc 丢弃改动；
  重复调用幂等（blur 与 pointerdown 可能都触发一次），卸载时记得移除监听。

- **标签上的用户标注（`终端N:<用户>`）**：默认标题 = `t('tab_placeholder_user')`，用户显示名
  由 `Tab.userLabel` 提供——新建标签时用 `sessions.labelForSpec(spec)`（`root` / `app:<APP NAME>`
  取 APP NAME / `nas` 取 `/api/info` 的 `nasUser.username`），**恢复的标签用后端
  `/api/sessions` 上报的 `user`**（`sessionInfo.User = Session.username`，即实际 setuid 到的
  用户名），因此刷新/重启后 root 或应用用户会话不会被误标成登录用户。改这里时别退化成
  「一律用当前登录用户」。手动重命名（`tab.title` 非空）优先、不带后缀。
  **恢复的标签还必须带上原 userSpec**：`/api/sessions` 每条会话都回报 `userSpec`
  （后端在 `Session.spec` 里记住了创建时的 `user=` 参数，见 `sessions.go`/`terminal.go`），
  `restore()` 用 `specForUser(s.userSpec)` 映射回 `nas` / `root` / `app:<APP NAME>`。
  否则会话被后端重启带走后，TerminalPane 自动重建时会退化成 `nas`——root/应用用户的标签
  会悄悄变成登录用户 shell，而标签名还显示着原用户（实测踩过）。别用运行用户名去猜
  （分不清 NAS 用户名和应用名）。

- **前端不自行进入 bash（没有会话就弹选人窗，后端重启就清空全部标签）**：
  这是用户明确要求的行为，改代码时不要退回「没会话就自动以登录用户建一个」。
  三条规则：
  1) `store.restore()` 只恢复 `/api/sessions` 里**仍在运行**的会话（按 `exited` 过滤）；
     过滤后为空（或请求失败）
     → 置位 `needsUserPick`，`TabBar` 的 watcher 弹 `UserPickDialog`，**不建会话**。
     用户关掉弹窗 = 停在无标签状态（点「+」可再选），与关掉最后一个标签后的状态一致。
  2) 页面未关闭而后端重启：本端 WS 掉线（`TerminalPane` 的 `onclose`，且该标签
     `tab.id` 非空 → 调 `store.watchBackendRestart()`）或点「重连」拿到
     `session not found`（`handleData` → `store.handleSessionGone(uid)`）时，**主动探测**
     `/api/info` 的 `bootId`：变了 = 后端换了进程 → `resetForRestart()` 清空全部标签、
     置位 `needsUserPick`、toast `conn_backend_restarted`。**不发 DELETE**（新进程里没有
     这些会话）；**绝不用旧 id 或原 userSpec 静默重建会话**（曾经的行为，已删）。
  3) 只是某个会话不存在、`bootId` 未变（如另一台设备关掉了它）→ 只 `removeTab(uid, false)`
     清掉那一个标签 + toast `conn_session_gone`，其他标签与它们的 WS 都不动；
     若最后一个标签也没了才弹选人窗。
  探测细节：`probeBackend()` 三态（`restarted` / `same` / `unreachable`）且 inflight 去重
  （多个标签同时掉线只发一次请求）；`watchBackendRestart()` 按
  `PROBE_DELAYS_MS = [0,1s,3s,8s,15s,30s]` 有界重试（新进程起来前 `/api/info` 会失败），
  循环全局唯一、标签清空即停；拿到 `same` 就停止（网络/代理抖动不误清标签）。
  老后端没有 `bootId`（或本页没记下基线）时一律按 `same` 处理，退化成「逐个清标签」，
  结果仍收敛到「无标签 + 选人窗」。
  验证方式（本次用的）：真实前端产物 + 假 WS 后端（Node 实现 `/api/info` 的 bootId、
  `/__control/restart` 模拟重启并断开 WS）+ headless Chromium 跑 7 个场景
  （脚本在 `/tmp/e2e/`，未入库）；沙箱里 PTY 建不起来，只能用假后端建会话。

- **标签恢复的时序**：`App.onMounted` 先 `loadInfo`（记下 `bootId`）再 `restore`；
  有会话可恢复时标签一出现就已按 id 挂载，**无会话可恢复时不建会话**——store 置位
  `needsUserPick`，`TabBar` 的 watcher 立刻弹选人窗（此时页面上就是「无标签 + 选人窗」，
  与关掉最后一个标签后的状态一致）。别把「无会话就自动建一个」加回来（用户明确要求
  前端不自行进入 bash）。

- **功能名折叠**：`labelsOn` 控制桌面功能名显示；仅**手动**展开（《》按钮），
  溢出**自动收起**；不要恢复旧的“宽度检测自动展开”逻辑。

- **应用用户列表缓存（不要改回「每次打开弹窗都请求」）**：`stores/appUsers.ts` 把
  `/api/apps` 结果（`apps` + `homeTemplate`）缓存在**内存**里——冷启动时由
  `App.onMounted` 调一次 `load()`（新建终端一律弹选人窗，故不再有条件），
  `UserPickDialog` 每次打开只走
  `ensureLoaded()`（有缓存即返回，正常不发请求；仅当启动预取失败、缓存为空时才补一次），
  需要最新列表由弹窗的刷新按钮触发 `load()`。应用**置顶名单**（`pinned`）反过来只落
  localStorage（`terminal-pinned-apps`，数组顺序 = 置顶先后，先置顶的排更上面；取消置顶即
  回到后端原顺序），**不落后端**、也不随 `load()` 清理（`/api/apps` 失败回空列表时清理会把
  用户置顶全抹掉）。列表排序一律走 `orderByPin()`（返回新数组，不改 store 里的 `apps`）。
  置顶按钮**在应用条目卡片内部右侧**（卡片是 div：外层承载边框/hover，里面放「选中」与
  「置顶」两个 button——button 不能嵌套），只有图标、无文字。应用列表的滚动容器必须留
  `pr-3`（配 `-mr-3` 保持条目宽度）：iOS/Android 的滚动条是**浮层**（不占内容宽度），
  留白不足会直接压在条目右边框与置顶按钮上（实测 4px 时 30 条全被压住，12px 时 0 条）。
  缓存**不落 localStorage**，所以
  「每次前端冷启动都重新拉取一遍」是天然结果；加载失败不置 `loaded`（避免用空列表假装
  加载成功），下次打开自动重试。`load()` 用 inflight promise 做并发去重：冷启动预取与
  弹窗首次打开同时触发也只有一次请求。刷新失败时保留旧列表（只在标题行提示错误），
  不要把 `apps` 清空。

- **大屏触屏（iPad）不能被宽度断点判成桌面**：`md:`（768px）只表示「屏幕宽」，iPad 的 CSS
  宽度是 768 / 834 / 1024px（横屏更大），全部 ≥768 —— 于是被当成桌面，底部辅助键条
  （`KeypadBar`）被 `md:hidden` 整条隐藏，触屏上再也没有 ESC/Tab/Ctrl/Alt/方向键可用。
  所以键条显隐一律走 `composables/useMobileLayout.ts`（触屏 **或** 窄视口），
  **不要写回 `md:hidden`**；TabBar 的功能行仍按 `md` 断点（iPad 上显示更全的桌面行是刻意的，
  含移动端第二行没有的搜索）。
  另注意键条**每个标签一个实例**（在 TerminalPane 内，非激活面板用 `visibility:hidden` 隐藏，
  **高度仍非 0**）：写测试/脚本判断「哪个键条可见」不能用「高度 > 0」，要用
  `!el.closest('.invisible')`；修饰键（Ctrl/Alt/Shift）状态是**每个面板各一份**，
  只有键条页状态是模块级共享的。
  另注意 `(hover: none) and (pointer: coarse)` 在接了鼠标/
  触控板后会失效（WebKit/Blink 把**主**指针改报成 `pointer: fine`），故该 composable 还有
  「移动/平板 UA + `maxTouchPoints > 0`」兜底。
  验证方式（本次用的）：真实后端产物 + `socat` 把 unix socket 转 TCP + headless Chromium 的
  `Emulation.setDeviceMetricsOverride` + `setTouchEmulationEnabled` 逐场景独立启动，
  判定要按 **可见**（`getBoundingClientRect().height > 0`）而非「DOM 里有没有」——
  旧实现的 `md:hidden` 会留下 DOM 只隐藏显示，只看 DOM 会得出假阳性。

- **虚拟键盘适配（iOS 底栏不跟随的根因）**：`index.html` 的
  `interactive-widget=resizes-content` **只对 Chrome/Firefox for Android 生效**；
  **Safari 至今不支持**（WebKit 已实现，尚未随版本发布），iOS 上键盘弹起只收缩
  「可视视口」（`visualViewport`），布局视口与 `100dvh` 都不变。因此**不要把壳层高度
  退回 `100dvh`**：`.app-shell` 由 `useViewportHeight()` 写入的 `--vvh` 驱动，
  并用 `position: fixed; top: var(--vvt)` 钉在可视视口矩形上（键盘弹起时 iOS 会把可视
  视口下移，靠 `top` 跟随；若改用 `margin/transform` 会让文档高于视口而产生多余滚动，
  反过来干扰 `offsetTop`）。`--vvh/--vvt/--kb-safe-bottom` 三者是一组，缺一个就会
  出现「底栏被键盘盖住 / 与键盘之间多一条安全区空隙 / 终端不收缩」。
  纯 CSS 无法替代：`env(keyboard-inset-height)` 需要 VirtualKeyboard API（未启用），
  `@supports (height: var(--vvh))` 恒为假（`@supports` 条件含 `var()` 按规范判不支持）。
  改动后必须**真机或可视视口可收缩的环境**验证；CDP 的
  `Emulation.setDeviceMetricsOverride/ setVisibleSize` 在部分环境**无法**改变
  `visualViewport`，不能用来判定修复是否生效。
  **键盘判据不能只靠 `innerHeight − vv.height`**：Android 上本项目显式写了
  `interactive-widget=resizes-content`，键盘弹起时**布局视口（`innerHeight`）与可视视口
  一起收缩**，两者之差恒为 ~0，`--kb-safe-bottom` 永远不会置 0 → 键条与键盘之间多出一条
  安全区的空隙（iOS 不支持该指令、`innerHeight` 不变，所以 iOS 上碰巧正常）。现在
  `useViewportHeight()` 维护一个「无键盘时的布局视口满高」基线 `baselineHeight`：
  `inset = max(innerHeight − height, baselineHeight − height)`，iOS 走前项、Android 走后项。
  基线**只升不降**（键盘升起的中间帧会把基线污染成低值，之后反而判不出来），只有
  `window.innerWidth` 变化（旋转/分屏/拖窗口——键盘不改宽度）才把基线重置为当前高度。
  「只升不降」的副作用是地址栏收合抬高基线后、地址栏再出现会留下一个等于地址栏高度的
  伪 inset；它小于 `KEYBOARD_MIN_INSET`（80），所以阈值不能调小。
