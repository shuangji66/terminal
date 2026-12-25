package main

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// 本文件负责「把用户 / 应用用户解析成可以作为 cmd.Dir 的家目录」。
//
// 背景（本机实测）：fnOS 的 /etc/passwd 给 NAS 用户写的家目录是 /home/<用户>，而磁盘上
// 并没有这个目录——真实落点是 /vol1/<uid> 与 /vol2/<uid>（属主即该 uid）。后端若直接
// 把 passwd 的家目录赋给 cmd.Dir，fork 出来的子进程会在 chdir 那一步失败，内核按 ENOENT
// 回报，于是错误显示成 `fork/exec /bin/bash: no such file or directory`：bash 明明存在，
// 字面却指向它，排查成本极高（曾据此误判为 shell 缺失）。
//
// 判据分两层，缺一不可：
//
//  1. **候选链**：环境模板 → passwd HomeDir →（仅自身 uid）继承的 $HOME → /home/<用户名>
//     → /vol<N>/<uid> → /vol<N>/<用户名>，去重保序，由 pickSessionHome 逐个试。
//  2. **身份探测**：以目标用户（连同补充组）真跑一次 chdir。因为 fork 后的顺序是
//     setgroups → setgid → setuid → chdir（见 syscall/exec_linux.go），内核会把目标用户
//     的权限与卷上的 ACL 一起算进去；只按后端自身权限 os.Stat 会漏掉「存在但进不去」。
//
// 只读探测，绝不创建目录：在别人的卷里建目录属于越权。

// expandUserHomeTpl 展开 TERMINAL_USER_HOME_TEMPLATE：%d = uid，%s = 用户名。
// 模板里没有占位符时按原样使用（等于强制指定一个目录）。
func expandUserHomeTpl(tpl string, uid int, name string) string {
	out := strings.ReplaceAll(tpl, "%d", strconv.Itoa(uid))
	if name != "" {
		out = strings.ReplaceAll(out, "%s", name)
	}
	return out
}

