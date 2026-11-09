package prompt

import (
	"encoding/binary"
	"testing"
)

// The layout must match commctrl.h, where TASKDIALOGCONFIG and
// TASKDIALOG_BUTTON are declared under #pragma pack(1).
func TestTaskDialogConfigLayout(t *testing.T) {
	cfg := taskDialogConfig(8, taskDialogFields{
		Flags: 0x18, Title: 0x1111, Instruction: 0x2222, Content: 0x5555, Buttons: 0x3333,
		NButtons: 2, DefaultButton: 101, Callback: 0x4444,
	})
	if len(cfg) != 160 {
		t.Fatalf("size %d, want 160 on 64-bit", len(cfg))
	}
	u32 := func(off int) uint32 { return binary.LittleEndian.Uint32(cfg[off:]) }
	u64 := func(off int) uint64 { return binary.LittleEndian.Uint64(cfg[off:]) }
	checks := []struct {
		name      string
		got, want uint64
	}{
		{"cbSize", uint64(u32(0)), 160},
		{"dwFlags", uint64(u32(20)), 0x18},
		{"pszWindowTitle", u64(28), 0x1111},
		{"pszMainInstruction", u64(44), 0x2222},
		{"pszContent", u64(52), 0x5555},
		{"cButtons", uint64(u32(60)), 2},
		{"pButtons", u64(64), 0x3333},
		{"nDefaultButton", uint64(u32(72)), 101},
		{"pfCallback", u64(140), 0x4444},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %#x, want %#x", c.name, c.got, c.want)
		}
	}
	if n := len(taskDialogConfig(4, taskDialogFields{})); n != 96 {
		t.Errorf("32-bit size %d, want 96", n)
	}
}

func TestTaskDialogButtonsLayout(t *testing.T) {
	b := taskDialogButtons(8, []int32{100, 101}, []uintptr{0xAAAA, 0xBBBB})
	if len(b) != 24 {
		t.Fatalf("size %d, want 2 x 12", len(b))
	}
	if binary.LittleEndian.Uint32(b[0:]) != 100 || binary.LittleEndian.Uint64(b[4:]) != 0xAAAA ||
		binary.LittleEndian.Uint32(b[12:]) != 101 || binary.LittleEndian.Uint64(b[16:]) != 0xBBBB {
		t.Errorf("buttons % x", b)
	}
}
