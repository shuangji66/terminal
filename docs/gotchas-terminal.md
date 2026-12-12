# Terminal — 终端渲染 / 输入 / 触摸（gotchas）

> 从 `AGENTS.md` 第 5 节拆出（主文件只留标题索引）。改相关代码前先读本文件：
> 每条都是踩过的坑与实测结论，不要凭直觉改回去。

- **addon-canvas 不要加回**：其 peer 仍是 `@xterm/xterm@^5`，与 xterm v6 冲突；
  WebGL 不可用时由 xterm 内置 DOM 渲染器兜底。

- **iframe 内必须用 xterm 内置 DOM 渲染器（`preserveDrawingBuffer` 压不住）**：本应用通常被
  桌面外壳（飞牛 OS 桌面等）嵌在 iframe 窗口里，「拖动窗口」= 移动 iframe 元素 → 合成器每帧
  重新光栅化 iframe 内容，此时 WebGL canvas 会整块掉字形/光标 —— 现象是**拖动时文字和光标闪，
  背景看着正常（主题背景同时画在 canvas 和 `.xterm-viewport` 的 CSS 背景上）、不错行不跳动，
  独立标签页不复现**。真机实测：`new WebglAddon(true)`（`preserveDrawingBuffer`）**仍然闪**，
  `?nogl=1` 换 DOM 渲染器才不闪。故 `TerminalPane.vue` 按 `window.self !== window.top` 选渲染器：
  **iframe 内 = DOM 渲染器（默认，不给用户开关）；顶层标签页 = WebGL**（平移顶层页面是纯合成
  操作、不需要重光栅，保留输出吞吐）。**不要**图省事改成「一律 DOM」（顶层白白损失吞吐），
  也**不要**退回「一律 WebGL」（桌面窗口里必闪）。
  机制侧实测（Playwright + headless Chromium/SwiftShader）：`pdb=false` 时让 iframe 跨若干
  合成帧移动后回读 canvas 得 **0** 个字形像素，`pdb=true` 仍为全量 —— 缓冲确实会被清空，但
  **保留缓冲并不足以救回合成器那一帧**，别把 `preserveDrawingBuffer` 当解法。另注意 headless
  下**复现不了闪烁本身**（软件合成逐帧像素完全一致，sd=0.00），这类问题只能真机拖动验证。

- **iframe 里「移动窗口」型拖动，子文档收不到任何事件**：实测 `resize` / `ResizeObserver` /
  `visualViewport` 回调全为 0（只有拉伸窗口才会逐帧触发）。所以别指望用事件判断「正在被
  拖动」，也别把这类闪烁当 fit/重排问题去修（fit 防抖那条只覆盖拉伸场景）。

- **WebGL 上下文丢失必须摘掉 addon**：xterm 收到 `webglcontextlost` 后**先等 3s**（给恢复
  机会）才 fire `onContextLoss`，不处理就会永久停在空白画面。`TerminalPane.vue` 在
  `onContextLoss` 里 `addon.dispose()`（xterm 随即换回内置 DOM 渲染器）并 `term.refresh()`
  重绘一次。排查提示：上下文丢失后 `getContextAttributes()` 返回 `null`，别拿它判断渲染器
  是否还在；测试要按 3s 以上等待，否则会误判「回退没生效」。

- **渲染器调试开关 `?nogl=1`**：强制走 xterm 内置 DOM 渲染器，用于把「WebGL 合成层」类
  显示问题与其它层（fit/布局/桌面外壳）一刀切开，不必改代码重建。iframe 内本来就是 DOM
  渲染器，该开关主要给顶层标签页用（正常访问不带参数，顶层走 WebGL）。

