package main

import (
	"errors"
	"net/http"
	"os"
	"os/user"
	"strconv"
	"syscall"
)

// 登录用户（NAS 用户）的家目录：/etc/passwd 里登记的那个路径（fnOS 上是 /home/<用户名>）。
//
// 飞牛安装后并不一定会立刻把这个目录建出来——得用户自己触发某些操作（例如下载任务，
// 该触发方式已失效）才会创建。于是「当前登录用户」模式可能遇到 passwd 有记录、磁盘上
// 却没有该目录：此时把该路径直接赋给 cmd.Dir，子进程 fork 之后 chdir 失败，内核按
// ENOENT 回报，错误文本会变成 `fork/exec /bin/bash: no such file or directory`——bash
// 明明存在，字面却指向它，极易误判。
//
// 处理方式：**按 passwd 说的位置把它建出来**，而不是另找一个目录去替代。前端在新建
// 「登录用户」终端前先 GET /api/home 检测；不存在就弹窗让用户确认，确认后 POST /api/home
// 创建（MkdirAll + Chown），再照常建立会话。不复制 /etc/skel、不改目录权限。
//
// 只处理「当前请求用户自己」的家目录（X-Trim-Userid 对应的 uid），不提供任意路径的接口：
// 创建目录需要后端以 root 运行，若允许传任意路径就等于开放了一个提权接口。
// 应用用户不走这里：合法存在的应用用户必定有自己的家目录（/var/apps/<APP NAME>/home），
// 那由应用中心管理，不是终端要建的东西。

// loginUserIdentity 解析「当前登录用户」的 uid/gid 与 /etc/passwd 里登记的家目录。
// 返回空串 home 表示解析不到（例如网关头缺失、回退到进程用户且查不到 passwd 条目）——
// 此时不做检测与创建，照常建会话（portable 的保守行为）。
//
// 注意 gid 的兜底**不能**拿 os.Getgid()：那是后端进程（部署时即 root）的组，不是目标
// 用户的。查不到目标用户的 gid 时返回 -1，交给 os.Chown 表示「该组保持不变」。
func loginUserIdentity(trimUID string) (uid, gid int, home string) {
	uid = os.Getuid()
	if trimUID != "" {
		n, err := strconv.Atoi(trimUID)
		if err != nil || n < 0 {
			return 0, 0, ""
		}
		uid = n
	}
	u, err := user.LookupId(strconv.Itoa(uid))
	if err != nil {
		return 0, 0, ""
	}
	gid = -1
	if g, gerr := strconv.Atoi(u.Gid); gerr == nil && g > 0 {
		gid = g
	}
	return uid, gid, u.HomeDir
}

// ensureHomeDir 为 uid 创建家目录 dir（幂等）。
//
//   - 父目录（Debian 标准目录 /home）必然存在，但这里仍用 MkdirAll：多建一层也不会错，
//     且与「目录已存在」的幂等语义一致。
//   - 已存在则直接返回，不报错（并发/重复点击时第二次当作成功）。
//   - Chown 给该用户：MkdirAll 建出来的目录属 root:root，不改属主用户根本进不去/写不了。
//   - 需要后端以 root 运行才能 Chown 成功；非 root 时返回错误，由前端提示（不静默成功）。
func ensureHomeDir(dir string, uid, gid int) error {
	if dir == "" {
		return errors.New("无法确定登录用户的家目录")
	}
	if isDir(dir) {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.Chown(dir, uid, gid); err != nil {
		// 建出来了但属主不对：更容易让人误以为「建好了却进不去」。
		// 尽量回滚（rmdir 只会删空目录），然后把原始错误交出去。
		_ = os.Remove(dir)
		return err
	}
	return nil
}

// handleGetHome：GET /api/home —— 返回当前登录用户的家目录与是否存在（只读，不创建）。
// 返回 dir 为空表示无法解析（前端此时不做任何事，照常建会话）。
func (m *AdminMux) handleGetHome(w http.ResponseWriter, r *http.Request) {
	_, _, dir := loginUserIdentity(r.Header.Get("X-Trim-Userid"))
	writeJSON(w, map[string]interface{}{
		"ok":     true,
		"dir":    dir,
		"exists": isDir(dir),
	})
}

// handleCreateHome：POST /api/home —— 为用户确认过的家目录创建（幂等）。
// 只创建当前登录用户自己在 passwd 里登记的目录，不接受请求体里的路径。
func (m *AdminMux) handleCreateHome(w http.ResponseWriter, r *http.Request) {
	uid, gid, dir := loginUserIdentity(r.Header.Get("X-Trim-Userid"))
	if dir == "" {
		writeErr(w, "无法确定当前登录用户的家目录", http.StatusBadRequest)
		return
	}
	if err := ensureHomeDir(dir, uid, gid); err != nil {
		if errors.Is(err, syscall.EPERM) || errors.Is(err, os.ErrPermission) {
			writeErr(w, "创建家目录失败（需要 root 权限）："+err.Error(), http.StatusForbidden)
			return
		}
		writeErr(w, "创建家目录失败："+err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]interface{}{"ok": true, "dir": dir})
}
