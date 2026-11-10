package helpers

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func testDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	for _, s := range Schema {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

var t0 = time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)

func pgdev() Hello {
	return Hello{Name: "pgdev", Version: "3.2.0", OS: "linux", Arch: "amd64", Account: "jo", Folder: "/home/jo/HOPS actions"}
}

func TestPairCodeSingleUse(t *testing.T) {
	s := NewStore(testDB(t))
	code, exp, err := s.MintCode(t0)
	if err != nil {
		t.Fatal(err)
	}
	if !exp.Equal(t0.Add(time.Hour)) {
		t.Errorf("expires %v", exp)
	}
	if !s.CodeValid(code, t0) || !s.CodeValid(code, t0) {
		t.Fatal("a fresh code isn't valid (or checking it used it)")
	}
	id, secret, err := s.Redeem(code, pgdev(), t0)
	if err != nil || id == "" || secret == "" {
		t.Fatalf("Redeem = %q %q %v", id, secret, err)
	}
	if raw, err := base64.RawURLEncoding.DecodeString(secret); err != nil || len(raw) != 32 {
		t.Errorf("secret %q isn't 32 random bytes in base64url", secret)
	}
	if _, _, err := s.Redeem(code, pgdev(), t0); !errors.Is(err, ErrCodeInvalid) {
		t.Errorf("second use: %v, want code-invalid", err)
	}
	if s.CodeValid(code, t0) {
		t.Error("a used code is still valid")
	}
	if _, _, err := s.Redeem("NOT-A-CODE", pgdev(), t0); !errors.Is(err, ErrCodeInvalid) {
		t.Errorf("unknown code: %v", err)
	}
	if _, _, err := s.Redeem("", pgdev(), t0); !errors.Is(err, ErrCodeInvalid) {
		t.Errorf("empty code: %v", err)
	}
}

func TestPairCodeExpiresAfterAnHour(t *testing.T) {
	s := NewStore(testDB(t))
	code, _, _ := s.MintCode(t0)
	late := t0.Add(time.Hour)
	if s.CodeValid(code, late) {
		t.Error("valid at one hour")
	}
	if _, _, err := s.Redeem(code, pgdev(), late); !errors.Is(err, ErrCodeInvalid) {
		t.Errorf("Redeem at one hour: %v", err)
	}
	// Just inside the hour it works; typed in lower case with spaces too.
	code2, _, _ := s.MintCode(t0)
	if _, _, err := s.Redeem(" "+bytesLower(code2)+" ", pgdev(), late.Add(-time.Second)); err != nil {
		t.Errorf("Redeem just inside the hour: %v", err)
	}
}

func bytesLower(s string) string { return string(bytes.ToLower([]byte(s))) }

func TestPairStoresHashesOnly(t *testing.T) {
	db := testDB(t)
	s := NewStore(db)
	code, _, _ := s.MintCode(t0)
	var codeRows int
	db.QueryRow(`SELECT COUNT(*) FROM helper_codes WHERE hash = ? OR hash = ?`, code, []byte(code)).Scan(&codeRows)
	if codeRows != 0 {
		t.Error("the code is stored as itself")
	}
	id, secret, err := s.Redeem(code, pgdev(), t0)
	if err != nil {
		t.Fatal(err)
	}
	var hash []byte
	if err := db.QueryRow(`SELECT secret_hash FROM helpers WHERE id = ?`, id).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if string(hash) == secret || bytes.Contains(hash, []byte(secret)) || len(hash) != 32 {
		t.Errorf("secret_hash %x is not a SHA-256 of the secret", hash)
	}
	// Nothing anywhere in the row holds the secret.
	var row string
	db.QueryRow(`SELECT id||name||account||os||arch||version||folder FROM helpers`).Scan(&row)
	if bytes.Contains([]byte(row), []byte(secret)) {
		t.Error("the secret is stored in plain text")
	}
}

