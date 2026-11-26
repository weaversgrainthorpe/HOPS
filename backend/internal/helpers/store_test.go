package helpers

import (
	"bytes"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log/slog"
	"strings"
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
	// Checked twice: the second check proves the first one didn't use the code.
	if first, second := s.CodeValid(code, t0), s.CodeValid(code, t0); !first || !second {
		t.Fatalf("a fresh code: first check %v, second %v; want both valid (checking must not use it)", first, second)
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

// moveProof is what the helper's link.MoveProof sends.
func moveProof(secret, code string) string {
	return hex.EncodeToString(ed25519.Sign(MoveKey(secret), []byte("hops-helper-move-v2 "+code)))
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
	h.Version, h.Folder, h.HelperID, h.MoveProof = "3.2.1", "/srv/actions", id, moveProof(secret, code2)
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
		"old secret": moveProof(secret, code3),
		"other code": moveProof(secret2, code2),
		"guess":      "00",
		"none":       "",
	} {
		h.MoveProof = proof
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
	h.MoveProof = moveProof(secret2, code3)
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

// storedMoveKey returns the stored Move public key of id, or nil.
func storedMoveKey(t *testing.T, s *Store, id string) []byte {
	t.Helper()
	var pub []byte
	err := s.db.QueryRow(`SELECT public_key FROM helper_move_keys WHERE helper_id = ?`, id).Scan(&pub)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return pub
}

func pubOf(secret string) []byte { return []byte(MoveKey(secret).Public().(ed25519.PublicKey)) }

// L4 (pentest dynamic.md §5): someone holding a copy of HOPS's database
// (the secret's hash) made the old v1 proof, HMAC keyed by that hash. It is
// refused now, and the code stays unused.
func TestMoveWithDBHashRefused(t *testing.T) {
	s := NewStore(testDB(t))
	code, _, _ := s.MintCode(t0)
	id, _, _ := s.Redeem(code, pgdev(), t0)
	var hash []byte
	if err := s.db.QueryRow(`SELECT secret_hash FROM helpers WHERE id = ?`, id).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	code2, _, _ := s.MintCode(t0)
	mac := hmac.New(sha256.New, hash)
	mac.Write([]byte("hops-helper-repair-v1 " + code2))
	h := pgdev()
	h.HelperID, h.MoveProof = id, hex.EncodeToString(mac.Sum(nil))
	if _, _, err := s.Redeem(code2, h, t0); !errors.Is(err, ErrProofInvalid) {
		t.Fatalf("v1 proof from the database hash: %v, want ErrProofInvalid", err)
	}
	if ok, err := s.CodeCheck(code2, t0); !ok || err != nil {
		t.Errorf("the refused Move used the code: %v %v", ok, err)
	}
}

func TestMoveWithProofSucceedsAndRotatesKey(t *testing.T) {
	s := NewStore(testDB(t))
	code, _, _ := s.MintCode(t0)
	id, oldSecret, _ := s.Redeem(code, pgdev(), t0)
	if !bytes.Equal(storedMoveKey(t, s, id), pubOf(oldSecret)) {
		t.Fatal("a new pairing didn't store its Move key")
	}
	code2, _, _ := s.MintCode(t0)
	h := pgdev()
	h.HelperID, h.MoveProof = id, moveProof(oldSecret, code2)
	id2, newSecret, err := s.Redeem(code2, h, t0)
	if err != nil || id2 != id || newSecret == oldSecret {
		t.Fatalf("Move = %q %v", id2, err)
	}
	if !bytes.Equal(storedMoveKey(t, s, id), pubOf(newSecret)) {
		t.Error("the Move didn't store the new secret's Move key")
	}
	// The old key's proof no longer works.
	code3, _, _ := s.MintCode(t0)
	h.MoveProof = moveProof(oldSecret, code3)
	if _, _, err := s.Redeem(code3, h, t0); !errors.Is(err, ErrProofInvalid) {
		t.Errorf("old key after the Move: %v", err)
	}
}

// A helper paired before HOPS kept Move keys gets its key on its next
// good credential.
func TestMoveKeyBackfilledOnAuth(t *testing.T) {
	s := NewStore(testDB(t))
	code, _, _ := s.MintCode(t0)
	id, secret, _ := s.Redeem(code, pgdev(), t0)
	if _, err := s.db.Exec(`DELETE FROM helper_move_keys`); err != nil {
		t.Fatal(err)
	}
	s = NewStore(s.db) // a fresh process: nothing known yet
	if _, err := s.Auth("HOPS-Helper " + id + ".wrong"); !errors.Is(err, ErrHelperRemoved) {
		t.Fatalf("wrong secret: %v", err)
	}
	if storedMoveKey(t, s, id) != nil {
		t.Fatal("a wrong credential stored a Move key")
	}
	if _, err := s.Auth("HOPS-Helper " + id + "." + secret); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(storedMoveKey(t, s, id), pubOf(secret)) {
		t.Error("Auth didn't store the Move key")
	}
}

func TestMoveWithoutKeyRefusedCodeUnused(t *testing.T) {
	s := NewStore(testDB(t))
	code, _, _ := s.MintCode(t0)
	id, secret, _ := s.Redeem(code, pgdev(), t0)
	if _, err := s.db.Exec(`DELETE FROM helper_move_keys`); err != nil {
		t.Fatal(err)
	}
	code2, _, _ := s.MintCode(t0)
	h := pgdev()
	h.HelperID, h.MoveProof = id, moveProof(secret, code2)
	if _, _, err := s.Redeem(code2, h, t0); !errors.Is(err, ErrMoveKeyMissing) {
		t.Fatalf("no Move key: %v, want ErrMoveKeyMissing", err)
	}
	if ok, err := s.CodeCheck(code2, t0); !ok || err != nil {
		t.Errorf("the refused Move used the code: %v %v", ok, err)
	}
	// Its next connect stores the key (the refusal forgot it was known),
	// and the Move then works.
	if _, err := s.Auth("HOPS-Helper " + id + "." + secret); err != nil {
		t.Fatal(err)
	}
	if id2, _, err := s.Redeem(code2, h, t0); err != nil || id2 != id {
		t.Errorf("Move after the key was stored: %q %v", id2, err)
	}
}

func TestRemoveDropsMoveKey(t *testing.T) {
	s := NewStore(testDB(t))
	code, _, _ := s.MintCode(t0)
	id, _, _ := s.Redeem(code, pgdev(), t0)
	if storedMoveKey(t, s, id) == nil {
		t.Fatal("no Move key after pairing")
	}
	if err := s.Remove(id); err != nil {
		t.Fatal(err)
	}
	if storedMoveKey(t, s, id) != nil {
		t.Error("Remove left the Move key")
	}
}

// Minor 2 (review): a Move key write that keeps failing doesn't fail the
// sign-in, and is logged once a minute per helper, not on every sign-in.
func TestMoveKeyBackfillFailureWarnedOncePerMinute(t *testing.T) {
	h := &recordHandler{}
	prev := slog.Default()
	slog.SetDefault(slog.New(h))
	defer slog.SetDefault(prev)
	s := NewStore(testDB(t))
	code, _, _ := s.MintCode(t0)
	id, secret, _ := s.Redeem(code, pgdev(), t0)
	if _, err := s.db.Exec(`DROP TABLE helper_move_keys`); err != nil {
		t.Fatal(err)
	}
	s = NewStore(s.db)
	h.take()
	for i := 0; i < 5; i++ {
		if _, err := s.Auth("HOPS-Helper " + id + "." + secret); err != nil {
			t.Fatalf("sign-in %d failed: %v", i+1, err)
		}
	}
	if recs := h.take(); len(recs) != 1 {
		t.Errorf("%d Warn records, want 1: %v", len(recs), recs)
	}
}

// pairedAt is when a code was last used for the computer: set when it is
// added, moved on when it pairs again under the same id (createdAt stays),
// and read as createdAt for a row from before the column was kept.
func TestPairedAt(t *testing.T) {
	db := testDB(t)
	s := NewStore(db)
	t0 := time.Date(2026, 11, 13, 9, 0, 0, 0, time.UTC)
	code, _, err := s.MintCode(t0)
	if err != nil {
		t.Fatal(err)
	}
	id, secret, err := s.Redeem(code, pgdev(), t0)
	if err != nil {
		t.Fatal(err)
	}
	hs, err := s.List()
	if err != nil || len(hs) != 1 || !hs[0].PairedAt.Equal(t0) || !hs[0].CreatedAt.Equal(t0) {
		t.Fatalf("after pairing: %+v %v", hs, err)
	}
	// It pairs again an hour later (its Move key was stored when it paired).
	t1 := t0.Add(time.Hour)
	code, _, err = s.MintCode(t1)
	if err != nil {
		t.Fatal(err)
	}
	again := pgdev()
	again.HelperID, again.MoveProof = id, hex.EncodeToString(ed25519.Sign(MoveKey(secret), []byte("hops-helper-move-v2 "+code)))
	if id2, _, err := s.Redeem(code, again, t1); err != nil || id2 != id {
		t.Fatalf("pair again: %q %v", id2, err)
	}
	hs, _ = s.List()
	if !hs[0].PairedAt.Equal(t1) || !hs[0].CreatedAt.Equal(t0) {
		t.Errorf("after pairing again: created %v, paired %v", hs[0].CreatedAt, hs[0].PairedAt)
	}
	// A row without it reads as paired when it was added.
	if _, err := db.Exec(`UPDATE helpers SET paired_at = NULL`); err != nil {
		t.Fatal(err)
	}
	hs, _ = s.List()
	if !hs[0].PairedAt.Equal(t0) {
		t.Errorf("no paired_at: paired %v, want %v", hs[0].PairedAt, t0)
	}
}

// Task 170 (R3): stored helper times are read by the one reader, in every form HOPS has written.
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

// Task 170 (R5): a pairing code's expiry is compared as fixed-width text, so text order is time order
// below a second too. With RFC3339Nano ("…:57Z" vs "…:57.5Z") a code half a second past its hour read as
// still valid.
func TestPairCodeExpiryBelowASecond(t *testing.T) {
	s := NewStore(testDB(t))
	at := t0.Truncate(time.Second) // the expiry is a whole second, the check half a second later
	code, exp, err := s.MintCode(at)
	if err != nil {
		t.Fatal(err)
	}
	if s.CodeValid(code, exp.Add(500*time.Millisecond)) {
		t.Fatal("a code half a second past its hour is still valid")
	}
	code2, exp2, _ := s.MintCode(at)
	if !s.CodeValid(code2, exp2.Add(-500*time.Millisecond)) {
		t.Fatal("a code half a second before its hour is not valid")
	}
	if _, _, err := s.Redeem(code2, pgdev(), exp2.Add(500*time.Millisecond)); !errors.Is(err, ErrCodeInvalid) {
		t.Fatalf("Redeem half a second late: %v", err)
	}
}