- **xterm 锁定 6.0.0 stable（已从 6.1.0-beta 回退），触摸滚动/滚动条自行处理**：
  `@xterm/xterm@6.0.0` + 各 addon 的 0.11.0/0.19.0/0.16.0/0.2.0 等 stable 组合。
  曾升级 6.1.0-beta 想用其自带触摸手势，实测**安卓/iOS 上轻触拉不起软键盘**（beta 的
  Gesture 层 `preventDefault` 掉了浏览器的合成鼠标事件，两端都只能靠组件自己的
  touchend 聚焦，真机仍无效）——**已整体回退，不要再次升级**。回退后的移动端行为：
  1) **单指触摸滚动必须自研**：6.0.0 的滚动由 VS Code `SmoothScrollableElement` 驱动
     （Viewport.ts），`.xterm-viewport` 是空壳（scrollHeight===clientHeight），browser 层
     **没有任何触摸代码**。`TerminalPane.vue` 用 `touchstart/move/end` 把纵向位移换算成
     行数调 `term.scrollLines()`（`scrollByPixels`，残差跨 move 累计避免慢拖丢行），
     `TAP_SLOP=30px` 越过即判拖动、取消长按。
  2) **滚动条滑块拖动不需要自研**：6.0.0 在 `.scrollbar` 节点监听 `pointerdown`
     （`_domNodePointerDown → _sliderPointerDown → GlobalPointerMoveMonitor`），内部
     `setPointerCapture` + window 级 pointermove + preventDefault，触摸/鼠标统一可用
     （**曾误判需要自接管并实现过一版，后证实多余且与原生抢事件，已删**）。
     组件只负责两件 CSS 事（style.css）：`(hover: none)` 下让 `.scrollbar.vertical` 与
     `.slider` 常驻可见并恢复 `pointer-events:auto`（Auto 可见性靠 hover，触屏永远等不到，
     否则滑块抓不到；`.invisible` 类自带 `pointer-events:none` 必须显式覆盖）+ 滑块热区
     左右各扩 4px；滑块 `touch-action: none` 防止拖动被认领成页面平移。
     ⚠️ **这三条里的 `visibility` 只能写 `inherit`，绝不能写 `visible`**（踩过两次的坑）：
     ① xterm 用 `.invisible` 这个类名表示「滚动条当前不该显示」，而 Tailwind 有**同名工具类**
     `.invisible { visibility: hidden }` —— 触屏上 xterm 一直挂着该类，光覆盖 opacity/
     pointer-events 不够，滑块会被 Tailwind 藏掉，所以必须连 `visibility` 一起覆盖；
     ② 非激活标签的面板正是 App.vue 用 Tailwind `.invisible`（`visibility: hidden`）隐藏的，
     而 visibility 允许子元素把祖先的 hidden 声明回 `visible`——写死 `visible` 会让**所有后台
     标签的滚动条一起显形**（面板都是 `absolute inset-0`、位置完全重合，于是每个标签的滚动条
     ——长度各不相同——叠在激活标签的滚动条上；同时还能接住触摸）。`inherit` 两全其美：
     父级可见时滑块可见，父级被隐藏时滑块跟着隐藏。
     ⚠️ 选择器必须带 `.vertical`：`.xterm-scrollable-element > .scrollbar.vertical > .slider`，
     因为同层还有一个 `.scrollbar.horizontal`（不特指会查到横条）。
     ⚠️ 6.0.0 类名是 `.scrollbar/.slider/.active/.invisible`（beta 才是 `.xterm-scrollbar`
     等），不要混用。
  3) **轻触聚焦必须自研**：iOS Safari 不把触摸合成鼠标事件；且 ① 的 `preventDefault`
     （滚动时必需）会切断 Android 的合成链。两端都只剩 `onTouchEnd` 里的 `focusTerm()`。
     阈值必须与 xterm 的 tap 判定（位移 <30px 且 <700ms）对齐：若小于 30px，手指漂移
     10~30px 时组件判「拖动」不聚焦、xterm 判 tap 不滚动，谁都不聚焦、键盘弹不出来。
  4) **聚焦一律走 `focusTerm()` 而非直接 `term.focus()`**：`term.open()` 之前
     `.xterm-helper-textarea` 不存在，xterm 内部 `if (this.textarea)` 直接返回，这次聚焦
     被静默丢弃——表现为「首次点终端没反应，再点一次才行」。`open()` 现在要等内置终端
     字体就绪（见下方「终端用的是内置 webfont」），等待窗口靠 `pendingFocus` 兜底
     （`focusTerm()` 保留该机制，所有调用点：触摸/辅助键/粘贴/关闭搜索/标签激活/
     paneControls.focus 都已统一）。
  5) **长按选词无论命中与否都必须聚焦**：`handleLongPress` 命中单词时只 `select()`
     不聚焦 → 焦点停 BODY、键盘拉不起来；恢复的标签满屏文字落点必中单词，新建标签
     空白屏落点无词——正是「只有恢复的标签不行，新建标签正常」的成因。
  6) **`legacyCopy` 用完临时 textarea 必须把焦点还给原元素**：`execCommand('copy')` 要求
     选区元素聚焦，`ta.focus()` 抢走终端 textarea 的焦点、`removeChild` 后落到 BODY，
     移动端即键盘收起/拉不起。http 反代部署（`isSecureContext === false`、
     `navigator.clipboard` 不可用）时每次自动复制都走这条路，桌面端则是「框选后无法
     直接键入」。
  7) `term.select(col,row,len)` 的 `row` 是**缓冲区绝对行号**（视口内行 + `viewportY`）；
     词首定位必须先向左回退到词首。xterm 6.0.0 的 `onSelectionChange` 在 `select()` 内
     同步触发，`copyText` 的抢焦点发生在 `select()` 返回之前，所以 `handleLongPress`
     里的 `focusTerm()` 必须放在 `select()` **之后**（现在是在函数开头 + select 之后
     效果等价，注意别把 focus 挪到 select 前就返回）。
  8) **beta 的 IME 兜底/守卫与版本无关，保留**：`installImeFallback` +
     `attachCustomKeyEventHandler` 在 6.0.0 上同样需要（合成 IME 事件实测仍复现候选字
     丢失），不要随回退一起删。

