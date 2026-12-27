package selfinstall

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopsfind"
)

// Stage is the last step of an install that is done.
type Stage string

// The stages, in their order.
const (
	StageAsked   Stage = "asked"   // the admin said yes; nothing has been changed
	StageStopped Stage = "stopped" // the old HOPS is stopped
	StageCopied  Stage = "copied"  // its data is copied and compared
	StagePlaced  Stage = "placed"  // the new program, service and data are in place
	StageStarted Stage = "started" // the new HOPS has been started, so it may have been used since
	StageChecked Stage = "checked" // it works; only tidying up is left
)

var stages = []Stage{StageAsked, StageStopped, StageCopied, StagePlaced, StageStarted, StageChecked}

// started reports whether the new HOPS may have changed its data.
func (s Stage) started() bool { return s == StageStarted || s == StageChecked }

// Record is what an install found and how far it got: what undoing it, finishing it after a power cut, and going back
// need to know.
type Record struct {
	Kind        string // the Action
	FromVersion string // "" if it couldn't be read, or there was no HOPS
	ToVersion   string
	URL         string           // Options.URL: where ToVersion was fetched from, as typed
	Old         hopsfind.Install // the HOPS that was here; empty if there was none
	OldUnitFile string           // its service's file, "" if none
	WasRunning  bool
	WasEnabled  bool
	Data        string // the data folder of the new HOPS
	Stage       Stage
	At          time.Time // when the install began

	// What Run, Undo and Resume add. run.go has the table of what each step leaves.
	Step       string   // the step that was about to be done
	Undoing    bool     // that step and every one before it are being undone
	Undone     []string // those that are undone already
	Changed    bool     // the new HOPS was started, so its data may not be what it was
	Host       string   // the new HOPS's --host, "" for none
	Ports      []int    // where it may answer, besides the port in its data folder
	Unit       unitWas  // what becomes of the service hops that was there
	UnitFile   bool     // its file was there, and not only changes made to it
	ProgramWas bool     // there was something called hops in the program folder
	DataWas    bool     // Data was there
	Aside      string   // where that goes when other data takes its place, "" if it stays
	Keep       []string // copies that stay until the computer was restarted: the disk didn't confirm the change they were for
	Newer      string   // where the new HOPS's data is kept when the admin chose to go back from it, "" to delete it
	DataBack   bool     // undoing: what was in Data before is there again
	Owners     *Owners  // whose Data was, and what is in it; nil before that was looked at
	FolderWas  *Owners  // whose the program folder was; nil if this run made it
	Folders    []string // the folders that this run made to get to the program folder
	Made       Made     // what this run made of the account hops
	Notes      []string // what the last lines have to say besides
}

// mostOfRecord is far more than a record takes.
const mostOfRecord = 1 << 20

// ReadRecord reads the record of an install that isn't finished: nil if there is none. One that can't be read, or isn't
// whole, is an error, never "none".
func (l Layout) ReadRecord() (*Record, error) { return readRecord(l.RecordFile()) }

// ReadKeptRecord reads the record of the HOPS kept for going back, as ReadRecord does.
func (l Layout) ReadKeptRecord() (*Record, error) { return readRecord(l.KeptRecordFile()) }

func readRecord(file string) (*Record, error) {
	f, err := os.Open(file) // #nosec G304 -- a fixed name in the program folder
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, couldnt("read", file, err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, mostOfRecord+1))
	if err != nil {
		return nil, couldnt("read", file, err)
	}
	var r Record
	in := json.NewDecoder(bytes.NewReader(b))
	in.DisallowUnknownFields()
	err = in.Decode(&r)
	if err == nil {
		if _, more := in.Token(); !errors.Is(more, io.EOF) {
			err = errors.New("there is something after it")
		}
	}
	if err != nil || len(b) > mostOfRecord || !r.whole() {
		// One of a newer HOPS may have more in it than is known here, so its version, and where that came from, is all that is
		// looked for.
		var to struct{ ToVersion, URL string }
		if json.Unmarshal(b, &to) != nil {
			to.ToVersion, to.URL = "", ""
		}
		return nil, &DamagedRecord{file, to.ToVersion, to.URL, err}
	}
	return &r, nil
}

// DamagedRecord is a record that can't be used: it is damaged, or was written by a newer HOPS in a way that isn't known
// here.
type DamagedRecord struct {
	File      string
	ToVersion string // the version it is about, "" if even that can't be read
	URL       string // where that was fetched from, as typed
	cause     error
}

func (d *DamagedRecord) Error() string { return named(d.File) + " is damaged, so it can't be read" }
func (d *DamagedRecord) Unwrap() error { return d.cause }

func (r Record) whole() bool {
	withOld := slices.Contains([]Action{Move, UpgradeInPlace, Repair}, Action(r.Kind))
	return slices.Contains(stages, r.Stage) && slices.Contains(installs, Action(r.Kind)) && r.ToVersion != "" && r.Data != "" &&
		!r.At.IsZero() && (r.Old.DataDir != "" || !withOld)
}

// WriteRecord writes the record of the install under way, in the program folder, which has to be there: beside the one
// that is there, onto the disk, and then in its place. Only root can read it. On an error the one that was there is
// still whole, or the new one is there and the disk hasn't confirmed it.
func (l Layout) WriteRecord(r Record) error {
	r.At = r.At.UTC()
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return couldnt("write", l.RecordFile(), err)
	}
	half := l.RecordFile() + ".new"
	if err := do.RemoveAll(half); err != nil { // left by a power cut
		return couldnt("remove", half, err)
	}
	err = writeNew(half, append(b, '\n'))
	if err == nil {
		err = rename(half, l.RecordFile())
	}
	if err != nil {
		if left := do.RemoveAll(half); left != nil {
			err = also(err, couldnt("remove", half, left))
		}
		return err
	}
	return syncDir(l.ProgramDir())
}

// writeNew writes a file that isn't there yet, for root alone, onto the disk.
func writeNew(file string, b []byte) error {
	f, err := do.Create(file)
	if err != nil {
		return couldnt("write", file, err)
	}
	_, err = f.Write(b)
	if err == nil {
		err = do.Sync(f)
	}
	if closed := f.Close(); err == nil {
		err = closed
	}
	if err != nil {
		return couldnt("write", file, err)
	}
	return nil
}

// ClearRecord removes the record of an install that is finished, or undone. None there is no error.
func (l Layout) ClearRecord() error {
	if err := do.Remove(l.RecordFile()); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return couldnt("remove", l.RecordFile(), err)
	}
	return syncDir(filepath.Dir(l.RecordFile()))
}
