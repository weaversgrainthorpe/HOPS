package selfinstall

import (
	"errors"
	"io/fs"
	"os"
	"reflect"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

func aRecord() Record {
	return Record{
		Kind: string(Move), FromVersion: "3.1.0", ToVersion: "3.2.0",
		Old: hopsfind.Install{Program: "/home/sam/HOPS/backend/hops", Args: []string{"--data", "/home/sam/my data"},
			DataDir: "/home/sam/my data", PID: 812, Service: "hops.service", Kind: hopsfind.SystemService, User: "sam",
			Enabled: true, How: []string{"service hops.service"}},
		OldUnitFile: "/etc/systemd/system/hops.service", WasRunning: true, WasEnabled: true, Data: "/var/lib/hops",
		Stage: StageCopied, At: time.Date(2026, 12, 27, 14, 5, 0, 0, time.UTC),
	}
}

// withRecord is a computer with a program folder, and the record r in it.
func withRecord(t *testing.T, r Record) Layout {
	t.Helper()
	l := Layout{Root: t.TempDir()}
	if err := os.MkdirAll(l.Kept(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := l.WriteRecord(r); err != nil {
		t.Fatal(err)
	}
	return l
}

func TestRecord_RoundTrip(t *testing.T) {
	want := aRecord()
	l := withRecord(t, want)
	got, err := l.ReadRecord()
	if err != nil || got == nil || !reflect.DeepEqual(*got, want) {
		t.Fatalf("read back %+v, %v\nwant %+v", got, err, want)
	}
	if st, err := os.Stat(l.RecordFile()); err != nil || st.Mode().Perm() != 0o600 && runtime.GOOS != "windows" {
		t.Errorf("the file: %v, %v; want mode 0600", st, err)
	}

	want.Stage = StageStarted // over the one that is there
	if err := l.WriteRecord(want); err != nil {
		t.Fatal(err)
	}
	if got, err := l.ReadRecord(); err != nil || got.Stage != StageStarted {
		t.Errorf("after the second write: %+v, %v", got, err)
	}

	for range 2 { // clearing what isn't there is no error
		if err := l.ClearRecord(); err != nil {
			t.Fatal(err)
		}
		if got, err := l.ReadRecord(); got != nil || err != nil {
			t.Errorf("cleared: %+v, %v; want none", got, err)
		}
	}
	if names, _ := os.ReadDir(l.ProgramDir()); len(names) != 1 { // previous
		t.Errorf("left in the program folder: %v", names)
	}
}

// A moment in another zone is kept as the same moment, in UTC.
func TestRecord_TimeInUTC(t *testing.T) {
	r := aRecord()
	r.At = r.At.In(time.FixedZone("elsewhere", 3600))
	l := withRecord(t, r)
	b, err := os.ReadFile(l.RecordFile())
	if err != nil || !strings.Contains(string(b), `"2026-12-27T14:05:00Z"`) {
		t.Errorf("%v: %s", err, b)
	}
}

// The record of an install under way and the one kept for going back are 2 files, and neither is read for the other.
func TestRecord_KeptIsApart(t *testing.T) {
	l := withRecord(t, aRecord())
	if got, err := l.ReadKeptRecord(); got != nil || err != nil {
		t.Fatalf("kept: %+v, %v; want none", got, err)
	}
	if err := os.Rename(l.RecordFile(), l.KeptRecordFile()); err != nil {
		t.Fatal(err)
	}
	if got, err := l.ReadKeptRecord(); err != nil || got == nil || got.FromVersion != "3.1.0" {
		t.Errorf("kept: %+v, %v", got, err)
	}
	if got, err := l.ReadRecord(); got != nil || err != nil {
		t.Errorf("under way: %+v, %v; want none", got, err)
	}
}

func TestRecord_Damaged(t *testing.T) {
	l := withRecord(t, aRecord())
	b, err := os.ReadFile(l.RecordFile())
	if err != nil {
		t.Fatal(err)
	}
	whole := string(b)
	for what, text := range map[string]string{
		"empty":              "",
		"cut off":            whole[:len(whole)/2],
		"not a record":       "{}",
		"null":               "null",
		"unknown stage":      strings.Replace(whole, `"copied"`, `"dancing"`, 1),
		"unknown kind":       strings.Replace(whole, `"move"`, `"dance"`, 1),
		"unknown field":      strings.Replace(whole, `"FromVersion"`, `"Wherefrom"`, 1),
		"more after it":      whole + "{}",
		"far too long":       whole + strings.Repeat(" ", 2<<20),
		"no time":            strings.Replace(whole, `"2026-12-27T14:05:00Z"`, `"0001-01-01T00:00:00Z"`, 1),
		"no data folder":     strings.Replace(whole, `"/var/lib/hops"`, `""`, 1),
		"no old data folder": strings.Replace(whole, `"DataDir": "/home/sam/my data"`, `"DataDir": ""`, 1),
		"no version to be":   strings.Replace(whole, `"ToVersion": "3.2.0"`, `"ToVersion": ""`, 1),
	} {
		if text == whole {
			t.Fatalf("%s: the text wasn't changed", what)
		}
		if err := os.WriteFile(l.RecordFile(), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := l.ReadRecord()
		if got != nil || err == nil || !strings.Contains(err.Error(), l.RecordFile()) {
			t.Errorf("%s: %+v, %v; want an error that names the file", what, got, err)
		}
	}
	if err := os.Remove(l.RecordFile()); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(l.RecordFile(), 0o700); err != nil {
		t.Fatal(err)
	}
	if got, err := l.ReadRecord(); got != nil || err == nil {
		t.Errorf("a folder in its place: %+v, %v; want an error", got, err)
	}
}

// One that a newer HOPS wrote, in a way that isn't known here, says which HOPS that was. (Decide's screens go by it.)
func TestRecord_OfANewerHOPS(t *testing.T) {
	l := withRecord(t, aRecord())
	b, err := os.ReadFile(l.RecordFile())
	if err != nil {
		t.Fatal(err)
	}
	newer := strings.NewReplacer(`"ToVersion": "3.2.0"`, `"ToVersion": "3.3.0"`, `"URL": ""`, `"URL": "http://192.168.1.5:8000"`, `"WasRunning"`, `"Ran"`, `"copied"`, `"packed"`).Replace(string(b))
	if err := os.WriteFile(l.RecordFile(), []byte(newer), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = l.ReadRecord()
	if d := (*DamagedRecord)(nil); !errors.As(err, &d) || d.ToVersion != "3.3.0" || d.URL != "http://192.168.1.5:8000" || d.File != l.RecordFile() {
		t.Errorf("%#v", err)
	}
}

// Without an old HOPS there is no old data folder to know.
func TestRecord_NoOldHOPS(t *testing.T) {
	for _, kind := range []Action{FreshInstall, UseDataInPlace} {
		r := aRecord()
		r.Kind, r.Old, r.FromVersion = string(kind), hopsfind.Install{}, ""
		if got, err := withRecord(t, r).ReadRecord(); err != nil || got == nil {
			t.Errorf("%s: %v", kind, err)
		}
	}
}

// Whatever fails while a record is written, the one that was there is still whole, and no part of the new one is left.
func TestRecord_WriteFails(t *testing.T) {
	was := do
	t.Cleanup(func() { do = was })
	for what, breakIt := range map[string]func(){
		"make":   func() { do.Create = func(string) (*os.File, error) { return nil, syscall.ENOSPC } },
		"sync":   func() { do.Sync = func(*os.File) error { return syscall.EIO } },
		"rename": func() { do.Rename = func(string, string) error { return syscall.EIO } },
	} {
		do = was
		l := withRecord(t, aRecord())
		breakIt()
		next := aRecord()
		next.Stage = StagePlaced
		if err := l.WriteRecord(next); err == nil {
			t.Errorf("%s: no error", what)
		}
		do = was
		if got, err := l.ReadRecord(); err != nil || got.Stage != StageCopied {
			t.Errorf("%s: %+v, %v; want the one that was there", what, got, err)
		}
		if _, err := os.Lstat(l.RecordFile() + ".new"); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: a part of the new one is left (%v)", what, err)
		}
	}
	do = was
	l := withRecord(t, aRecord())
	do.SyncDir = func(string) error { return syscall.EIO }
	if err := l.WriteRecord(aRecord()); err == nil {
		t.Error("the disk didn't confirm the write, and that wasn't said")
	}
	if err := l.ClearRecord(); err == nil {
		t.Error("the disk didn't confirm the clearing, and that wasn't said")
	}
}

// One left by a power cut is written over.
func TestRecord_LeftoverNew(t *testing.T) {
	l := withRecord(t, aRecord())
	if err := os.WriteFile(l.RecordFile()+".new", []byte("half"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := l.WriteRecord(aRecord()); err != nil {
		t.Error(err)
	}
}