// cleanCandidates 对候选路径做清洗与去重（保留优先级顺序），不做存在性判断——
// 存在性交给 pickSessionHome 在目标用户身份下真探测，见文件头说明第 2 点。
func cleanCandidates(raw []string) []string {
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		p = filepath.Clean(strings.TrimSpace(p))
		if p == "" || p == "." || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

// userHomeCandidates 按优先级列出该 uid 可能的家目录（未做存在性判断）。
//
// 优先级：环境模板 > passwd HomeDir > 继承的 $HOME（仅当目标就是进程自己）>
// /home/<用户名> > /vol<N>/<uid> > /vol<N>/<用户名>。
//
// /home/<用户名> 排在卷目录之前：它只有管理员真建了才存在，一旦存在就是权威答案；
// 卷目录 /vol<N>/<uid> 是 fnOS 的实际落点（属主即该 uid），用来兜住「passwd 与磁盘不一致」。
// 继承的 $HOME 只对进程自身 uid 生效——它是后端进程的环境，不能拿它当别人的家目录。
func userHomeCandidates(renv *RuntimeEnv, uid int, name, passwdHome string) []string {
	var raw []string
	if renv != nil && renv.UserHomeTpl != "" {
		raw = append(raw, expandUserHomeTpl(renv.UserHomeTpl, uid, name))
	}
	raw = append(raw, passwdHome)
	if uid == os.Getuid() {
		raw = append(raw, os.Getenv("HOME"))
	}
	if name != "" {
		raw = append(raw, filepath.Join("/home", name))
	}
	if uid > 0 {
		raw = append(raw,
			fmt.Sprintf("/vol1/%d", uid),
			fmt.Sprintf("/vol2/%d", uid),
		)
		if name != "" {
			raw = append(raw, filepath.Join("/vol1", name), filepath.Join("/vol2", name))
		}
	}
	return cleanCandidates(raw)
}

// firstExistingHome 取候选链里第一个存在的目录（廉价 stat，不 fork），全都不存在时返回空串。
// 只用于「只读展示」（/api/info 的 nasUser.home）与错误提示；真正决定 cmd.Dir 的是
// pickSessionHome 的身份探测。
func firstExistingHome(cands []string) string {
	for _, p := range cands {
		if isDir(p) {
			return p
		}
	}
	return ""
}

// sessionSysProcAttr 返回会话子进程的凭据切换配置；与后端同 uid 时返回 nil（无需切换）。
//
// **补充组必须一起带上**：Credential.Groups 为空时子进程的补充组被清空，目标用户会丢掉
// /etc/group 里登记的附加组，于是「目录属主虽对、组权限却用不上」，表现为莫名 EACCES。
// 探测与正式会话必须用同一份配置，否则探测通过不代表会话起得来。
func sessionSysProcAttr(ru *runUser) *syscall.SysProcAttr {
	if ru == nil || ru.uid == os.Getuid() {
		return nil
	}
	return &syscall.SysProcAttr{Credential: &syscall.Credential{
		Uid:    uint32(ru.uid),
		Gid:    uint32(ru.gid),
		Groups: supplementaryGroups(ru.uid),
	}}
}

// supplementaryGroups 取该 uid 在 /etc/group 里登记的附加组（纯 Go 解析，无需 cgo）。
// 查不到时返回 nil：宁可少带组，也不要因为组解析失败把会话创建整体卡住。
func supplementaryGroups(uid int) []uint32 {
	u, err := user.LookupId(strconv.Itoa(uid))
	if err != nil {
		return nil
	}
	ids, err := u.GroupIds()
	if err != nil {
		return nil
	}
	out := make([]uint32, 0, len(ids))
	for _, s := range ids {
		n, aerr := strconv.Atoi(s)
		if aerr != nil || n < 0 {
			continue
		}
		out = append(out, uint32(n))
	}
	return out
}

// canEnterAs 以 ru 的身份真跑一次 chdir（用与正式会话完全相同的凭据配置），
// 返回 nil 表示 dir 可以当 cmd.Dir。错误里保留 errno，便于区分「不存在」与「无权限」。
func canEnterAs(renv *RuntimeEnv, ru *runUser, dir string) error {
	// 探测程序只需能 exec 成功；用会话 shell 是为了顺带验证「该用户也能执行它」。
	shell := "/bin/true"
	if renv != nil && renv.Shell != "" {
		shell = renv.Shell
	}
	probe := exec.Command(shell, "-c", "exit 0")
	probe.Dir = dir
	probe.SysProcAttr = sessionSysProcAttr(ru)
	if err := probe.Run(); err != nil {
		return fmt.Errorf("%s: %w", dir, err)
	}
	return nil
}

// pickSessionHome 在目标用户身份下逐个试候选家目录，返回第一个进得去的。
//
// 返回的 error 是**非致命提示**（调用方记日志即可）：全部候选都进不去时退回根目录
// （0755 root:root，必然可进入）而不是让会话创建失败——终端是这台 NAS 的带外入口，
// 不该因为「家目录与 passwd 对不上」就整体不可用。
func pickSessionHome(renv *RuntimeEnv, ru *runUser) (string, error) {
	var cands []string
	if ru != nil {
		cands = ru.homeCandidates
	}
	// 先用廉价 stat 滤掉不存在的候选，只有「存在但可能进不去」的才值得 fork 一次身份探测。
	// 不存在的目录永远进不去，这一层滤除是无损的（候选链本来就允许大部分落空），
	// 建会话时少 fork 几个子进程。
	var firstErr error
	for _, dir := range cands {
		if !isDir(dir) {
			if firstErr == nil {
				firstErr = fmt.Errorf("%s: %w", dir, os.ErrNotExist)
			}
			continue
		}
		if err := canEnterAs(renv, ru, dir); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		return dir, nil
	}
	if err := canEnterAs(renv, ru, "/"); err != nil {
		// 连 / 都进不去：这台机器的权限模型与预期完全不同（chroot / 受控根）。
		// 仍返回 /，让上层拿到一个确定的字符串，异常交给日志。
		return "/", fmt.Errorf("以 %s 身份连 / 都无法进入（%v）", displayName(ru), err)
	}
	if firstErr == nil || len(cands) == 0 {
		return "/", fmt.Errorf("以 %s 身份没有任何候选家目录（passwd 记录的家目录在磁盘上不存在），工作目录已退回 /",
			displayName(ru))
	}
	return "/", fmt.Errorf("以 %s 身份进不去任何候选家目录（%v），工作目录已退回 /",
		displayName(ru), firstErr)
}

// sessionStartError 给 pty.Start 的原始错误补上定位信息。
//
// 原始文本形如 `fork/exec /bin/bash: no such file or directory`——bash 通常并不缺，
// 真正失败的多半是子进程 chdir 到 cmd.Dir（目录不存在或目标用户无权进入）。Go 在子进程
// 里 chdir 失败时按 ENOENT 回报，字面指向程序路径，于是极容易追错方向；这里把用户、
// 工作目录、shell 一并摊开，让下一次故障一眼可判。
func sessionStartError(ru *runUser, home, shell string, err error) error {
	return fmt.Errorf("启动会话失败（用户 %s，工作目录 %s，shell %s）：%w",
		displayName(ru), home, shell, err)
}

// displayName 是 runUser 的日志/错误显示名（用户名 + uid）。
func displayName(ru *runUser) string {
	if ru == nil {
		return "当前用户"
	}
	if ru.username != "" {
		return fmt.Sprintf("%s(uid %d)", ru.username, ru.uid)
	}
	return fmt.Sprintf("uid %d", ru.uid)
}
