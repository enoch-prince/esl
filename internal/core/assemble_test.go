package core

import (
	"strings"
	"testing"
	"time"
)

func TestAssemblerCRLFAndPartial(t *testing.T) {
	a := &Assembler{}
	now := time.Unix(0, 0)
	if lines := a.Feed([]byte("hello\r"), now); len(lines) != 0 {
		t.Fatalf("CR at end must wait")
	}
	lines := a.Feed([]byte("\nworld"), now)
	if len(lines) != 1 || lines[0].Text != "hello" {
		t.Fatalf("got %#v", lines)
	}
	line := a.PartialFlush(now.Add(250 * time.Millisecond))
	if line == nil || line.Text != "world" {
		t.Fatalf("partial line=%#v", line)
	}
}
func TestResetReasons(t *testing.T) {
	reason, ok := ResetReason("rst:0x10 (SW_CPU_RESET)")
	if !ok || reason != "SW_CPU_RESET" {
		t.Fatalf("reason=%q %v", reason, ok)
	}
	if _, ok := ResetReason("application rst:0x10"); ok {
		t.Fatal("mid-line reset accepted")
	}
}
func TestEscapeInvalidUTF8(t *testing.T) {
	got := escapeText([]byte{0xff, '\\', 0x01})
	if !strings.Contains(got, "\\xFF") || !strings.Contains(got, "\\\\") || !strings.Contains(got, "\\x01") {
		t.Fatalf("escape=%q", got)
	}
}
