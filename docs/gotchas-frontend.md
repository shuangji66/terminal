# Terminal — 前端工程 / 工具链（gotchas）

> 从 `AGENTS.md` 第 5 节拆出（主文件只留标题索引）。改相关代码前先读本文件：
> 每条都是踩过的坑与实测结论，不要凭直觉改回去。

- **TypeScript 锁 6.x，不要升到 7**：vue-tsc 3.x 的 peer 写的是 `typescript >=5.0.0`，
  但它在运行时 `require.resolve('typescript/lib/tsc')`；TS7 的 package exports 里已没有
  这个子路径（只剩 `bin/tsc` 的 ESM 入口，没有 JS API），升到 7 会直接抛
  `ERR_PACKAGE_PATH_NOT_EXPORTED` 跑不起来（实测）。6.x 稳定版目前只有 6.0.2 / 6.0.3，
  当前组合 `typescript@6.0.3` + `vue-tsc@3.4.4`，`type-check` 用
  `vue-tsc --noEmit -p tsconfig.json`。

- **`tsconfig.json` 的 `include` 要含 `src/**/*.vue`**：虽然 vue-tsc 会沿 import 图从
  `src/main.ts` 把 `.vue` 拉进来检查，但显式 include 才能覆盖未被任何模块 import 的
  `.vue`，别退回只写 `src/**/*.ts`。

- **`env.d.ts` 的 `declare module '*.vue'` shim 不会削弱检查**：vue-tsc 走真实 SFC 类型，
  实测 props 类型（如 `:ctrl="'yes'"` 传错类型）与模板未定义变量都能报出，无需删 shim。

- **快捷指令：保存失败的回滚快照必须在「改动之前」拍**：`stores/quickCmds.ts` 的
  `add/update/remove/reorder` 都是**先改 store**再调 `persist(before)`，`before` 由
  `snapshot()` 在改动前深拷贝得到。曾经把快照放在 `persist()` 内部——失败时"回滚"回去的
  正是保存失败的那一份，UI（编辑弹窗已关闭）看起来是保存成功的。另外 `load()` 失败要
  置 `loadError`（面板显示「加载快捷指令失败 + 重试」而不是「暂无快捷指令」，否则用户
  会以为数据没了）并 toast `qc_load_failed`；列表里的上移/下移失败要 toast
  `qc_save_failed`（store 已回滚，UI 不能显示后端没接受的顺序）。

- **`useTheme()` 的媒体查询监听必须在闭包里持有自己的 MQL**：`composables/useTheme.ts`
  里 `mediaQuery` 是模块级变量，每个面板调用 `useTheme()` 都会覆盖它——`onBeforeUnmount`
  必须 `removeEventListener` 到**本次挂载创建的那个** `mql`（局部 const），否则移除的是
  "别人"的监听：每挂载一个标签就永久多一个监听（实测关掉一个面板会误摘另一个面板的监听，
  而自己的留在那里）。验证方式：用 `addInitScript` 包一层 `window.matchMedia` 记录每个
  MQL 实例的 add/remove 次数，关掉标签后断言"被关面板的 removed=1、存活面板仍 live、
  存活监听总数 -1"。

- **paneControls 按 uid 注册**：`pc.register(uid, c)` / `pc.get(activeUid)`——顶栏按钮
  若再使用单一共享对象会导致操作作用于后台标签（历史 bug）。

- **`crypto.randomUUID()` 是 SecureContext-only，http 部署不可用**：本项目的典型访问
  方式正是 http 反代（`window.isSecureContext === false`），此时 `crypto.randomUUID`
  为 `undefined`，直接调用抛 `TypeError: crypto.randomUUID is not a function`
  （曾导致「http 访问下新增/编辑快捷指令失败」）。安全上下文无关的替代只有同一
  `crypto` 对象上的 `getRandomValues`；新增需要 id 的地方统一走
  `stores/quickCmds.ts` 的 `newCmdId()`（优先 `randomUUID`，否则手拼 v4 UUID），
  **不要再直接调用 `crypto.randomUUID()`**。同理 `navigator.clipboard` 在 http 下也不存在
  （剪贴板已有 `legacyCopy` 兜底，见 `TerminalPane.vue`）。
