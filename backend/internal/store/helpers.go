package store

import (
	"context"
	"crypto/ed25519"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/weaversgrainthorpe/HOPS/internal/helpers"
)

// Paired helpers (design §2.12, §4.9; plan phase 1.8). HOPS keeps only what is HOPS's: the pairing (the
// secret's hash and the Move key's public half), when the computer was added and last paired, when HOPS last
// saw its link (owner, 2026-11-28: "Keep "last seen" (Recommended)"), and what it said at its last hello with
// when (decision 14). Its scripts folder and scripts list live only on the helper; HOPS asks for them live
// (phase 3.8). A pairing code is stored as its hash, lasts an hour and works once (used_at).
//
// Moments are whole milliseconds from HOPS's clock (the caller passes hopstime.NowMillis()). Refusals are
// *HelperRefusal (plain words apart from the detail, R4); anything else that goes wrong is a *Failure. Every
// change is one transaction: a failure partway changes nothing (a refused move leaves its code unused).
//
// Unwired: today's helpers.Store stays in use until phase 3.8, and its tables until the upgrade (phase 2.4).

// The longest of each thing HOPS keeps, in characters. A longer name or fact is shortened to it (and a fact's
// unreadable bytes replaced, one spelling: "\uFFFD"), flagged, and the flag STORED with it (name_shortened,
// os_shortened…: one field per fact), so the page says so after any restart (controller, 2026-11-28: refusing it
// would cut the computer off from HOPS; never quiet, R2). A rename clears the name's flag; a later pairing or
// hello that stores a fact sets or clears that fact's flag.
const (
	HelperNameMax    = 64
	helperOSMax      = 32
	helperArchMax    = 32
	helperVersionMax = 64
	helperAccountMax = 1024
	helperCodeMax    = 64 // a typed code longer than this can't be one (16 characters and dashes)
	helperIDMax      = 64
)

// helperCodeLife is how long a pairing code works, in milliseconds.
var helperCodeLife = helpers.CodeLife.Milliseconds()

// Why a helper change was refused; errors.Is(err, ErrHelper…) tells the caller which.
var (
	ErrHelperCode           = errors.New("the pairing code is unknown, used or expired")
	ErrHelperProof          = errors.New("the move's proof doesn't match the helper it names")
	ErrHelperMoveKeyMissing = errors.New("HOPS has no Move key for the helper the move names")
	ErrHelperHello          = errors.New("the hello doesn't say which link protocol it speaks")
	ErrHelperName           = errors.New("a computer's name is 1 to 64 characters")
	ErrHelperInUse          = errors.New("script tiles run on the helper")
	ErrHelperEstablished    = errors.New("the helper has connected or said hello, so only the admin removes it")
	ErrNoHelper             = errors.New("no helper has that id")
	ErrHelperCredential     = errors.New("the helper's credential isn't one HOPS knows")
)

// HelperRefusal is a helper change refused because of what was asked; nothing was changed. Why is one of
// the ErrHelper… values (or ErrNoHelper); Uses lists the tiles when ErrHelperInUse.
type HelperRefusal struct {
	Refused
	Why error
}

func (r *HelperRefusal) Unwrap() error { return r.Why }

func helperRefused(why error, what, detail string) *HelperRefusal {
	return &HelperRefusal{Refused: Refused{What: what, Technical: detail}, Why: why}
}

// HelperFacts is what a helper says about its computer: at pairing, and at each hello. Empty = not said.
type HelperFacts struct {
	OS      string
	Arch    string
	Version string
	Account string
}

// HelperHelloFacts is a hello: the link protocol it speaks, and its facts.
type HelperHelloFacts struct {
	Protocol int
	HelperFacts
}

// HelperPairing is what a computer sends to pair. HelperID and MoveProof are set when it is already paired
// (a new install line on it, or a move to HOPS's new address): MoveProof is the code signed with its Move key.
type HelperPairing struct {
	Name      string
	HelperID  string
	MoveProof string
	Facts     HelperFacts
	shortened ShortenedFacts // which Facts were changed to keep them (set by PairHelper)
}

