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
	if DataFolderCheck != "check that HOPS can use its data folder (About HOPS, "+AboutButtonWhere+", shows where it is)" {
		t.Errorf("DataFolderCheck = %q", DataFolderCheck)
	}
	if DataFolderCheckSentence != Capital(DataFolderCheck) {
		t.Errorf("DataFolderCheckSentence = %q, not DataFolderCheck starting a sentence", DataFolderCheckSentence)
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
