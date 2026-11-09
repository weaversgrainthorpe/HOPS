package settings

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

func open(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "hops-helper", "settings.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return s, path
}

func TestOpenMissingIsEmpty(t *testing.T) {
	s, path := open(t)
	if s.Folder() != "" || s.Problem() != "" {
		t.Errorf("folder %q problem %q", s.Folder(), s.Problem())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("opening wrote a file: %v", err)
	}
}

func TestSettingsAtomicWrite(t *testing.T) {
	s, path := open(t)
	if err := s.SetFolder("/home/x/HOPS actions"); err != nil {
		t.Fatal(err)
	}
	tok, _, err := s.Connect("http://hops.lan")
	if err != nil {
		t.Fatal(err)
	}

	// The file holds the shape in the Fixed decisions, and the hash, never the token.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), tok) {
		t.Error("the token is stored in clear")
	}
	var f struct {
		Folder      string `json:"folder"`
		Connections []struct {
			Origin, TokenHash, AddedAt string
		} `json:"connections"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	if f.Folder != "/home/x/HOPS actions" || len(f.Connections) != 1 || f.Connections[0].Origin != "http://hops.lan" ||
		f.Connections[0].TokenHash != HashToken(tok) || f.Connections[0].AddedAt == "" {
		t.Errorf("file = %s", raw)
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
			t.Errorf("mode %v, want 0600", fi.Mode().Perm())
		}
	}
	// No temporary files are left beside it.
	ents, _ := os.ReadDir(filepath.Dir(path))
	if len(ents) != 1 {
		t.Errorf("folder holds %d entries, want just settings.json", len(ents))
	}

	// A write that fails leaves the old file whole, and the store unchanged.
	if runtime.GOOS != "windows" && os.Getuid() != 0 {
		dir := filepath.Dir(path)
		os.Chmod(dir, 0o500)
		defer os.Chmod(dir, 0o700)
		if err := s.SetFolder("/elsewhere"); err == nil {
			t.Fatal("a write into a read-only folder succeeded")
		}
		if s.Folder() != "/home/x/HOPS actions" {
			t.Errorf("store changed to %q after a failed write", s.Folder())
		}
		after, _ := os.ReadFile(path)
		if string(after) != string(raw) {
			t.Error("the old file changed after a failed write")
		}
	}

	// A new store reads it all back.
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if s2.Folder() != "/home/x/HOPS actions" || !s2.Valid("http://hops.lan", tok) {
		t.Error("reopened store lost the settings")
	}
}

func TestConnectValidDisconnect(t *testing.T) {
	s, _ := open(t)
	a, _, _ := s.Connect("http://hops.lan")
	b, _, _ := s.Connect("http://hops.lan") // a second browser
	if a == b || len(a) < 32 {
		t.Fatalf("tokens %q %q", a, b)
	}
	if !s.Valid("http://hops.lan", a) || !s.Valid("http://hops.lan", b) {
		t.Error("tokens not valid")
	}
	if s.Valid("http://other.lan", a) || s.Valid("http://hops.lan", "") || s.Valid("http://hops.lan", "x") {
		t.Error("a token is valid where it should not be")
	}
	if !s.HasOrigin("http://hops.lan") || s.HasOrigin("http://other.lan") {
		t.Error("HasOrigin wrong")
	}
	if err := s.Disconnect("http://hops.lan", a); err != nil {
		t.Fatal(err)
	}
	if s.Valid("http://hops.lan", a) || !s.Valid("http://hops.lan", b) {
		t.Error("disconnect removed the wrong token")
	}
	s.Disconnect("http://hops.lan", b)
	if s.HasOrigin("http://hops.lan") {
		t.Error("origin still connected")
	}
}

func TestCorruptFileIsKeptAndReported(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(path, []byte("{not json"), 0o600)
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Problem() == "" {
		t.Error("a corrupt file was dropped silently")
	}
	matches, _ := filepath.Glob(path + ".unreadable-*")
	if len(matches) != 1 {
		t.Fatalf("old file not kept aside: %v", matches)
	}
	if b, _ := os.ReadFile(matches[0]); string(b) != "{not json" {
		t.Error("kept copy differs")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("corrupt file still in place")
	}
}

func TestConnectionsCappedPerOrigin(t *testing.T) {
	s, _ := open(t)
	var toks []string
	for i := 0; i < MaxPerOrigin+2; i++ {
		tok, _, err := s.Connect("http://hops.lan")
		if err != nil {
			t.Fatal(err)
		}
		toks = append(toks, tok)
	}
	other, _, _ := s.Connect("http://other.lan")
	if s.Valid("http://hops.lan", toks[0]) || s.Valid("http://hops.lan", toks[1]) {
		t.Error("the oldest tokens were kept")
	}
	for _, tok := range toks[2:] {
		if !s.Valid("http://hops.lan", tok) {
			t.Error("a recent token was dropped")
		}
	}
	if !s.Valid("http://other.lan", other) {
		t.Error("another origin was affected")
	}
}

func TestProblemClearedOnConnect(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(path, []byte("{not json"), 0o600)
	s, _ := Open(path)
	if s.Problem() == "" {
		t.Fatal("no problem")
	}
	s.Connect("http://hops.lan")
	if s.Problem() != "" {
		t.Error("problem still reported after connecting again")
	}
}

// Each connection gets a random, non-secret tokenId, stored next to its
// tokenHash. ProofKey gives the token's SHA-256 only for that tokenId under
// its own HOPS address.
func TestTokenIDAndProofKey(t *testing.T) {
	s, path := open(t)
	tok, id, err := s.Connect("http://hops.lan")
	if err != nil {
		t.Fatal(err)
	}
	_, id2, _ := s.Connect("http://hops.lan")
	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(id) || id == id2 || strings.Contains(tok, id) {
		t.Fatalf("tokenIds %q %q", id, id2)
	}
	raw, _ := os.ReadFile(path)
	var f struct {
		Connections []struct{ TokenID, TokenHash string } `json:"connections"`
	}
	json.Unmarshal(raw, &f)
	if len(f.Connections) != 2 || f.Connections[0].TokenID != id || f.Connections[0].TokenHash != HashToken(tok) {
		t.Errorf("stored %+v", f.Connections)
	}
	key, ok := s.ProofKey("http://hops.lan", id)
	want := sha256.Sum256([]byte(tok))
	if !ok || !bytes.Equal(key, want[:]) {
		t.Errorf("ProofKey = %x %v, want %x", key, ok, want)
	}
	if _, ok := s.ProofKey("http://other.lan", id); ok {
		t.Error("another HOPS address got the key")
	}
	if _, ok := s.ProofKey("http://hops.lan", "0123456789abcdef0123456789abcdef"); ok {
		t.Error("an unknown tokenId got a key")
	}
	if _, ok := s.ProofKey("http://hops.lan", ""); ok {
		t.Error("an empty tokenId got a key")
	}
	// Disconnecting the token removes its tokenId too.
	if err := s.Disconnect("http://hops.lan", tok); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.ProofKey("http://hops.lan", id); ok {
		t.Error("a disconnected tokenId still has a key")
	}
}
