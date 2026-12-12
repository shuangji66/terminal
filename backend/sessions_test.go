package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// newTestSessionWithHist 建一个只带历史文件的 Session（不启动 PTY）：
// trimHistoryLocked 只碰 hist，沙箱里也能测。
func newTestSessionWithHist(t *testing.T) (*Session, string) {
	t.Helper()
	fname := filepath.Join(t.TempDir(), "session.log")
	// 与 create() 相同的打开方式（O_APPEND 是裁剪逻辑的前提）
	f, err := os.OpenFile(fname, os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatalf("open hist: %v", err)
	}
	t.Cleanup(func() { f.Close() })
	return &Session{hist: f}, fname
}

// 未超过上限时不得改动文件内容。
func TestTrimHistoryNoopBelowCap(t *testing.T) {
	s, fname := newTestSessionWithHist(t)
	content := bytes.Repeat([]byte("hello world\n"), 1000) // ~12KB
	if _, err := s.hist.Write(content); err != nil {
		t.Fatal(err)
	}
	s.trimHistoryLocked()
	got, err := os.ReadFile(fname)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, content) {
		t.Fatalf("低于上限时内容被改动：len=%d want %d", len(got), len(content))
	}
}

// 超过上限时滚动丢弃最旧的内容：只留末尾约 historyCapBytes，且从行边界开始。
func TestTrimHistoryKeepsTailOnLineBoundary(t *testing.T) {
	s, fname := newTestSessionWithHist(t)
	var w bytes.Buffer
	for i := 0; w.Len() < historyCapBytes*2; i++ {
		fmt.Fprintf(&w, "line %06d %s\n", i, strings.Repeat("x", 40))
	}
	if _, err := s.hist.Write(w.Bytes()); err != nil {
		t.Fatal(err)
	}
	s.trimHistoryLocked()

	st, err := s.hist.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if st.Size() == 0 {
		t.Fatal("截断后文件为空")
	}
	if st.Size() > historyCapBytes {
		t.Errorf("截断后仍超过上限：%d > %d", st.Size(), historyCapBytes)
	}
	got, err := os.ReadFile(fname)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != int(st.Size()) {
		t.Errorf("文件大小与 Stat 不一致：%d != %d", len(got), st.Size())
	}
	// 保留段必须是原文的**后缀**（不能丢中间、也不能重复）
	if !bytes.HasSuffix(w.Bytes(), got) {
		t.Fatal("保留段不是原文的后缀")
	}
	// 且必须从完整行开始（不是半个 ANSI 序列/半个 UTF-8 字符）
	if !bytes.HasPrefix(got, []byte("line ")) {
		head := got
		if len(head) > 32 {
			head = head[:32]
		}
		t.Fatalf("保留段没有从行首开始：%q", head)
	}
}

// 持续输出时文件大小必须保持有界，且末尾始终是最新内容（O_APPEND + Truncate 组合正确）。
func TestTrimHistoryRepeatedAppendStaysBounded(t *testing.T) {
	s, fname := newTestSessionWithHist(t)
	chunk := bytes.Repeat([]byte("0123456789abcdef"), 4096) // 64KB
	for i := 0; i < 200; i++ {                              // 共 12.8MB
		if _, err := s.hist.Write(chunk); err != nil {
			t.Fatal(err)
		}
		s.trimHistoryLocked()
	}
	st, err := s.hist.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if st.Size() > historyCapBytes+historyTrimSlack {
		t.Fatalf("历史文件超出上界：%d > %d", st.Size(), historyCapBytes+historyTrimSlack)
	}
	if st.Size() < historyCapBytes-historyTrimSlack {
		t.Fatalf("历史文件被裁得过小：%d", st.Size())
	}
	got, err := os.ReadFile(fname)
	if err != nil {
		t.Fatal(err)
	}
	// 末尾必须还是最新写入的块（顺序/偏移没被写坏）
	if !bytes.HasSuffix(got, chunk) {
		t.Fatal("末尾不是最新写入的内容：O_APPEND + Truncate 的组合有问题")
	}
}
