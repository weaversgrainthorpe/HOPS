package api

import (
	"fmt"
	"hash/fnv"
	"strings"
	"sync"

	"github.com/weaversgrainthorpe/HOPS/internal/configdoc"
	"github.com/weaversgrainthorpe/HOPS/internal/store"
	"github.com/weaversgrainthorpe/HOPS/internal/version"
)

// HOPS 2 app-wide settings that HOPS 3 does not use (configdoc.V2Globals):
// told to the user, never dropped silently. The start-up upgrade shows them
// as a one-time notice; an import lists them with the things not carried over.

// noticeV2SettingsPrefix starts the id of the upgrade's not-carried notice;
// the rest is a hash of its text.
const noticeV2SettingsPrefix = "v2-settings-not-carried-"

// v2GlobalSource says where the HOPS 2 settings came from, which decides what HOPS did with them and where the
// user's custom CSS can still be found.
type v2GlobalSource int

const (
	v2FromUpgrade v2GlobalSource = iota // the start-up v2→v3 migration
	v2FromImport                        // an imported file
)

// v2GlobalLines is one sentence per setting not carried over, in the upgrade list's words (store.V2SettingWords:
// one wording for HOPS 2's settings and the Theme settings button; review 3.6c list r2, N4).
func v2GlobalLines(globals []configdoc.V2Global, from v2GlobalSource) []string {
	release := version.Release(version.String()) // as upgradeBackupPlace names the safety backup
	if release == "" {
		release = version.String()
	}
	src := store.V2SettingsFrom{UpgradeTo: release}
	if from == v2FromImport {
		src = store.V2SettingsFrom{Imported: true}
	}
	out := make([]string, 0, len(globals))
	for _, g := range globals {
		out = append(out, store.V2SettingWords(g, src)+".")
	}
	return out
}

// v2NoteState holds, for this process, the upgrade's not-carried notice text
// until it is dismissed.
type v2NoteState struct {
	mu   sync.Mutex
	text string
}

func (s *v2NoteState) set(lines []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.text = strings.Join(lines, " ")
}

// notice returns the current notice, or false when there is none.
func (s *v2NoteState) notice() (notice, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.text == "" {
		return notice{}, false
	}
	h := fnv.New32a()
	h.Write([]byte(s.text)) // #nosec G104 -- hash.Hash.Write never returns an error
	return notice{ID: fmt.Sprintf("%s%08x", noticeV2SettingsPrefix, h.Sum32()), Text: s.text}, true
}

func (s *v2NoteState) isCurrent(id string) bool {
	n, ok := s.notice()
	return ok && n.ID == id
}

// clearIf drops the notice when id is still it (dismissed).
func (s *v2NoteState) clearIf(id string) {
	if s.isCurrent(id) {
		s.mu.Lock()
		s.text = ""
		s.mu.Unlock()
	}
}
