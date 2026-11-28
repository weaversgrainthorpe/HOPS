// Package helpers is HOPS's side of the HOPS helper: the computers paired
// with this HOPS (Store, in SQLite), their live links (Registry) and the
// script runs HOPS brokers to them by tile (Runs, in memory only).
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
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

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
	authScheme  = "HOPS-Helper "
	maxNameLen  = 64
	maxFieldLen = 1024
	// codeAlphabet is Crockford's base32: no I, L, O or U to misread.
	codeAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	codeChars    = 16 // 80 bits
)

var (
	// ErrCodeInvalid: the pairing code is unknown, used or expired (one
	// answer for all three).
	ErrCodeInvalid = errors.New("code-invalid")
	// ErrHelperRemoved: the helper's credential isn't (or is no longer) one
	// HOPS knows.
	ErrHelperRemoved = errors.New("helper-removed")
	// ErrProofInvalid: a re-pair (a Move) named a helper HOPS knows, but
	// its proof isn't signed with that helper's Move key.
	ErrProofInvalid = errors.New("repair-refused")
	// ErrMoveKeyMissing: a re-pair named a helper whose Move key HOPS
	// doesn't have yet (it hasn't connected since HOPS was updated), so
	// HOPS can't check it is the same computer. The code stays unused.
	ErrMoveKeyMissing = errors.New("move-key-missing")
	// ErrNotFound: no helper has that id.
	ErrNotFound = errors.New("no such helper")
	// ErrEstablished: RemoveUnused refused a helper that has been used
	// (it has linked or reported since it was paired).
	ErrEstablished = errors.New("established")
)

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

// Helper is one paired computer.
type Helper struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Account   string     `json:"account"`
	OS        string     `json:"os"`
	Arch      string     `json:"arch"`
	Version   string     `json:"version"`
	Folder    string     `json:"folder"`
	Link      int        `json:"link"` // 0 until its first hello
	LastSeen  *time.Time `json:"lastSeen"`
	ActionsAt *time.Time `json:"actionsAt"`
	CreatedAt time.Time  `json:"createdAt"`
	// PairedAt is when a pairing code was last used for it: when it was
	// added, and again whenever it pairs again under the same id (a new
	// install line run on a computer already listed, or a Move). The Add a
	// computer page tells by it that its code was used.
	PairedAt time.Time `json:"pairedAt"`
}

