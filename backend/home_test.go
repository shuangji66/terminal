package main

import (
	"os"
	"testing"
)

// 家目录不存在时 ensureHomeDir 必须真的建出来。
func TestEnsureHomeDirCreates(t *testing.T) {
	dir := t.TempDir() + "/newhome"
	if isDir(dir) {
		t.Fatal("前置条件不成立：newhome 不应存在")
	}
	if err := ensureHomeDir(dir, os.Getuid(), os.Getgid()); err != nil {
		t.Fatalf("ensureHomeDir: %v", err)
	}
	if !isDir(dir) {
		t.Fatal("家目录应被创建为目录")
	}
}

// ensureHomeDir 必须幂等：已存在时直接成功，不碰任何东西。
func TestEnsureHomeDirIdempotent(t *testing.T) {
	dir := t.TempDir()
	marker := dir + "/marker"
	if err := os.WriteFile(marker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ensureHomeDir(dir, os.Getuid(), os.Getgid()); err != nil {
		t.Fatalf("已存在的目录不应报错：%v", err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("已存在的目录内容不能被改动：%v", err)
	}
}

// ensureHomeDir 空路径必须报错（解析不到用户时不该建任何东西）。
func TestEnsureHomeDirEmptyPath(t *testing.T) {
	if err := ensureHomeDir("", 0, 0); err == nil {
		t.Fatal("空路径应报错")
	}
}

// isDir（apps.go 的同名辅助函数）：同名普通文件不算目录。
func TestHomeDirExistsRejectsFile(t *testing.T) {
	dir := t.TempDir()
	f := dir + "/afile"
	if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if isDir(f) {
		t.Fatal("普通文件不应被当作家目录")
	}
	if !isDir(dir) {
		t.Fatal("目录应被识别为已存在")
	}
}

// loginUserIdentity：网关头缺失时回退到进程用户；非法头返回空 home。
func TestLoginUserIdentity(t *testing.T) {
	uid, _, _ := loginUserIdentity("")
	if uid != os.Getuid() {
		t.Fatalf("网关头缺失应回退当前进程 uid，got %d want %d", uid, os.Getuid())
	}
	if _, _, h := loginUserIdentity("not-a-number"); h != "" {
		t.Fatalf("非法 trimUID 应返回空 home，got %q", h)
	}
}

// gid 的兜底必须是 -1（os.Chown 表示该组不变），不能是后端进程的 gid。
func TestLoginUserIdentityGidFallbackNotProcessGid(t *testing.T) {
	// 选一个 passwd 里 gid 字段合法、但肯定不是当前进程 gid 的 uid（1000 在 fnOS 上有）。
	_, gid, home := loginUserIdentity("1000")
	if home == "" {
		t.Skip("本机没有 uid 1000 的 passwd 条目")
	}
	if gid == os.Getgid() {
		t.Fatalf("uid 1000 的 gid 不该等于进程 gid %d（那说明兜底用了 os.Getgid()）", gid)
	}
}

// loginUserIdentity：合法 uid（例如 1000）能解析出 passwd 的家目录。
func TestLoginUserIdentityKnownUID(t *testing.T) {
	uid, gid, home := loginUserIdentity("1000")
	if uid != 1000 {
		t.Fatalf("uid 应为 1000，got %d", uid)
	}
	if gid <= 0 {
		t.Fatalf("gid 应为正数，got %d", gid)
	}
	if home == "" {
		t.Fatal("应解析出 1000 用户在 passwd 里的家目录")
	}
}
