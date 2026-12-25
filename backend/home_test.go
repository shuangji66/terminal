package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// expandUserHomeTpl 必须同时展开 %d 与 %s，且模板无占位符时按原样返回。
func TestExpandUserHomeTpl(t *testing.T) {
	cases := []struct {
		tpl  string
		uid  int
		name string
		want string
	}{
		{"/vol1/%d", 1000, "alice", "/vol1/1000"},
		{"/mnt/users/%s", 7, "bob", "/mnt/users/bob"},
		{"/data/%d/%s", 7, "bob", "/data/7/bob"},
		{"/fixed", 7, "bob", "/fixed"},
	}
	for _, c := range cases {
		if got := expandUserHomeTpl(c.tpl, c.uid, c.name); got != c.want {
			t.Errorf("expandUserHomeTpl(%q,%d,%q)=%q want %q", c.tpl, c.uid, c.name, got, c.want)
		}
	}
}

// 候选链的顺序就是优先级，且必须去重保序（passwd 家目录与 /home/<name> 常常是同一个路径）。
func TestUserHomeCandidatesOrderAndDedup(t *testing.T) {
	renv := &RuntimeEnv{UserHomeTpl: "/tpl/%d"}
	got := userHomeCandidates(renv, 12345, "alice", "/home/alice")
	want := []string{
		"/tpl/12345",  // 环境模板最优先
		"/home/alice", // passwd 记录（与下面的 /home/<name> 去重）
		"/vol1/12345",
		"/vol2/12345",
		"/vol1/alice",
		"/vol2/alice",
	}
	if len(got) != len(want) {
		t.Fatalf("候选数量不对：got %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("第 %d 项不对：got %v want %v", i, got, want)
		}
	}

	// 空模板时不产生空串候选；uid 0 不生成 /vol*/0。
	got = userHomeCandidates(&RuntimeEnv{}, 0, "", "")
	for _, p := range got {
		if p == "" || p == "." || strings.HasPrefix(p, "/vol1/0") || strings.HasPrefix(p, "/vol2/0") {
			t.Fatalf("出现了不该有的候选：%v", got)
		}
	}
}

// 继承的 $HOME 只对「进程自己的 uid」有效——不能拿后端进程的环境去当别的用户的家目录。
func TestUserHomeCandidatesInheritedHomeOnlyForSelf(t *testing.T) {
	t.Setenv("HOME", "/tmp/inherited-home")

	self := userHomeCandidates(&RuntimeEnv{}, os.Getuid(), "me", "")
	found := false
	for _, p := range self {
		if p == "/tmp/inherited-home" {
			found = true
		}
	}
	if !found {
		t.Errorf("自己的 uid 应包含继承的 $HOME，实际 %v", self)
	}

	other := userHomeCandidates(&RuntimeEnv{}, os.Getuid()+12345, "other", "")
	for _, p := range other {
		if p == "/tmp/inherited-home" {
			t.Fatalf("别人的 uid 不该用继承的 $HOME：%v", other)
		}
	}
}

// firstExistingHome 只做 stat：跳过不存在的候选，返回第一个真实存在的目录。
func TestFirstExistingHome(t *testing.T) {
	dir := t.TempDir()
	if got := firstExistingHome([]string{"/nonexistent-xyz-a", dir}); got != dir {
		t.Errorf("got %q want %q", got, dir)
	}
	if got := firstExistingHome([]string{"/nonexistent-xyz-a"}); got != "" {
		t.Errorf("全都不存在时应返回空串，got %q", got)
	}
}

// pickSessionHome：候选里第一个进得去的胜出（不存在的跳过）。
func TestPickSessionHomeUsesFirstEnterable(t *testing.T) {
	dir := t.TempDir()
	ru := &runUser{uid: os.Getuid(), gid: os.Getgid(), homeCandidates: []string{"/nonexistent-xyz-a", dir}}
	got, err := pickSessionHome(&RuntimeEnv{Shell: "/bin/true"}, ru)
	if err != nil {
		t.Fatalf("不该报错：%v", err)
	}
	if got != dir {
		t.Fatalf("got %q want %q", got, dir)
	}
}

// pickSessionHome：全部候选无效时退回 "/" 而不是让会话创建失败，并给出可读提示。
// 这正是 fnOS 上「passwd 家目录不存在」的场景——必须能起会话，只是目录退化。
// 返回值：home 恒为可用目录（"/"），warn 非 nil 表示发生了降级（调用方记日志，不中断）。
func TestPickSessionHomeFallsBackToRoot(t *testing.T) {
	ru := &runUser{uid: os.Getuid(), gid: os.Getgid(), homeCandidates: []string{"/nonexistent-xyz-a"}}
	got, warn := pickSessionHome(&RuntimeEnv{Shell: "/bin/true"}, ru)
	if got != "/" {
		t.Fatalf("应退回 / 而非创建失败，got %q", got)
	}
	if warn == nil {
		t.Fatal("降级到 / 必须给出提示（否则日志里看不出家目录没生效）")
	}
	if !strings.Contains(warn.Error(), "uid") {
		t.Errorf("提示应点名用户：%v", warn)
	}

	// 没有任何候选时同样退回 /（且不 panic）。
	got, warn = pickSessionHome(&RuntimeEnv{Shell: "/bin/true"}, &runUser{uid: os.Getuid(), gid: os.Getgid()})
	if got != "/" {
		t.Fatalf("无候选时应退回 /，got %q", got)
	}
	if warn == nil {
		t.Fatal("无候选也应给出提示")
	}
}

