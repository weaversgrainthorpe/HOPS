// Package helpers is HOPS's side of the HOPS helper: the wire's shapes, the
// pairing's codes, secrets and Move keys, the computers' live links
// (Registry) and the script runs HOPS brokers to them by tile (Runs, in
// memory only). The paired computers themselves are kept in the tables
// (store/helpers.go, since phase 3.8 a2); Runs reads them through Computers.
//
// A helper pairs once with a one-time code an admin minted and gets a
// per-helper secret; HOPS keeps only the secret's SHA-256 hash, and the
// public half of the helper's Move key (MoveKey). Every other helper call
// carries "Authorization: HOPS-Helper <id>.<secret>". Codes and secrets are
// never logged.
package helpers

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/weaversgrainthorpe/HOPS/internal/hopstime"
)

// Schema is the helpers tables (database.go creates them; tests use it too).
var Schema = []string{
	`CREATE TABLE IF NOT EXISTS helpers (
		id           TEXT PRIMARY KEY,
		name         TEXT NOT NULL,
		secret_hash  BLOB NOT NULL,
		account      TEXT NOT NULL DEFAULT '',
		os           TEXT NOT NULL DEFAULT '',
		arch         TEXT NOT NULL DEFAULT '',
		version      TEXT NOT NULL DEFAULT '',
		folder       TEXT NOT NULL DEFAULT '',
		link         INTEGER NOT NULL DEFAULT 0,
		last_seen    DATETIME,
		actions_json TEXT,
		actions_at   DATETIME,
		created_at   DATETIME NOT NULL,
		paired_at    DATETIME
	)`,
	`CREATE TABLE IF NOT EXISTS helper_codes (
		hash       BLOB PRIMARY KEY,
		expires_at DATETIME NOT NULL,
		used       INTEGER NOT NULL DEFAULT 0
	)`,
	// The public half of each helper's Move key (MoveKey): all HOPS needs
	// to check a Move, and nothing a copy of the database could sign with.
	`CREATE TABLE IF NOT EXISTS helper_move_keys (
		helper_id  TEXT PRIMARY KEY REFERENCES helpers(id) ON DELETE CASCADE,
		public_key BLOB NOT NULL
	)`,
}

// ProtocolVersion is the link protocol this HOPS speaks (hello.link).
const ProtocolVersion = 1

// CodeLife is how long a pairing code works.
const CodeLife = time.Hour

const (
	authScheme = "HOPS-Helper "
	// codeAlphabet is Crockford's base32: no I, L, O or U to misread.
	codeAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	codeChars    = 16 // 80 bits
)

// ErrNotFound: no computer has that id.
var ErrNotFound = errors.New("no such helper")

// Computer is a paired computer as Runs needs it: its name, and the link protocol it said at its last hello (0
// before any).
type Computer struct {
	ID       string
	Name     string
	Protocol int
}

// Computers is where Runs reads the paired computers (the tables, store/helpers.go). Computer is ErrNotFound when
// none has the id; any other error is a failed read, never "not found".
type Computers interface {
	Computer(id string) (Computer, error)
	Computers() ([]Computer, error)
}

// Hello is what a helper says about itself: when pairing and after every
// connect.
type Hello struct {
	Name    string   `json:"name,omitempty"` // pairing only
	Version string   `json:"version"`
	OS      string   `json:"os"`
	Arch    string   `json:"arch"`
	Account string   `json:"account"`
	Folder  string   `json:"folder"`
	Link    int      `json:"link"`
	Runs    []string `json:"runs"` // hello only: runs whose end HOPS hasn't acknowledged
	// HelperID and MoveProof: pairing only, the helper's current pairing
	// (ruling F: re-pair keeps identity; ruling I: proven, never sent).
	// MoveProof is the code signed with the helper's Move key (MoveKey,
	// VerifyMoveProof).
	HelperID  string `json:"helperId,omitempty"`
	MoveProof string `json:"moveProof,omitempty"`
}

// Store is what is left of the old copy's helpers table: the last scripts list each computer sent (SaveActions,
// Actions), until phase 3.8 a4 asks for it live and never stores it.
type Store struct {
	db *sql.DB
}

// NewStore returns a store on db (whose tables database.go made).
func NewStore(db *sql.DB) *Store { return &Store{db: db} }

// HashOf is the SHA-256 of s: how a pairing code and a helper's secret are stored (never in clear).
func HashOf(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}

