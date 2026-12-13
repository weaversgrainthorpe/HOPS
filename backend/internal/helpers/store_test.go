package helpers

import (
	"crypto/ed25519"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// The paired computers live in the tables since phase 3.8 a2 (store/helpers_test.go tests them); what is tested
// here is the pairing's pure parts and the old copy's last scripts list (until a4).

func testDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec("PRAGMA foreign_keys=ON"); err != nil { // as database.go
		t.Fatal(err)
	}
	for _, s := range Schema {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

var t0 = time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)

func moveProof(secret, code string) string {
	return hex.EncodeToString(ed25519.Sign(MoveKey(secret), []byte("hops-helper-move-v2 "+code)))
}

// The old copy's last scripts list of a computer: none, then what it sent, with when; an id it doesn't hold is
// ErrNotFound (until a4 asks for the list live).
func TestSavedActions(t *testing.T) {
	db := testDB(t)
	s := NewStore(db)
	if _, err := db.Exec(`INSERT INTO helpers (id, name, secret_hash, created_at) VALUES ('h1', 'pgdev', x'00', ?)`, dbTime(t0)); err != nil {
		t.Fatal(err)
	}
	if raw, at, err := s.Actions("h1"); raw != nil || at != nil || err != nil {
		t.Errorf("no listing yet: %s %v %v", raw, at, err)
	}
	if err := s.SaveActions("h1", Listing(`{"actions":[]}`), t0.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	raw, at, err := s.Actions("h1")
	if err != nil || string(raw) != `{"actions":[]}` || at == nil || !at.Equal(t0.Add(2*time.Minute)) {
		t.Errorf("Actions = %s %v %v", raw, at, err)
	}
	if err := s.SaveActions("nope", Listing(`{}`), t0); !errors.Is(err, ErrNotFound) {
		t.Errorf("SaveActions of an unknown id: %v", err)
	}
	if _, _, err := s.Actions("nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Actions of an unknown id: %v", err)
	}
}

// A pairing code: 16 characters of Crockford's base32 in groups of four; stored upper case without dashes or
// spaces, so a code typed in lower case or with its dashes moved still works.
func TestPairingCodeShape(t *testing.T) {
	code, err := NewPairingCode()
	if err != nil || len(code) != 19 || strings.Count(code, "-") != 3 || strings.ContainsAny(code, "ILOU") {
		t.Fatalf("code %q %v", code, err)
	}
	if CanonCode(strings.ToLower(" "+code[:7]+"-"+code[7:])) != strings.ReplaceAll(code, "-", "") {
		t.Errorf("CanonCode of %q", code)
	}
	if id, secret, ok := ParseAuth("HOPS-Helper abc.def"); !ok || id != "abc" || secret != "def" {
		t.Errorf("ParseAuth: %q %q %v", id, secret, ok)
	}
	for _, bad := range []string{"", "Bearer abc.def", "HOPS-Helper abc", "HOPS-Helper .def", "HOPS-Helper abc."} {
		if _, _, ok := ParseAuth(bad); ok {
			t.Errorf("ParseAuth(%q) ok", bad)
		}
	}
}

// The same vector as the helper's link.TestMoveProofVector: the Move key
// of "test-secret-0001" (Ed25519 from the seed HMAC-SHA256(secret,
// "hops-helper-move-key-v2")), and its signature of
// "hops-helper-move-v2 K7Q1-ABCD".
const (
	moveVectorPublic = "5e0accf5176c4243e2abeafd3ace4a0b7423473e11b005c8c048566e0cb9130e"
	moveVectorProof  = "fa7aa6b7937c2fc474627bcd9d5fe6f6f28101fada39f7e4cbc72a0669d7b05972b96aa78375bef473d53b759b93602feb294955b7e204792b6031524233f902"
)

func TestMoveKeyVector(t *testing.T) {
	pub := MoveKey("test-secret-0001").Public().(ed25519.PublicKey)
	if got := hex.EncodeToString(pub); got != moveVectorPublic {
		t.Errorf("MoveKey public = %s, want %s", got, moveVectorPublic)
	}
	if got := moveProof("test-secret-0001", "K7Q1-ABCD"); got != moveVectorProof {
		t.Errorf("proof = %s", got)
	}
	if !VerifyMoveProof(pub, "K7Q1-ABCD", moveVectorProof) || !VerifyMoveProof(pub, "K7Q1-ABCD", strings.ToUpper(moveVectorProof)) {
		t.Error("the pinned proof doesn't verify")
	}
	for name, c := range map[string][2]string{
		"other code": {"K7Q1-ABCE", moveVectorProof},
		"short":      {"K7Q1-ABCD", moveVectorProof[:126]},
		"not hex":    {"K7Q1-ABCD", "zz" + moveVectorProof[2:]},
		"empty":      {"K7Q1-ABCD", ""},
	} {
		if VerifyMoveProof(pub, c[0], c[1]) {
			t.Errorf("%s verified", name)
		}
	}
	if VerifyMoveProof(nil, "K7Q1-ABCD", moveVectorProof) {
		t.Error("verified with no key")
	}
}

func TestParseTimeEveryStoredForm(t *testing.T) {
	want := time.Date(2026, 11, 25, 4, 20, 57, 500_000_000, time.UTC)
	for _, s := range []string{"2026-11-25T04:20:57.5Z", "2026-11-25T04:20:57.500000000Z", "2026-11-25T15:20:57.5+11:00", "2026-11-25 04:20:57.5"} {
		got := parseTime(sql.NullString{String: s, Valid: true})
		if got == nil || !got.Equal(want) {
			t.Errorf("parseTime(%q) = %v, want %v", s, got, want)
		}
	}
	if parseTime(sql.NullString{String: "not a time", Valid: true}) != nil || parseTime(sql.NullString{}) != nil {
		t.Error("an unreadable or missing time must be nil")
	}
}