// PairedHelper is a pairing's result. Again: the same computer paired again (its id kept, a new secret).
// NameShortened and FactsShortened: what this pairing changed to keep it (also stored on the helper); a pairing
// again after a hello stores no facts, so it flags none.
type PairedHelper struct {
	ID             string
	Secret         string
	Again          bool
	NameShortened  bool
	FactsShortened ShortenedFacts
}

// ShortenedFacts says, fact by fact, which one HOPS changed to keep it (too long, or unreadable bytes replaced).
type ShortenedFacts struct {
	OS, Arch, Version, Account bool
}

// HelloKept is a hello HOPS took: which of its facts were changed to keep them (also stored on the helper).
type HelloKept struct {
	FactsShortened ShortenedFacts
}

// Helper is one paired computer. LastSeenAt 0: it has never connected. LastHelloAt 0 (and Protocol 0): it has
// never said hello. Facts are from its last hello, or, before any hello, from its pairing; FactsAt is when
// that was.
type Helper struct {
	ID   string
	Name string
	// NameShortened: HOPS changed the name the computer sent to keep it, and it hasn't been renamed since.
	NameShortened bool
	AddedAt       int64
	PairedAt      int64
	LastSeenAt    int64
	LastHelloAt   int64
	Protocol      int
	Facts         HelperFacts
	FactsAt       int64
	// FactsShortened: which of Facts HOPS changed to keep it.
	FactsShortened ShortenedFacts
}

// The code maker, the code's stored form, the secret and the ids are the helpers package's (one way, shared
// with today's helpers.Store until phase 3.12 removes it).
var (
	hashOf    = helpers.HashOf
	canonCode = helpers.CanonCode
)

// MintHelperCode makes a new single-use pairing code, valid for an hour from now. Only its hash is stored.
// Codes past their hour (used or not) are cleared here, so the table holds at most an hour's codes.
func MintHelperCode(ctx context.Context, db *sql.DB, now int64) (code string, expiresAt int64, err error) {
	code, err = helpers.NewPairingCode()
	if err != nil {
		return "", 0, failure(codeMintFailed, "making the code", err)
	}
	expiresAt = now + helperCodeLife
	err = inTxAs(ctx, db, codeMintFailed, func(q querier) error {
		if _, err := q.ExecContext(ctx, `DELETE FROM helper_codes WHERE expires_at <= ?`, now); err != nil {
			return failure(codeMintFailed, "clearing old pairing codes", err)
		}
		if _, err := q.ExecContext(ctx, `INSERT INTO helper_codes (hash, expires_at) VALUES (?, ?)`,
			hashOf(canonCode(code)), expiresAt); err != nil {
			return failure(codeMintFailed, "storing the pairing code", err)
		}
		return nil
	})
	if err != nil {
		return "", 0, err
	}
	return code, expiresAt, nil
}

