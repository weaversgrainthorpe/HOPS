package plainerr

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"syscall"
	"testing"
)

// Dispatch 3.6e item 6: "check the disk HOPS keeps its data on has room" is said only where the cause is known to be a
// full disk (or a used-up quota); any other failure to use the data folder gets HOPS's one data-folder sentence, and
// on the can't-start page (where About HOPS isn't open) the start page's own one.
func TestTheDiskRoomAdviceIsOnlyForAFullDisk(t *testing.T) {
	full := fmt.Errorf("writing: %w", syscall.ENOSPC)
	quota := fmt.Errorf("writing: %w", syscall.EDQUOT)
	sqliteFull := errors.New("database or disk is full")
	denied := fmt.Errorf("writing: %w", fs.ErrPermission)
	other := errors.New("something else")
	for _, err := range []error{full, quota, sqliteFull} {
		if got := DataFolderCheckFor(err); got != DiskRoomCheck {
			t.Errorf("DataFolderCheckFor(%v) = %q, want the room advice", err, got)
		}
		if got := DataFolderCheckAtStartFor(err); got != DiskRoomCheck {
			t.Errorf("DataFolderCheckAtStartFor(%v) = %q, want the room advice", err, got)
		}
	}
	for _, err := range []error{denied, other, nil} {
		if got := DataFolderCheckFor(err); got != DataFolderCheck {
			t.Errorf("DataFolderCheckFor(%v) = %q, want the data-folder sentence", err, got)
		}
		if got := DataFolderCheckAtStartFor(err); got != DataFolderCheckAtStart {
			t.Errorf("DataFolderCheckAtStartFor(%v) = %q, want the start page's sentence", err, got)
		}
	}
	// The owner's words (2026-12-10, review 3.6e-h: "shorten everywhere").
	if DataFolderCheck != "check that HOPS can use its data folder (About HOPS, ⓘ in the top bar, shows where)" {
		t.Errorf("DataFolderCheck = %q", DataFolderCheck)
	}
	if DataFolderCheckSentence != Capital(DataFolderCheck) {
		t.Errorf("DataFolderCheckSentence = %q, not DataFolderCheck starting a sentence", DataFolderCheckSentence)
	}
	// One at-start sentence, verb "use" (true for a failed read and a failed write alike; review M2).
	if DataFolderCheckAtStart != "check that HOPS is allowed to use its data folder and that the disk it is on is working" {
		t.Errorf("DataFolderCheckAtStart = %q", DataFolderCheckAtStart)
	}
	if DataFolderCheckAtStartSentence != Capital(DataFolderCheckAtStart) {
		t.Errorf("DataFolderCheckAtStartSentence = %q, not DataFolderCheckAtStart starting a sentence", DataFolderCheckAtStartSentence)
	}
	// The can't-start page has no About HOPS and no Settings to point at.
	for _, bad := range []string{"About HOPS", "Settings"} {
		if strings.Contains(DataFolderCheckAtStart, bad) {
			t.Errorf("DataFolderCheckAtStart points at %s, which the can't-start page doesn't have: %q", bad, DataFolderCheckAtStart)
		}
	}
}

// RoomWhenFull swaps a message's data-folder sentence (either form, at a sentence's start or inside one) for the room
// advice only when the cause is a full disk.
func TestRoomWhenFullSwapsOnlyForAFullDisk(t *testing.T) {
	full := fmt.Errorf("writing: %w", syscall.ENOSPC)
	denied := fmt.Errorf("writing: %w", fs.ErrPermission)
	cases := []struct{ what, want string }{
		{"couldn't X. Restart; if it keeps happening, " + DataFolderCheck, "couldn't X. Restart; if it keeps happening, " + DiskRoomCheck},
		{"couldn't X. " + Capital(DataFolderCheck) + ", then try again", "couldn't X. " + Capital(DiskRoomCheck) + ", then try again"},
		{"start again; if it happens again, " + DataFolderCheckAtStart, "start again; if it happens again, " + DiskRoomCheck},
		{"couldn't X. " + Capital(DataFolderCheckAtStart), "couldn't X. " + Capital(DiskRoomCheck)},
		{"couldn't X. Try again", "couldn't X. Try again"},
	}
	for _, c := range cases {
		if got := RoomWhenFull(c.what, full); got != c.want {
			t.Errorf("RoomWhenFull(%q, full) = %q, want %q", c.what, got, c.want)
		}
		if got := RoomWhenFull(c.what, denied); got != c.what {
			t.Errorf("RoomWhenFull(%q, denied) = %q, want it unchanged", c.what, got)
		}
	}
}

// Review 3.6e F2: on Windows a full disk is ERROR_DISK_FULL (112) or ERROR_HANDLE_DISK_FULL (39), and a used-up quota
// ERROR_DISK_QUOTA_EXCEEDED (1295); syscall.Errno.Is maps none of them to ENOSPC/EDQUOT there. They get the room
// advice on Windows, and the same numbers (other errors on Linux and macOS) don't anywhere else.
func TestWindowsDiskFullAndQuotaGetTheRoomAdvice(t *testing.T) {
	was := onWindows
	t.Cleanup(func() { onWindows = was })
	wrap := func(n uintptr) error { return &fs.PathError{Op: "write", Path: "x", Err: syscall.Errno(n)} }

	onWindows = true
	for _, c := range []struct {
		n    uintptr
		want string
	}{{112, "the disk is full"}, {39, "the disk is full"}, {1295, "the disk quota is used up"}} {
		err := fmt.Errorf("saving: %w", wrap(c.n))
		if got := Cause(err); got != c.want {
			t.Errorf("on Windows, Cause(errno %d) = %q, want %q", c.n, got, c.want)
		}
		if got := DataFolderCheckFor(err); got != DiskRoomCheck {
			t.Errorf("on Windows, DataFolderCheckFor(errno %d) = %q, want the room advice", c.n, got)
		}
		if got := RoomWhenFull("couldn't X. "+DataFolderCheckSentence+".", err); got != "couldn't X. "+Capital(DiskRoomCheck)+"." {
			t.Errorf("on Windows, RoomWhenFull(errno %d) = %q", c.n, got)
		}
	}
	// Windows' words for a full disk, when only the message is left.
	if got := Cause(errors.New("write x: There is not enough space on the disk.")); got != "the disk is full" {
		t.Errorf("Cause(Windows' full-disk words) = %q", got)
	}

	onWindows = false
	for _, n := range []uintptr{112, 39, 1295} {
		if got := Cause(wrap(n)); got == "the disk is full" || got == "the disk quota is used up" {
			t.Errorf("off Windows, errno %d (not a full disk there) = %q", n, got)
		}
	}
}