// Store keeps paired helpers and pairing codes in SQLite.
type Store struct {
	db *sql.DB
	// moveKeyKnown: helper ids whose Move key row this process has seen to
	// (Auth adds a missing one once, then skips the write).
	moveKeyKnown sync.Map
	// moveKeyWarned: helper id → when a failed Move key write was last
	// logged (once a minute per helper, however often it signs in).
	moveKeyWarned sync.Map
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

// MintCode makes a new single-use pairing code, valid for CodeLife. Only
// its hash is stored. Codes past their hour are cleared out here.
func (s *Store) MintCode(now time.Time) (code string, exp time.Time, err error) {
	code, err = NewPairingCode()
	if err != nil {
		return "", time.Time{}, err
	}
	exp = now.Add(CodeLife)
	if _, err := s.db.Exec(`DELETE FROM helper_codes WHERE expires_at <= ?`, dbTime(now)); err != nil {
		return "", time.Time{}, fmt.Errorf("clearing old pairing codes: %w", err)
	}
	if _, err := s.db.Exec(`INSERT INTO helper_codes (hash, expires_at, used) VALUES (?, ?, 0)`,
		HashOf(CanonCode(code)), dbTime(exp)); err != nil {
		return "", time.Time{}, fmt.Errorf("storing the pairing code: %w", err)
	}
	return code, exp, nil
}

// CodeValid reports whether code is unused and unexpired, without using it.
// A failed check reads as not valid, so only tests use it; the install
// script and the download check a code with CodeCheck, which tells the two
// apart.
func (s *Store) CodeValid(code string, now time.Time) bool {
	ok, err := s.CodeCheck(code, now)
	return err == nil && ok
}

// CodeCheck is CodeValid with the database's own failure returned as an
// error, never as "not valid".
func (s *Store) CodeCheck(code string, now time.Time) (bool, error) {
	c := CanonCode(code)
	if c == "" {
		return false, nil
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM helper_codes WHERE hash = ? AND used = 0 AND expires_at > ?`,
		HashOf(c), dbTime(now)).Scan(&n); err != nil {
		return false, fmt.Errorf("checking the pairing code: %w", err)
	}
	return n == 1, nil
}

// clean trims a helper-sent text and caps its length.
func clean(s string, max int) string {
	s = strings.TrimSpace(strings.ToValidUTF8(s, "�"))
	if utf8.RuneCountInString(s) > max {
		s = string([]rune(s)[:max])
	}
	return s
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

const putMoveKey = `INSERT OR REPLACE INTO helper_move_keys (helper_id, public_key) VALUES (?, ?)`

// MovePublic is the public half of the Move key made from secret (MoveKey): all HOPS keeps of it.
func MovePublic(secret string) []byte {
	return []byte(MoveKey(secret).Public().(ed25519.PublicKey))
}

// Redeem uses a pairing code: a new helper, or, when h names a helper HOPS
// knows and proves it is that computer (h.MoveProof, signed with its Move
// key, checked against the public key HOPS keeps), that same helper with a
// new secret and h's details (its name is kept: the admin may have renamed
// it). That is also how a computer moves to HOPS's new address: the
// helper, and so its tiles, stay. A known id with a wrong or missing proof
// is ErrProofInvalid; a known id whose Move key HOPS doesn't have yet is
// ErrMoveKeyMissing; in both the code is NOT used (nothing is written). An
// id HOPS doesn't know (the computer was removed) pairs as a new helper.
// Any unknown, used or expired code is ErrCodeInvalid. Every pairing
// stores the new secret's Move public key in the same transaction.
func (s *Store) Redeem(code string, h Hello, now time.Time) (id, secret string, err error) {
	c := CanonCode(code)
	if c == "" {
		return "", "", ErrCodeInvalid
	}
	secret, err = NewSecret()
	if err != nil {
		return "", "", err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return "", "", fmt.Errorf("pairing: %w", err)
	}
	defer tx.Rollback() // #nosec G104 -- no-op after Commit
	res, err := tx.Exec(`UPDATE helper_codes SET used = 1 WHERE hash = ? AND used = 0 AND expires_at > ?`,
		HashOf(c), dbTime(now))
	if err != nil {
		return "", "", fmt.Errorf("pairing: using the code: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return "", "", ErrCodeInvalid
	}

	fields := []any{clean(h.Account, maxFieldLen), clean(h.OS, 32), clean(h.Arch, 32), clean(h.Version, 64), clean(h.Folder, maxFieldLen)}
	if h.HelperID != "" {
		var known int
		err := tx.QueryRow(`SELECT COUNT(*) FROM helpers WHERE id = ?`, h.HelperID).Scan(&known)
		if err != nil {
			return "", "", fmt.Errorf("pairing again: %w", err)
		}
		if known == 1 {
			var pub []byte
			err := tx.QueryRow(`SELECT public_key FROM helper_move_keys WHERE helper_id = ?`, h.HelperID).Scan(&pub)
			switch {
			case errors.Is(err, sql.ErrNoRows):
				// Its next connect adds the key (Auth); let it try again.
				s.moveKeyKnown.Delete(h.HelperID)
				return "", "", ErrMoveKeyMissing // rolled back: the code stays unused
			case err != nil:
				return "", "", fmt.Errorf("pairing again: reading its Move key: %w", err)
			}
			if !VerifyMoveProof(ed25519.PublicKey(pub), code, h.MoveProof) {
				return "", "", ErrProofInvalid // rolled back: the code stays unused
			}
			args := append([]any{HashOf(secret)}, fields...)
			args = append(args, dbTime(now), dbTime(now), h.HelperID)
			if _, err := tx.Exec(`UPDATE helpers SET secret_hash = ?, account = ?, os = ?, arch = ?, version = ?, folder = ?, last_seen = ?, paired_at = ? WHERE id = ?`, args...); err != nil {
				return "", "", fmt.Errorf("pairing again: %w", err)
			}
			if _, err := tx.Exec(putMoveKey, h.HelperID, MovePublic(secret)); err != nil {
				return "", "", fmt.Errorf("pairing again: storing its Move key: %w", err)
			}
			if err := tx.Commit(); err != nil {
				return "", "", fmt.Errorf("pairing again: %w", err)
			}
			s.moveKeyKnown.Store(h.HelperID, true)
			return h.HelperID, secret, nil
		}
		// Removed from HOPS: it pairs as a new computer below.
	}

	id, err = NewID()
	if err != nil {
		return "", "", err
	}
	name := clean(h.Name, maxNameLen)
	if name == "" {
		name = "Computer"
	}
	args := append([]any{id, name, HashOf(secret)}, fields...)
	args = append(args, dbTime(now), dbTime(now), dbTime(now))
	if _, err := tx.Exec(`INSERT INTO helpers (id, name, secret_hash, account, os, arch, version, folder, last_seen, created_at, paired_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, args...); err != nil {
		return "", "", fmt.Errorf("pairing: storing the helper: %w", err)
	}
	if _, err := tx.Exec(putMoveKey, id, MovePublic(secret)); err != nil {
		return "", "", fmt.Errorf("pairing: storing its Move key: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", "", fmt.Errorf("pairing: %w", err)
	}
	s.moveKeyKnown.Store(id, true)
	return id, secret, nil
}

// ParseAuth splits an Authorization header "HOPS-Helper <id>.<secret>".
func ParseAuth(header string) (id, secret string, ok bool) {
	if !strings.HasPrefix(header, authScheme) {
		return "", "", false
	}
	id, secret, ok = strings.Cut(strings.TrimSpace(header[len(authScheme):]), ".")
	return id, secret, ok && id != "" && secret != ""
}

const helperCols = `id, name, account, os, arch, version, folder, link, last_seen, actions_at, created_at, paired_at`

type scanner interface{ Scan(...any) error }

// scanHelper reads helperCols, after any extra leading columns.
func scanHelper(row scanner, extra ...any) (Helper, error) {
	var h Helper
	var seen, actionsAt, created, paired sql.NullString
	dest := append(extra, &h.ID, &h.Name, &h.Account, &h.OS, &h.Arch, &h.Version, &h.Folder, &h.Link, &seen, &actionsAt, &created, &paired)
	if err := row.Scan(dest...); err != nil {
		return Helper{}, err
	}
	h.LastSeen, h.ActionsAt = parseTime(seen), parseTime(actionsAt)
	if c := parseTime(created); c != nil {
		h.CreatedAt = *c
	}
	// A row from before paired_at was kept was last paired when it was added.
	h.PairedAt = h.CreatedAt
	if p := parseTime(paired); p != nil {
		h.PairedAt = *p
	}
	return h, nil
}

type queryRower interface {
	QueryRow(string, ...any) *sql.Row
}

func authTx(q queryRower, id, secret string) (Helper, error) {
	var hash []byte
	h, err := scanHelper(q.QueryRow(`SELECT secret_hash, `+helperCols+` FROM helpers WHERE id = ?`, id), &hash)
	if errors.Is(err, sql.ErrNoRows) {
		subtle.ConstantTimeCompare(HashOf(secret), HashOf("")) // the same work as for a known id
		return Helper{}, ErrHelperRemoved
	}
	if err != nil {
		return Helper{}, fmt.Errorf("checking a helper's credential: %w", err)
	}
	if subtle.ConstantTimeCompare(hash, HashOf(secret)) != 1 {
		return Helper{}, ErrHelperRemoved
	}
	return h, nil
}

// Auth checks an Authorization header. A missing, malformed, unknown or
// removed credential is ErrHelperRemoved; a database failure is another
// error (never mistaken for a removal). A helper paired before HOPS kept
// Move keys gets its Move public key stored here, on its first good
// credential (once per process); if that write fails it is logged and the
// credential still works: a Move then says plainly what to do
// (ErrMoveKeyMissing).
func (s *Store) Auth(header string) (Helper, error) {
	id, secret, ok := ParseAuth(header)
	if !ok {
		return Helper{}, ErrHelperRemoved
	}
	h, err := authTx(s.db, id, secret)
	if err != nil {
		return h, err
	}
	if _, known := s.moveKeyKnown.Load(id); !known {
		if _, err := s.db.Exec(`INSERT OR IGNORE INTO helper_move_keys (helper_id, public_key) VALUES (?, ?)`, id, MovePublic(secret)); err != nil {
			now := time.Now()
			if last, ok := s.moveKeyWarned.Load(id); ok && now.Sub(last.(time.Time)) < time.Minute {
				return h, nil
			}
			s.moveKeyWarned.Store(id, now)
			slog.Warn("couldn't store a helper's Move key; moving that computer to a new HOPS address will be refused until it is stored",
				"component", "helpers", "helper", id, "error", err)
		} else {
			s.moveKeyKnown.Store(id, true)
			s.moveKeyWarned.Delete(id)
		}
	}
	return h, nil
}

// Get returns one helper.
func (s *Store) Get(id string) (Helper, error) {
	h, err := scanHelper(s.db.QueryRow(`SELECT `+helperCols+` FROM helpers WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Helper{}, ErrNotFound
	}
	if err != nil {
		return Helper{}, fmt.Errorf("reading helper: %w", err)
	}
	return h, nil
}

// List returns every helper, by name.
func (s *Store) List() ([]Helper, error) {
	rows, err := s.db.Query(`SELECT ` + helperCols + ` FROM helpers ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, fmt.Errorf("listing helpers: %w", err)
	}
	defer rows.Close()
	out := []Helper{}
	for rows.Next() {
		h, err := scanHelper(rows)
		if err != nil {
			return nil, fmt.Errorf("listing helpers: %w", err)
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing helpers: %w", err)
	}
	return out, nil
}

// ErrBadName: a name that is empty or too long.
var ErrBadName = fmt.Errorf("a computer's name is 1 to %d characters", maxNameLen)

// Rename sets a helper's name.
func (s *Store) Rename(id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxNameLen || !utf8.ValidString(name) {
		return ErrBadName
	}
	return s.affectOne(`UPDATE helpers SET name = ? WHERE id = ?`, name, id)
}

// Remove forgets a helper: its credential stops working at once.
// Its Move key goes with it (ON DELETE CASCADE).
func (s *Store) Remove(id string) error {
	s.moveKeyKnown.Delete(id)
	return s.affectOne(`DELETE FROM helpers WHERE id = ?`, id)
}

// RemoveUnused removes a helper only while it is unused: it has never
// opened its link (which records last_seen, so last_seen is still its
// pairing time), never said hello (link 0) and never listed its actions.
// That is a helper whose first install failed; any other is
// ErrEstablished and is kept (only an admin's Remove takes it out).
func (s *Store) RemoveUnused(id string) error {
	res, err := s.db.Exec(`DELETE FROM helpers WHERE id = ? AND link = 0 AND actions_at IS NULL AND last_seen = created_at`, id)
	if err != nil {
		return fmt.Errorf("removing helper: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 1 {
		s.moveKeyKnown.Delete(id)
		return nil
	}
	if _, err := s.Get(id); err != nil {
		return err // ErrNotFound, or the read failed
	}
	return ErrEstablished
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

// SaveHello records a helper's hello.
func (s *Store) SaveHello(id string, h Hello, now time.Time) error {
	return s.affectOne(`UPDATE helpers SET account = ?, os = ?, arch = ?, version = ?, folder = ?, link = ?, last_seen = ? WHERE id = ?`,
		clean(h.Account, maxFieldLen), clean(h.OS, 32), clean(h.Arch, 32), clean(h.Version, 64), clean(h.Folder, maxFieldLen),
		h.Link, dbTime(now), id)
}

// Seen records that a helper was connected at now.
func (s *Store) Seen(id string, now time.Time) error {
	return s.affectOne(`UPDATE helpers SET last_seen = ? WHERE id = ?`, dbTime(now), id)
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