- **桌面端中文输入重复 = xterm 把同一次组合提交投递两遍，已在组件层去重**：一次
  composition 提交在 xterm 6.0.0 内部有两条互不知情的投递路线——① `input`(inputType=
  insertText) / `keypress` 事件触发的 `_inputEvent` / `_keyPress`，② `compositionend`
  之后 `setTimeout(0)` 再读 `<textarea>` 补投的 `CompositionHelper._finalizeComposition`
  ——于是敲「加油」PTY 收到「加油加油」（上游同类：xtermjs/xterm.js #3191 / #5023 /
  #6045 / #6049 / #6060 / #6078，6.0.0 与 master 均未修）。移动端不复现：软键盘输入法
  只走 composition 路径提交（候选字不另经 input/keypress 路线投递）。`TerminalPane.vue`
  的「组合提交去重」（`commitGuard` + `sendPty`）在 compositionend 后的小窗口内丢掉同一段
  提交文本的重复投递（整段 200ms / 逐字分片 50ms，`compositionstart` 复位）。改这段代码
  时注意三条：① `term.onData` 的发送必须走 `sendPty`（粘贴/快捷指令/辅助键仍直接
  `sock.send`，不受去重窗口影响）；② `installImeFallback` 的判重必须比对**窗口内发送内容的
  拼接**（`recentSent.slice(mark).join('')`），桌面端 keypress 路线会逐字投递（'加'、'油'），
  逐条 `includes` 会漏判成「没发过」而整段补发；③ 补发文本**优先取 `compositionend.data`**：
  某些桌面输入法最后一次 `compositionupdate` 携带的是拼音预编辑串（"jiayou"），把它当提交
  文本会往 PTY 里塞拼音（iOS 第三方键盘 `compositionend.data` 常为空串，才回退到
  compositionupdate）。复现/验证方式：让真实前端（vite dev 或后端产物）对接假 WS sink，在
  `.xterm-helper-textarea` 上派发合成事件序列并读回 `send()` 的内容（本次排查脚本临时放在
  `/tmp/imerepro/harness.mjs`，未入库）；沙箱里 `/dev/ptmx` 不可用，PTY 建不起来，端到端
  只能验到 API 层。