// CanonCode is a code as stored: upper case, without spaces or dashes, so a
// code typed in lower case or with its dashes moved still works.
func CanonCode(code string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(code) {
		if r == '-' || r == ' ' || r == '\t' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func randomBytes(n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return nil, fmt.Errorf("the random source failed: %w", err)
	}
	return b, nil
}

// NewID is a new helper or request id: 16 random bytes in hex.
func NewID() (string, error) {
	b, err := randomBytes(16)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// NewSecret is a new helper secret: 32 random bytes, base64url without padding.
func NewSecret() (string, error) {
	b, err := randomBytes(32)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// dbTime is a moment as this store writes it: fixed width (hopstime.StampFixed), because pairing codes'
// expiry is compared as text in SQL (expires_at > ?), and fixed width makes text order time order.
func dbTime(t time.Time) string { return hopstime.StampFixed(t) }

// parseTime reads a stored moment in any form HOPS has written, through the one reader.
func parseTime(s sql.NullString) *time.Time {
	if !s.Valid || s.String == "" {
		return nil
	}
	if t, ok := hopstime.Parse(s.String); ok {
		return &t
	}
	return nil
}

// NewPairingCode is a new pairing code: 16 characters of Crockford's base32 (80 bits), in groups of four
// joined by dashes. Store it as HashOf(CanonCode(code)).
func NewPairingCode() (string, error) {
	b, err := randomBytes(codeChars)
	if err != nil {
		return "", err
	}
	var raw strings.Builder
	for i, x := range b {
		if i > 0 && i%4 == 0 {
			raw.WriteByte('-')
		}
		raw.WriteByte(codeAlphabet[int(x)%len(codeAlphabet)]) // 256 % 32 == 0: no bias
	}
	return raw.String(), nil
}

// MoveKey is a helper's Move key: an Ed25519 key whose seed is
// HMAC-SHA256 keyed by the helper's secret over "hops-helper-move-key-v2".
// The helper derives it from its secret to sign a Move (link.MoveProof);
// HOPS derives it only to keep its public half (helper_move_keys), at
// pairing and on the helper's first connect after HOPS was updated. So
// what HOPS stores (the secret's hash and this public key) can check a
// Move but can never make one. The helper's link.MoveKey pins the same
// derivation (TestMoveKeyVector, both sides).
func MoveKey(secret string) ed25519.PrivateKey {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("hops-helper-move-key-v2")) // #nosec G104 -- hash.Hash.Write never returns an error
	return ed25519.NewKeyFromSeed(mac.Sum(nil))
}

// moveMessage is what a Move proof signs: bound to the code as sent, so a
// proof seen once can't be used with another code.
func moveMessage(code string) []byte { return []byte("hops-helper-move-v2 " + code) }

// VerifyMoveProof reports whether proofHex (the hex Ed25519 signature, 128
// characters) is pub's signature of "hops-helper-move-v2 " + code.
func VerifyMoveProof(pub ed25519.PublicKey, code, proofHex string) bool {
	if len(pub) != ed25519.PublicKeySize || len(proofHex) != 2*ed25519.SignatureSize {
		return false
	}
	sig, err := hex.DecodeString(proofHex)
	if err != nil {
		return false
	}
	return ed25519.Verify(pub, moveMessage(code), sig)
}

// MovePublic is the public half of the Move key made from secret (MoveKey): all HOPS keeps of it.
func MovePublic(secret string) []byte {
	return []byte(MoveKey(secret).Public().(ed25519.PublicKey))
}

// ParseAuth splits an Authorization header "HOPS-Helper <id>.<secret>".
func ParseAuth(header string) (id, secret string, ok bool) {
	if !strings.HasPrefix(header, authScheme) {
		return "", "", false
	}
	id, secret, ok = strings.Cut(strings.TrimSpace(header[len(authScheme):]), ".")
	return id, secret, ok && id != "" && secret != ""
}

func (s *Store) affectOne(q string, args ...any) error {
	res, err := s.db.Exec(q, args...)
	if err != nil {
		return fmt.Errorf("updating helper: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SaveActions keeps a helper's latest actions listing.
func (s *Store) SaveActions(id string, listing json.RawMessage, now time.Time) error {
	return s.affectOne(`UPDATE helpers SET actions_json = ?, actions_at = ? WHERE id = ?`, string(listing), dbTime(now), id)
}

// Actions returns the last actions listing HOPS saw (nil if none) and when.
func (s *Store) Actions(id string) (json.RawMessage, *time.Time, error) {
	var raw, at sql.NullString
	err := s.db.QueryRow(`SELECT actions_json, actions_at FROM helpers WHERE id = ?`, id).Scan(&raw, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, fmt.Errorf("reading helper actions: %w", err)
	}
	if !raw.Valid || raw.String == "" {
		return nil, nil, nil
	}
	return json.RawMessage(raw.String), parseTime(at), nil
}