// sessionStartError 必须把「用户 / 工作目录 / shell」都摊进错误文本：
// 原始 ENOENT 字面指向 /bin/bash，看着像 shell 缺失，实际多半是 cmd.Dir 无效。
func TestSessionStartErrorIsDiagnosable(t *testing.T) {
	ru := &runUser{uid: 1000, gid: 1001, username: "alice"}
	err := sessionStartError(ru, "/home/alice", "/bin/bash", os.ErrNotExist)
	msg := err.Error()
	for _, want := range []string{"alice", "1000", "/home/alice", "/bin/bash"} {
		if !strings.Contains(msg, want) {
			t.Errorf("错误文本缺少 %q：%s", want, msg)
		}
	}
}

// resolveRunUser 对「当前登录用户」不再直采 passwd 家目录，而是走候选链：
// 模板指向真实存在的目录时，home 必须解析成它（而不是 passwd 里那个不存在的 /home/<user>）。
func TestResolveRunUserUsesCandidateChain(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	renv := &RuntimeEnv{UserHomeTpl: dir}
	ru, err := resolveRunUser(renv, "", "")
	if err != nil {
		t.Fatalf("resolveRunUser: %v", err)
	}
	if ru.uid != os.Getuid() {
		t.Fatalf("uid 应为当前进程用户 %d，got %d", os.Getuid(), ru.uid)
	}
	if ru.home != dir {
		t.Fatalf("home 应解析成真实存在的候选 %q，got %q", dir, ru.home)
	}
	if len(ru.homeCandidates) == 0 || ru.homeCandidates[0] != dir {
		t.Fatalf("候选链首项应是模板目录：%v", ru.homeCandidates)
	}
}

// root 会话不参与候选链：家目录固定 /root。
func TestResolveRunUserRootFixed(t *testing.T) {
	ru, err := resolveRunUser(&RuntimeEnv{}, "root", "")
	if err != nil {
		t.Fatal(err)
	}
	if ru.uid != 0 || ru.home != "/root" || ru.username != "root" {
		t.Fatalf("root 会话解析错误：%+v", ru)
	}
}

// 应用用户的候选链必须以「模板目录」优先，passwd 的 /home/<app> 只作兜底
// （fnOS 上 /home/<app> 通常并不存在；真实家目录是 /var/apps/<app>/home 软链）。
func TestResolveAppRunUserPrefersTemplate(t *testing.T) {
	root := t.TempDir()
	appHome := filepath.Join(root, "golang", "home")
	if err := os.MkdirAll(appHome, 0o755); err != nil {
		t.Fatal(err)
	}
	renv := &RuntimeEnv{AppHomeTpl: filepath.Join(root, "%s", "home")}
	ru, err := resolveAppRunUser(renv, "golang")
	if err != nil {
		t.Fatalf("resolveAppRunUser: %v", err)
	}
	if ru.home != appHome {
		t.Fatalf("home 应为模板目录 %q，got %q", appHome, ru.home)
	}
	if len(ru.homeCandidates) == 0 || ru.homeCandidates[0] != appHome {
		t.Fatalf("候选链首项应是模板目录：%v", ru.homeCandidates)
	}
}

// 目录**存在但目标身份进不去**时不得被选作 cmd.Dir。
//
// 这条是「身份探测」与「单纯 os.Stat」的分界：目录存在时 firstExistingHome 会返回它，
// 但子进程 chdir 会得到 EACCES，pty.Start 依然失败（并被内核报成指向 shell 的 ENOENT）。
// 故 pickSessionHome 必须真的以目标身份 chdir 一次。
func TestPickSessionHomeSkipsUnenterableDir(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 不受目录权限限制，构造不出 EACCES")
	}
	locked := filepath.Join(t.TempDir(), "locked")
	if err := os.Mkdir(locked, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o700) })

	// 前置断言：它确实「存在」，否则本测试退化成「不存在」场景，失去意义。
	if !isDir(locked) {
		t.Fatal("前置条件不成立：locked 目录应被 isDir 判为存在")
	}
	if got := firstExistingHome([]string{locked}); got != locked {
		t.Fatal("前置条件不成立：firstExistingHome 应选中 locked（说明只 stat 会误判）")
	}

	dir := t.TempDir()
	ru := &runUser{uid: os.Getuid(), gid: os.Getgid(), homeCandidates: []string{locked, dir}}
	got, warn := pickSessionHome(&RuntimeEnv{Shell: "/bin/true"}, ru)
	if warn != nil {
		t.Fatalf("应跳过不可进入的候选、选中后面可进入的目录，不该降级：%v", warn)
	}
	if got != dir {
		t.Fatalf("存在但进不去的目录不得被选中：got %q want %q", got, dir)
	}
}