- **终端字体可在设置里切换（Maple Mono / 系统字体），切换必须重测字符尺寸**：
  `settings.terminalFont`（`stores/settings.ts`，只存 localStorage，默认 `maple`）驱动
  `TerminalPane` 的 `fontFamilyFor()`：`maple` → `"Maple Mono CN", <系统等宽栈>`，
  `system` → 纯系统等宽栈（两个字符串必然不同，所以赋值一定能触发 xterm 重测）。
  切换的 watch **先等内置字体就绪再改 options**（切回 Maple 时否则会量到兜底字体），
  然后 `fitAndResize()` 把新行列数下发给 PTY；`waitTerminalFont()` 在 `system` 下直接返回，
  免得白等。`main.ts` 也只在**不是 system** 时才预热 Maple 字体切片（选系统字体时那几百 KB
  的 woff2 不会被取）。实测：默认 Maple 行高 21px、切系统字体变 22px（= 真的重测了）、
  刷新后仍是系统字体且 0 个 woff2 请求、切回 Maple 行高回到 21px 并按需加载切片。
  设置项只写浏览器、**不落后端**（实测切换期间没有任何后端写请求）。

- **终端用的是内置 webfont，`open()` 前必须等它就绪（xterm 不会自己重测）**：
  `waitTerminalFont()` 在 `term.open()` 前 `await document.fonts.load(<size>px "Maple Mono CN", 'Aa中0')`
  （带 `FONT_WAIT_MS = 800` 兜底）。原因：**xterm 只在 `open()` 里量一次字符尺寸**
  （`_charSizeService.measure()`），那一刻若还在用兜底字体，算出的行列与 Maple 真实字宽不符
  （渲染错位 + 下发给 PTY 的 cols/rows 也是错的）。xterm **不监听 `document.fonts`**，
  所以只能自己等。等待期变长会放大「open() 之前点终端 → focus 被丢弃」的老问题，
  靠既有的 `pendingFocus` 兜底，别把等待调长。字体迟到（超时）时用
  `document.fonts.ready` + **换一个等价但字符串不同的 fontFamily**（`TERMINAL_FONT_FAMILY_RETRY`：
  家族名不带引号）强制重测——xterm 的 OptionsService 有 `rawOptions[k] !== v` 判等，
  **重复赋同一个字符串不会触发 `measure()`**，这也是别用「重新赋相同值」当解法更新的原因。
  实测证据（Playwright，`?nogl=1` 走 DOM 渲染器读 `.xterm-rows` 行高）：行高 21px = Maple 的
  21px（兜底字体是 22px），26px 下 35px = Maple 的 35px。