// CheckHelperCode reports whether code is unused and unexpired, without using it. A failed read is an
// error, never "not valid".
func CheckHelperCode(ctx context.Context, db *sql.DB, code string, now int64) (bool, error) {
	c := canonCode(code)
	if c == "" || len(c) > helperCodeMax {
		return false, nil
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM helper_codes WHERE hash = ? AND used_at IS NULL AND expires_at > ?`,
		hashOf(c), now).Scan(&n); err != nil {
		return false, failure(codeCheckFailed, "checking the pairing code", err)
	}
	return n == 1, nil
}

// replacement is the one spelling of what replaces unreadable bytes in a name or a fact.
const replacement = "\uFFFD"

// keepText is v as HOPS keeps it: trimmed, its unreadable bytes replaced, shortened to max characters; changed
// says it differs from the trimmed v.
func keepText(v string, max int) (kept string, changed bool) {
	v = strings.TrimSpace(v)
	kept = strings.ToValidUTF8(v, replacement)
	if r := []rune(kept); len(r) > max {
		kept = strings.TrimSpace(string(r[:max]))
	}
	return kept, kept != v
}

// keepFacts is f as HOPS keeps it, and which facts that changed.
func keepFacts(f HelperFacts) (kept HelperFacts, sh ShortenedFacts) {
	kept.OS, sh.OS = keepText(f.OS, helperOSMax)
	kept.Arch, sh.Arch = keepText(f.Arch, helperArchMax)
	kept.Version, sh.Version = keepText(f.Version, helperVersionMax)
	kept.Account, sh.Account = keepText(f.Account, helperAccountMax)
	return kept, sh
}

// orNull is a fact as stored: trimmed, and empty = not said (NULL).
func orNull(s string) any {
	if s = strings.TrimSpace(s); s != "" {
		return s
	}
	return nil
}

func bit(b bool) int {
	if b {
		return 1
	}
	return 0
}

// factsSet is the SET list factArgs fills: the facts and their flags.
const factsSet = `hello_os = ?, hello_arch = ?, hello_version = ?, hello_account = ?,
  os_shortened = ?, arch_shortened = ?, version_shortened = ?, account_shortened = ?`

func factArgs(f HelperFacts, sh ShortenedFacts) []any {
	return []any{orNull(f.OS), orNull(f.Arch), orNull(f.Version), orNull(f.Account),
		bit(sh.OS), bit(sh.Arch), bit(sh.Version), bit(sh.Account)}
}

// pairingName is the name a new computer is listed by: kept as keepText keeps it (any change flagged), or
// "Computer" when it sent none.
func pairingName(name string) (string, bool) {
	kept, changed := keepText(name, HelperNameMax)
	if kept == "" {
		return "Computer", false
	}
	return kept, changed
}

// PairHelper uses a pairing code: a new helper, or, when in names a helper HOPS knows and proves it is that
// computer (MoveProof, checked against the Move key's public half HOPS keeps), that same helper with a new
// secret (its name, when it was added, and its last hello are kept; paired_at moves on). A known id with a
// wrong or missing proof, or whose Move key HOPS doesn't have, is refused and the code stays unused. An id
// HOPS doesn't know (the computer was removed) pairs as a new helper. An unknown, used or expired code is
// one refusal (ErrHelperCode).
func PairHelper(ctx context.Context, db *sql.DB, code string, in HelperPairing, now int64) (*PairedHelper, error) {
	return pairHelper(ctx, db, code, in, now, nil)
}

// pairHelper is PairHelper; wrap (tests only) wraps the transaction to fail a chosen write.
func pairHelper(ctx context.Context, db *sql.DB, code string, in HelperPairing, now int64, wrap func(querier) querier) (*PairedHelper, error) {
	c := canonCode(code)
	if c == "" || len(c) > helperCodeMax {
		return nil, helperRefused(ErrHelperCode, codeRefusedWords, "empty or too long")
	}
	facts, shortened := keepFacts(in.Facts)
	in.Facts = facts
	in.shortened = shortened
	secret, err := helpers.NewSecret()
	if err != nil {
		return nil, failure(pairFailed, "making the secret", err)
	}
	movePub := helpers.MovePublic(secret)
	out := &PairedHelper{Secret: secret}
	err = inTxAs(ctx, db, pairFailed, func(q querier) error {
		if wrap != nil {
			q = wrap(q)
		}
		res, err := q.ExecContext(ctx, `UPDATE helper_codes SET used_at = ? WHERE hash = ? AND used_at IS NULL AND expires_at > ?`,
			now, hashOf(c), now)
		if err != nil {
			return failure(pairFailed, "using the code", err)
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			if err != nil {
				return failure(pairFailed, "using the code", err)
			}
			return helperRefused(ErrHelperCode, codeRefusedWords, "no unused, unexpired code with that hash")
		}
		if in.HelperID != "" && len(in.HelperID) <= helperIDMax {
			var lastHello sql.NullInt64
			err := q.QueryRowContext(ctx, `SELECT last_hello_at FROM helpers WHERE id = ?`, in.HelperID).Scan(&lastHello)
			switch {
			case err == nil:
				return pairAgain(ctx, q, code, in, lastHello.Valid, secret, movePub, now, out)
			case !errors.Is(err, sql.ErrNoRows):
				return failure(pairFailed, "reading the helper it names", err)
			}
			// Removed from HOPS: it pairs as a new computer below.
		}
		out.ID, err = helpers.NewID()
		if err != nil {
			return failure(pairFailed, "making its id", err)
		}
		name, short := pairingName(in.Name)
		out.NameShortened, out.FactsShortened = short, in.shortened
		args := append([]any{out.ID, name, hashOf(secret), now, now, bit(short)}, factArgs(in.Facts, in.shortened)...)
		if _, err := q.ExecContext(ctx, `INSERT INTO helpers (id, name, secret_hash, added_at, paired_at, name_shortened,
  hello_os, hello_arch, hello_version, hello_account, os_shortened, arch_shortened, version_shortened, account_shortened)
  VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, args...); err != nil {
			return failure(pairFailed, "storing the helper", err)
		}
		if _, err := q.ExecContext(ctx, `INSERT INTO helper_move_keys (helper_id, public_key) VALUES (?, ?)`, out.ID, movePub); err != nil {
			return failure(pairFailed, "storing its Move key", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// pairAgain is the same computer pairing again, inside PairHelper's transaction. Its facts are taken only
// while it has never said hello; after that its hello (seconds later) brings them, with their time.
func pairAgain(ctx context.Context, q querier, code string, in HelperPairing, saidHello bool, secret string, movePub []byte, now int64, out *PairedHelper) error {
	var pub []byte
	err := q.QueryRowContext(ctx, `SELECT public_key FROM helper_move_keys WHERE helper_id = ?`, in.HelperID).Scan(&pub)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return helperRefused(ErrHelperMoveKeyMissing, moveKeyMissingWords, "no helper_move_keys row") // rolled back: the code stays unused
	case err != nil:
		return failure(pairFailed, "reading its Move key", err)
	}
	if !helpers.VerifyMoveProof(ed25519.PublicKey(pub), code, in.MoveProof) {
		return helperRefused(ErrHelperProof, proofRefusedWords, "the proof doesn't verify") // rolled back: the code stays unused
	}
	if saidHello {
		_, err = q.ExecContext(ctx, `UPDATE helpers SET secret_hash = ?, paired_at = ? WHERE id = ?`, hashOf(secret), now, in.HelperID)
	} else {
		args := append([]any{hashOf(secret), now}, factArgs(in.Facts, in.shortened)...)
		_, err = q.ExecContext(ctx, `UPDATE helpers SET secret_hash = ?, paired_at = ?, `+factsSet+` WHERE id = ?`,
			append(args, in.HelperID)...)
		out.FactsShortened = in.shortened
	}
	if err != nil {
		return failure(pairFailed, "storing the new pairing", err)
	}
	if _, err := q.ExecContext(ctx, `UPDATE helper_move_keys SET public_key = ? WHERE helper_id = ?`, movePub, in.HelperID); err != nil {
		return failure(pairFailed, "storing its new Move key", err)
	}
	out.ID, out.Again = in.HelperID, true
	return nil
}

const helperCols = `id, name, added_at, paired_at, last_seen_at, last_hello_at, hello_protocol,
  hello_os, hello_arch, hello_version, hello_account,
  name_shortened, os_shortened, arch_shortened, version_shortened, account_shortened`

type rowScanner interface{ Scan(...any) error }

func scanHelper(row rowScanner, extra ...any) (Helper, error) {
	var h Helper
	var seen, hello, proto sql.NullInt64
	var os, arch, version, account sql.NullString
	sh := &h.FactsShortened
	dest := append(extra, &h.ID, &h.Name, &h.AddedAt, &h.PairedAt, &seen, &hello, &proto, &os, &arch, &version, &account,
		&h.NameShortened, &sh.OS, &sh.Arch, &sh.Version, &sh.Account)
	if err := row.Scan(dest...); err != nil {
		return Helper{}, err
	}
	h.LastSeenAt, h.LastHelloAt, h.Protocol = seen.Int64, hello.Int64, int(proto.Int64)
	h.Facts = HelperFacts{OS: os.String, Arch: arch.String, Version: version.String, Account: account.String}
	h.FactsAt = h.PairedAt
	if hello.Valid {
		h.FactsAt = hello.Int64
	}
	return h, nil
}

// HelperAuth checks a helper's credential (its id and secret). An unknown id or a wrong secret is
// ErrHelperCredential, with the same work done for both; a failed read is a *Failure, never mistaken for it.
func HelperAuth(ctx context.Context, db *sql.DB, id, secret string) (Helper, error) {
	return helperAuth(ctx, db, id, secret)
}

func helperAuth(ctx context.Context, q querier, id, secret string) (Helper, error) {
	var hash []byte
	h, err := scanHelper(q.QueryRowContext(ctx, `SELECT secret_hash, `+helperCols+` FROM helpers WHERE id = ?`, id), &hash)
	if errors.Is(err, sql.ErrNoRows) {
		subtle.ConstantTimeCompare(hashOf(secret), hashOf("")) // the same work as for a known id
		return Helper{}, ErrHelperCredential
	}
	if err != nil {
		return Helper{}, failure(credentialFailed, "reading the helper", err)
	}
	if secret == "" || subtle.ConstantTimeCompare(hash, hashOf(secret)) != 1 {
		return Helper{}, ErrHelperCredential
	}
	return h, nil
}

// AddHelperMoveKey stores the Move key's public half of a helper paired before HOPS kept them, on a good
// credential; a helper that has one keeps it. The check and the write are one transaction, so a computer
// removed meanwhile is ErrHelperCredential, never "tries again".
func AddHelperMoveKey(ctx context.Context, db *sql.DB, id, secret string) error {
	return inTxAs(ctx, db, moveKeyFailed, func(q querier) error {
		if _, err := helperAuth(ctx, q, id, secret); err != nil {
			return err
		}
		if _, err := q.ExecContext(ctx, `INSERT INTO helper_move_keys (helper_id, public_key) VALUES (?, ?)
  ON CONFLICT (helper_id) DO NOTHING`, id, helpers.MovePublic(secret)); err != nil {
			return failure(moveKeyFailed, "storing the Move key", err)
		}
		return nil
	})
}

// GetHelper reads one helper; ErrNoHelper (a *HelperRefusal) when none has that id.
func GetHelper(ctx context.Context, db *sql.DB, id string) (Helper, error) {
	h, err := scanHelper(db.QueryRowContext(ctx, `SELECT `+helperCols+` FROM helpers WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Helper{}, noHelper(id)
	}
	if err != nil {
		return Helper{}, failure(helpersReadFailed, "reading the helper", err)
	}
	return h, nil
}

// ListHelpers is every helper, by name (any case). None paired is an empty list, never nil.
func ListHelpers(ctx context.Context, db *sql.DB) ([]Helper, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+helperCols+` FROM helpers ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, failure(helpersReadFailed, "listing the helpers", err)
	}
	defer rows.Close()
	out := []Helper{}
	for rows.Next() {
		h, err := scanHelper(rows)
		if err != nil {
			return nil, failure(helpersReadFailed, "reading a helper", err)
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, failure(helpersReadFailed, "listing the helpers", err)
	}
	return out, nil
}

// helperName reads a helper's name inside q; ErrNoHelper when it isn't there.
func helperName(ctx context.Context, q querier, id, plain string) (string, error) {
	var name string
	err := q.QueryRowContext(ctx, `SELECT name FROM helpers WHERE id = ?`, id).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", noHelper(id)
	}
	if err != nil {
		return "", failure(plain, "reading the helper", err)
	}
	return name, nil
}

// HelperHello keeps a hello: its protocol and facts, with when, and the link is seen now. A fact HOPS can't
// keep whole is shortened and flagged (HelloKept.FactsShortened). A hello with no protocol (or one below 1)
// is refused whole, naming the computer; nothing is changed.
func HelperHello(ctx context.Context, db *sql.DB, id string, h HelperHelloFacts, now int64) (*HelloKept, error) {
	facts, shortened := keepFacts(h.HelperFacts)
	h.HelperFacts = facts
	err := inTxAs(ctx, db, helloFailed, func(q querier) error {
		name, err := helperName(ctx, q, id, helloFailed)
		if err != nil {
			return err
		}
		if h.Protocol < 1 {
			return helperRefused(ErrHelperHello, noProtocolWords(name), fmt.Sprintf("protocol %d", h.Protocol))
		}
		args := append([]any{now, now, h.Protocol}, factArgs(h.HelperFacts, shortened)...)
		if _, err := q.ExecContext(ctx, `UPDATE helpers SET last_hello_at = ?, last_seen_at = ?, hello_protocol = ?, `+
			factsSet+` WHERE id = ?`, append(args, id)...); err != nil {
			return failure(helloFailed, "storing the hello", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &HelloKept{FactsShortened: shortened}, nil
}

// HelperSeen records that a helper's link opened or closed at now.
func HelperSeen(ctx context.Context, db *sql.DB, id string, now int64) error {
	return affectHelper(ctx, db, seenFailed, `UPDATE helpers SET last_seen_at = ? WHERE id = ?`, now, id)
}

// RenameHelper sets a helper's name: 1 to 64 characters, trimmed.
func RenameHelper(ctx context.Context, db *sql.DB, id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > HelperNameMax {
		return helperRefused(ErrHelperName, nameRefusedWords, fmt.Sprintf("%d characters", utf8.RuneCountInString(name)))
	}
	return affectHelper(ctx, db, renameFailed, `UPDATE helpers SET name = ?, name_shortened = 0 WHERE id = ?`, name, id)
}

func affectHelper(ctx context.Context, db *sql.DB, plain, query string, args ...any) error {
	res, err := db.ExecContext(ctx, query, args...)
	if err != nil {
		return failure(plain, "updating the helper", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return failure(plain, "updating the helper", err)
	}
	if n == 0 {
		return noHelper(fmt.Sprint(args[len(args)-1]))
	}
	return nil
}

// RemoveHelper forgets a helper (an admin's Remove): its credential stops working at once and its Move key
// goes with it. While script tiles run on it, it is refused, naming the tiles (R27; the database's
// RESTRICT said plainly); nothing is changed.
func RemoveHelper(ctx context.Context, db *sql.DB, id string) error {
	return removeHelper(ctx, db, id, false)
}

// RemoveUnusedHelper is the helper's own remove (its first install failed): only while it has never
// connected and never said hello; any other is refused (ErrHelperEstablished) and kept.
func RemoveUnusedHelper(ctx context.Context, db *sql.DB, id string) error {
	return removeHelper(ctx, db, id, true)
}

func removeHelper(ctx context.Context, db *sql.DB, id string, onlyUnused bool) error {
	return inTxAs(ctx, db, removeFailed, func(q querier) error {
		var name string
		var seen, hello sql.NullInt64
		err := q.QueryRowContext(ctx, `SELECT name, last_seen_at, last_hello_at FROM helpers WHERE id = ?`, id).Scan(&name, &seen, &hello)
		if errors.Is(err, sql.ErrNoRows) {
			return noHelper(id)
		}
		if err != nil {
			return failure(removeFailed, "reading the helper", err)
		}
		if onlyUnused && (seen.Valid || hello.Valid) {
			return helperRefused(ErrHelperEstablished, establishedWords, "it has connected or said hello")
		}
		uses, err := itemUses(ctx, q, `SELECT item_id AS item, '' AS extra FROM script_tiles WHERE helper_id = ?1`, id,
			func(item, _ string) string { return item })
		if err != nil {
			return failure(removeFailed, "finding the tiles that run on it", err)
		}
		if len(uses) > 0 {
			listed, more := uses, 0
			if len(listed) > maxUsesListed {
				listed, more = listed[:maxUsesListed], len(listed)-maxUsesListed
			}
			r := helperRefused(ErrHelperInUse, inUseWords(name, usesPhrase(useList(listed), more)),
				fmt.Sprintf("%d script tiles", len(uses)))
			r.Uses, r.MoreUses = useList(listed), more
			return r
		}
		if _, err := q.ExecContext(ctx, `DELETE FROM helpers WHERE id = ?`, id); err != nil {
			return failure(removeFailed, "removing the helper", err)
		}
		return nil
	})
}