func TestAuthRejectsRemovedAndWrong(t *testing.T) {
	s := NewStore(testDB(t))
	code, _, _ := s.MintCode(t0)
	id, secret, _ := s.Redeem(code, pgdev(), t0)
	h, err := s.Auth("HOPS-Helper " + id + "." + secret)
	if err != nil || h.ID != id || h.Name != "pgdev" || h.Account != "jo" {
		t.Fatalf("Auth = %+v %v", h, err)
	}
	for _, bad := range []string{
		"", "Bearer x", "HOPS-Helper " + id, "HOPS-Helper " + id + ".", "HOPS-Helper ." + secret,
		"HOPS-Helper " + id + "." + secret + "x", "HOPS-Helper other." + secret,
	} {
		if _, err := s.Auth(bad); !errors.Is(err, ErrHelperRemoved) {
			t.Errorf("Auth(%q) = %v, want helper-removed", bad, err)
		}
	}
	if err := s.Remove(id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Auth("HOPS-Helper " + id + "." + secret); !errors.Is(err, ErrHelperRemoved) {
		t.Errorf("after Remove: %v", err)
	}
	if err := s.Remove(id); !errors.Is(err, ErrNotFound) {
		t.Errorf("second Remove: %v", err)
	}
}

// RemoveUnused (POST /api/helpers/unpair) removes a helper only while it
// is unused since pairing: once it has opened its link, said hello or
// listed its actions it is established and kept.
func TestRemoveUnusedOnlyWhileUnused(t *testing.T) {
	s := NewStore(testDB(t))
	pair := func() string {
		code, _, _ := s.MintCode(t0)
		id, _, err := s.Redeem(code, pgdev(), t0)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	fresh := pair()
	if err := s.RemoveUnused(fresh); err != nil {
		t.Fatalf("fresh: %v", err)
	}
	if _, err := s.Get(fresh); !errors.Is(err, ErrNotFound) {
		t.Errorf("fresh helper still there: %v", err)
	}
	if err := s.RemoveUnused(fresh); !errors.Is(err, ErrNotFound) {
		t.Errorf("gone: %v, want ErrNotFound", err)
	}
	for name, use := range map[string]func(id string) error{
		"linked":   func(id string) error { return s.Seen(id, t0.Add(time.Second)) },
		"hello":    func(id string) error { return s.SaveHello(id, Hello{Version: "3.2.0", Link: 1}, t0.Add(time.Second)) },
		"listed":   func(id string) error { return s.SaveActions(id, []byte(`{"actions":[]}`), t0.Add(time.Second)) },
		"sameTime": func(id string) error { return s.SaveHello(id, Hello{Version: "3.2.0", Link: 1}, t0) },
	} {
		id := pair()
		if err := use(id); err != nil {
			t.Fatal(name, err)
		}
		if err := s.RemoveUnused(id); !errors.Is(err, ErrEstablished) {
			t.Errorf("%s: %v, want ErrEstablished", name, err)
		}
		if _, err := s.Get(id); err != nil {
			t.Errorf("%s: helper not kept: %v", name, err)
		}
	}
}

// Rulings F and I: a re-pair proving the current secret (never sending it)
// keeps the helper (same id, name kept), rotates the secret and uses the
// code. A wrong proof is refused and leaves the code unused; an id HOPS
// doesn't know pairs as a new helper.
func TestRepairKeepsIdentity(t *testing.T) {
	s := NewStore(testDB(t))
	code, _, _ := s.MintCode(t0)
	id, secret, _ := s.Redeem(code, pgdev(), t0)
	if err := s.Rename(id, "Plex box"); err != nil {
		t.Fatal(err)
	}

	code2, _, _ := s.MintCode(t0)
	h := pgdev()
	h.Version, h.Folder, h.HelperID, h.Proof = "3.2.1", "/srv/actions", id, RepairProof(hashOf(secret), code2)
	id2, secret2, err := s.Redeem(code2, h, t0)
	if err != nil || id2 != id || secret2 == secret {
		t.Fatalf("re-pair = %q %q %v", id2, secret2, err)
	}
	if _, err := s.Auth("HOPS-Helper " + id + "." + secret); err == nil {
		t.Error("the old secret still works")
	}
	got, err := s.Auth("HOPS-Helper " + id + "." + secret2)
	if err != nil || got.Name != "Plex box" || got.Version != "3.2.1" || got.Folder != "/srv/actions" {
		t.Errorf("after re-pair %+v %v", got, err)
	}
	if s.CodeValid(code2, t0) {
		t.Error("the re-pair didn't use the code")
	}
	if l, _ := s.List(); len(l) != 1 {
		t.Errorf("%d helpers, want 1", len(l))
	}

	// A proof made with the old secret, another code's proof, a guess, or
	// none: refused, nothing written, the code still unused.
	code3, _, _ := s.MintCode(t0)
	for name, proof := range map[string]string{
		"old secret": RepairProof(hashOf(secret), code3),
		"other code": RepairProof(hashOf(secret2), code2),
		"guess":      "00",
		"none":       "",
	} {
		h.Proof = proof
		if _, _, err := s.Redeem(code3, h, t0); !errors.Is(err, ErrProofInvalid) {
			t.Errorf("%s: %v, want ErrProofInvalid", name, err)
		}
		if !s.CodeValid(code3, t0) {
			t.Errorf("%s: the refused re-pair used the code", name)
		}
	}
	if l, _ := s.List(); len(l) != 1 {
		t.Errorf("%d helpers after refused re-pairs, want 1", len(l))
	}
	if _, err := s.Auth("HOPS-Helper " + id + "." + secret2); err != nil {
		t.Errorf("a refused re-pair changed the secret: %v", err)
	}

	// Removed from HOPS: its old id pairs as a new computer.
	if err := s.Remove(id); err != nil {
		t.Fatal(err)
	}
	h.Proof = RepairProof(hashOf(secret2), code3)
	id4, _, err := s.Redeem(code3, h, t0)
	if err != nil || id4 == id {
		t.Errorf("re-pair of a removed computer = %q %v", id4, err)
	}
}

func TestRenameListHelloActions(t *testing.T) {
	s := NewStore(testDB(t))
	code, _, _ := s.MintCode(t0)
	id, _, _ := s.Redeem(code, pgdev(), t0)
	if err := s.Rename(id, "  "); !errors.Is(err, ErrBadName) {
		t.Errorf("blank name: %v", err)
	}
	if err := s.Rename("nope", "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown id: %v", err)
	}
	h := pgdev()
	h.Link = 1
	if err := s.SaveHello(id, h, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if raw, at, err := s.Actions(id); raw != nil || at != nil || err != nil {
		t.Errorf("no listing yet: %s %v %v", raw, at, err)
	}
	if err := s.SaveActions(id, Listing(`{"actions":[]}`), t0.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	raw, at, err := s.Actions(id)
	if err != nil || string(raw) != `{"actions":[]}` || at == nil || !at.Equal(t0.Add(2*time.Minute)) {
		t.Errorf("Actions = %s %v %v", raw, at, err)
	}
	l, err := s.List()
	if err != nil || len(l) != 1 || l[0].Link != 1 || l[0].LastSeen == nil || !l[0].LastSeen.Equal(t0.Add(time.Minute)) {
		t.Errorf("List = %+v %v", l, err)
	}
}

// Two redeems of one code at once: exactly one wins.
func TestPairCodeConcurrentRedeem(t *testing.T) {
	s := NewStore(testDB(t))
	code, _, _ := s.MintCode(t0)
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		go func() { _, _, err := s.Redeem(code, pgdev(), t0); errs <- err }()
	}
	won := 0
	for i := 0; i < 8; i++ {
		if err := <-errs; err == nil {
			won++
		} else if !errors.Is(err, ErrCodeInvalid) {
			t.Errorf("redeem: %v", err)
		}
	}
	if won != 1 {
		t.Errorf("%d redeems won, want 1", won)
	}
}

// CodeCheck tells "not valid" from "couldn't check" (a database failure is
// an error, never a refused code).
func TestCodeCheckSaysWhenItCouldNotCheck(t *testing.T) {
	db := testDB(t)
	s := NewStore(db)
	code, _, err := s.MintCode(t0)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := s.CodeCheck(code, t0); !ok || err != nil {
		t.Fatalf("fresh code: %v %v", ok, err)
	}
	if ok, err := s.CodeCheck("nope", t0); ok || err != nil {
		t.Fatalf("unknown code: %v %v", ok, err)
	}
	if ok, err := s.CodeCheck(code, t0.Add(CodeLife)); ok || err != nil {
		t.Fatalf("expired code: %v %v", ok, err)
	}
	if _, err := db.Exec(`DROP TABLE helper_codes`); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.CodeCheck(code, t0); ok || err == nil {
		t.Fatalf("broken database: %v %v, want an error", ok, err)
	}
	if s.CodeValid(code, t0) {
		t.Fatal("CodeValid with a broken database")
	}
}

// The same vector as the helper's link.TestRepairProofVector: HMAC-SHA256
// keyed by SHA-256("s3cret") over "hops-helper-repair-v1 K7Q1-ABCD".
func TestRepairProofVector(t *testing.T) {
	if got := RepairProof(hashOf("s3cret"), "K7Q1-ABCD"); got != "2044f05166280457c8b3812166f75777e793da0d721e7cb1a8edb0e7487bf7a8" {
		t.Errorf("RepairProof = %s", got)
	}
}