- **移动端触摸与滚动的版本无关约束**（实现细节见上方「xterm 锁定 6.0.0 stable」）：
  1) `.term-container` 必须保持 `touch-action: none`：否则纵向拖动会被浏览器认领为整页平移，
     iOS 上就是「页面抖动/橡皮筋回弹」。自研滚动在 touchmove 里 `preventDefault`（`e.cancelable`
     判空防报错），与该声明双保险。
  2) 滚动位置由 `stickToBottom`（`term.onScroll` 维护）守护：后台输出/尺寸重排只在跟随底部时
     才 `scrollToBottom()`，用户主动输入才 `pinToBottom()`。自研 `term.scrollLines()` 默认
     `suppressEvent=false`，会触发 `onScroll`，该机制不受回退影响（实测滑块随动）。
  3) **不要依赖浏览器把触摸合成为鼠标事件**：xterm v6 的 browser 层只监听 `mousedown/mousemove/
     mouseup`，`SelectionService` 靠 `event.detail`(1/2/3) 区分单/双/三击选词，**没有任何触摸
     代码**。Android Chrome 会把双击合成为 `detail=2` 的 `mousedown`，所以「双击选词」能用；
     **iOS Safari 不合成**，轻触/长按/双击全都无反应——因此移动端选词由
     `TerminalPane.vue` 自行实现（`handleLongPress`），不依赖合成事件。
     注意 `term.select(col,row,len)` 的 `row` 是**缓冲区绝对行号**（视口内行 + `viewportY`，
     与 xterm 内部 `_getMouseBufferCoords` 的 `+ydisp` 一致），算错会导致选中错行。
     词首定位必须先**向左回退到词首**：落点在词中间时若直接以落点为起点，`world` 会截成 `rld`。
  4) **系统文本选择器/原生菜单已移除，不要加回来**：隐藏 textarea 的焦点会被 xterm 抢走
     （`CoreBrowserTerminal` 在 `mousedown` 里 `preventDefault + focus()`），iOS 上该路径本就不
     生效，且会打断输入法状态机。移动端的复制路径只有「长按选词 → `onSelectionChange` 自动
     复制」，桌面端为「鼠标框选自动复制」。
  5) **iOS 第三方输入法采用「兜底 + 守卫」双保险（与 xterm 6.0.0/beta 版本无关）**：
     - 兜底 `installImeFallback` **只能覆盖 composition 路径，不要放宽**：搜狗/百度/微信键盘等
       提交候选字后会**立即清空**隐藏 textarea，而 xterm 的 `CompositionHelper._finalizeComposition`
       是「`compositionend` 后用 `setTimeout(0)` 再读 `textarea.value.substring(...)`」，此时读到
       空串 → 中文候选字**永远发不出去**。`installImeFallback` 优先用 `compositionend.data`
       作为提交文本（**桌面端某些输入法最后一次 `compositionupdate` 携带的是拼音预编辑串**，
       拿它补发会把拼音塞进 PTY），`compositionend.data` 为空串时（iOS 第三方键盘的常态）
       才回退到 `compositionupdate.data`；在 `compositionend` 后延时检查「xterm 这段时间内
       是否已发出该文本」，只有没发过才补发。
       **实测边界（重要）**：`Input.insertText`、`keyDown/keyUp` 这些路径 xterm **本来就正常**，
       兜底一旦介入就会变成重复发送（踩过：范围放宽后英文变成双份 `["a","a"]`）。所以
       `installImeFallback` 只监听 `compositionstart/update/end` 三个事件，绝不监听
       `input`/`keydown`。两个实现约束：① 必须在 `term.open()` **之后**安装
       （`.xterm-helper-textarea` 由 `open()` 创建）；② 判重必须比对**内容**（窗口内发送内容的
       `join('')`）而非发送条数——且必须拼接后比对，见下方「桌面端中文输入重复」条。
     - 守卫 `attachCustomKeyEventHandler`（issue #4486 的 workaround 路线，同
       microsoft/vscode#320525）：中文 IME 输入「、」「。」等标点时，第三方键盘会把该按键
       映射成**替代码**（如 `\`）发一个非 229 的 keydown；xterm 的 `CompositionHelper` 看到
       非 229 的 keydown 会 `_finalizeComposition(false)` 结束组合并把**原始键码**当普通键发出
       （PTY 收到 `\` 而不是「、」）。守卫在 composition 期间对 keydown/keyup/keypress 一律
       返回 false，组合文本仍经 compositionend 正常提交。iOS 的 `KeyboardEvent.isComposing`
       不可靠，故同时维护 `compositionstart/end` 自设标志（`endGuard` 延时一拍放行），再叠加
       `ev.isComposing` 兜底。监听也挂在 textarea 上、随 `installImeFallback` 一起装
       （同样必须 `open()` 之后）。
  6) **`keyCode=229` 的重复发送是 xterm 固有行为，不是本项目的 bug**：CDP 派发
     `keyDown(229)+keyUp` 时会出现 `keydown:229 → keypress → input` 三个事件，xterm 会发送
     两次（`["x","x"]`）。已在 HEAD 基线上复核为完全相同的表现，不要试图在前端"修"它。
     注意沙箱里只能用 CDP 派发事件，无法复现 iOS 真实键盘的全部细节——涉及输入法的判断
     应以真机为准，不要仅凭沙箱现象下结论。
     （验证提示：合成 `KeyboardEvent` 在 Chromium 里**无法携带 keyCode**（构造器忽略之），
     xterm 收到 keyCode=0 会丢弃，故 Playwright/CDP 下 xterm 键盘路径**表现为无输入**——
     这是环境限制而非回归；守卫逻辑可在独立页面加载 xterm 后用
     `Object.defineProperty(e,'keyCode',{get:...})` 方式单元验证。触摸手势/滚动/长按选词/
     自动复制均可用 `hasTouch: true` + 合成 TouchEvent 端到端跑通。）

---
