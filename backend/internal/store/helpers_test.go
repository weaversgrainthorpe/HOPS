package store

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/weaversgrainthorpe/HOPS/internal/helpers"
)

// Phase 1.8 (design §2.12, §4.9; decision 14; owner 2026-11-28: "Keep "added"", "Keep "last seen""): HOPS keeps
// the pairing, when it was added, when it was last seen, and what it said at its last hello, with when. Every
// test runs on one connection (openTest).

const hourMs = int64(60 * 60 * 1000)

// t0 is a made-up moment (2026-11-28 12:00 UTC) every helper test counts from.
const t0 = int64(1795521600000)

func mintAt(t *testing.T, db *sql.DB, now int64) string {
	t.Helper()
	code, exp, err := MintHelperCode(bg, db, now)
	if err != nil {
		t.Fatalf("MintHelperCode: %v", err)
	}
	if exp != now+hourMs {
		t.Fatalf("a code lasts %d ms, want an hour", exp-now)
	}
	return code
}

func pairNew(t *testing.T, db *sql.DB, name string, now int64) *PairedHelper {
	t.Helper()
	p, err := PairHelper(bg, db, mintAt(t, db, now), HelperPairing{Name: name,
		Facts: HelperFacts{OS: "linux", Arch: "amd64", Version: "3.2.0", Account: "hops"}}, now)
	if err != nil {
		t.Fatalf("PairHelper: %v", err)
	}
	return p
}

func moveProof(secret, code string) string {
	return hex.EncodeToString(ed25519.Sign(helpers.MoveKey(secret), []byte("hops-helper-move-v2 "+code)))
}

func wantRefusal(t *testing.T, err, why error, words ...string) {
	t.Helper()
	var r *HelperRefusal
	if !errors.As(err, &r) || !errors.Is(err, why) {
		t.Fatalf("got %v (%T), want a refusal for %v", err, err, why)
	}
	for _, w := range words {
		if !strings.Contains(r.Plain(), w) {
			t.Errorf("the refusal %q doesn't say %q", r.Plain(), w)
		}
	}
	if strings.Contains(r.Plain(), "helper_") || strings.Contains(r.Plain(), "SQL") {
		t.Errorf("the refusal shows a technical word: %q", r.Plain())
	}
}

func TestHelperPairingKeepsOnlyWhatIsHOPSs(t *testing.T) {
	db := created(t)
	p := pairNew(t, db, "nas", t0)
	if p.Again || p.NameShortened || p.ID == "" || p.Secret == "" {
		t.Fatalf("paired: %+v", p)
	}
	h, err := GetHelper(bg, db, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := Helper{ID: p.ID, Name: "nas", AddedAt: t0, PairedAt: t0, FactsAt: t0,
		Facts: HelperFacts{OS: "linux", Arch: "amd64", Version: "3.2.0", Account: "hops"}}
	if h != want {
		t.Errorf("got %+v\nwant %+v", h, want)
	}
	// Only the secret's hash (R17), never the secret.
	var hash []byte
	db.QueryRow(`SELECT secret_hash FROM helpers`).Scan(&hash)
	sum := sha256.Sum256([]byte(p.Secret))
	if !bytes.Equal(hash, sum[:]) || bytes.Contains(hash, []byte(p.Secret)) {
		t.Errorf("secret_hash %x", hash)
	}
	// The Move key's public half, made from the new secret.
	var pub []byte
	db.QueryRow(`SELECT public_key FROM helper_move_keys WHERE helper_id = ?`, p.ID).Scan(&pub)
	if !bytes.Equal(pub, helpers.MoveKey(p.Secret).Public().(ed25519.PublicKey)) {
		t.Errorf("move key %x", pub)
	}
	// The code is used, when.
	if n := count(t, db, `SELECT used_at FROM helper_codes`); int64(n) != t0 {
		t.Errorf("used_at %d", n)
	}
}

func TestHelperCodeWorksOnce(t *testing.T) {
	db := created(t)
	code := mintAt(t, db, t0)
	if _, err := PairHelper(bg, db, code, HelperPairing{Name: "a"}, t0+1); err != nil {
		t.Fatal(err)
	}
	_, err := PairHelper(bg, db, code, HelperPairing{Name: "b"}, t0+2)
	wantRefusal(t, err, ErrHelperCode, "pairing code doesn't work", "Add a computer")
	if n := count(t, db, `SELECT count(*) FROM helpers`); n != 1 {
		t.Errorf("%d helpers", n)
	}
	if ok, err := CheckHelperCode(bg, db, code, t0+3); ok || err != nil {
		t.Errorf("a used code checks %v (%v)", ok, err)
	}
}

func TestHelperCodeExpiresAfterAnHour(t *testing.T) {
	db := created(t)
	code := mintAt(t, db, t0)
	// Typed in lower case, with its dashes moved and spaces: still the code.
	typed := strings.ToLower(strings.ReplaceAll(code, "-", " ")[:3] + "-" + strings.ReplaceAll(code, "-", "")[3:])
	if ok, err := CheckHelperCode(bg, db, typed, t0+hourMs-1); !ok || err != nil {
		t.Fatalf("an unexpired code checks %v (%v)", ok, err)
	}
	if ok, _ := CheckHelperCode(bg, db, code, t0+hourMs); ok {
		t.Error("a code an hour old still checks")
	}
	_, err := PairHelper(bg, db, code, HelperPairing{Name: "a"}, t0+hourMs)
	wantRefusal(t, err, ErrHelperCode)
	if n := count(t, db, `SELECT count(*) FROM helper_codes WHERE used_at IS NOT NULL`); n != 0 {
		t.Errorf("an expired code was marked used")
	}
	for _, c := range []string{"", "  ", "nonsense", strings.Repeat("A", 500)} {
		_, err := PairHelper(bg, db, c, HelperPairing{Name: "a"}, t0)
		wantRefusal(t, err, ErrHelperCode)
	}
}

func TestHelperCheckingACodeDoesNotUseIt(t *testing.T) {
	db := created(t)
	code := mintAt(t, db, t0)
	for i := 0; i < 3; i++ {
		if ok, err := CheckHelperCode(bg, db, code, t0); !ok || err != nil {
			t.Fatalf("check %d: %v %v", i, ok, err)
		}
	}
	if _, err := PairHelper(bg, db, code, HelperPairing{Name: "a"}, t0); err != nil {
		t.Fatal(err)
	}
}

func TestHelperMintingClearsCodesPastTheirHour(t *testing.T) {
	db := created(t)
	old := mintAt(t, db, t0)
	if _, err := PairHelper(bg, db, mintAt(t, db, t0), HelperPairing{Name: "a"}, t0); err != nil {
		t.Fatal(err)
	}
	mintAt(t, db, t0+hourMs) // both earlier codes (one unused, one used) are past their hour
	if n := count(t, db, `SELECT count(*) FROM helper_codes`); n != 1 {
		t.Errorf("%d codes kept, want only the new one", n)
	}
	if ok, _ := CheckHelperCode(bg, db, old, t0); ok {
		t.Error("a cleared code still checks")
	}
}

func TestHelperPairingAgainKeepsItAndWhenItWasAdded(t *testing.T) {
	db := created(t)
	p := pairNew(t, db, "nas", t0)
	if err := RenameHelper(bg, db, p.ID, "Big NAS"); err != nil {
		t.Fatal(err)
	}
	if err := HelperSeen(bg, db, p.ID, t0+10); err != nil {
		t.Fatal(err)
	}
	if _, err := HelperHello(bg, db, p.ID, HelperHelloFacts{Protocol: 1, HelperFacts: HelperFacts{OS: "linux", Arch: "arm64", Version: "3.2.0", Account: "hops"}}, t0+10); err != nil {
		t.Fatal(err)
	}
	later := t0 + 24*hourMs
	code := mintAt(t, db, later)
	again, err := PairHelper(bg, db, code, HelperPairing{Name: "nas", HelperID: p.ID, MoveProof: moveProof(p.Secret, code),
		Facts: HelperFacts{OS: "linux", Arch: "riscv64", Version: "3.3.0", Account: "root"}}, later)
	if err != nil {
		t.Fatal(err)
	}
	if !again.Again || again.ID != p.ID || again.Secret == p.Secret {
		t.Fatalf("again: %+v", again)
	}
	h, _ := GetHelper(bg, db, p.ID)
	// Its name is the admin's; added stays; paired moves on; its facts stay its last hello's, with that time.
	if h.Name != "Big NAS" || h.AddedAt != t0 || h.PairedAt != later || h.Facts.Arch != "arm64" || h.FactsAt != t0+10 {
		t.Errorf("after pairing again: %+v", h)
	}
	if _, err := HelperAuth(bg, db, p.ID, p.Secret); !errors.Is(err, ErrHelperCredential) {
		t.Errorf("the old secret: %v", err)
	}
	if _, err := HelperAuth(bg, db, p.ID, again.Secret); err != nil {
		t.Errorf("the new secret: %v", err)
	}
	var pub []byte
	db.QueryRow(`SELECT public_key FROM helper_move_keys WHERE helper_id = ?`, p.ID).Scan(&pub)
	if !bytes.Equal(pub, helpers.MoveKey(again.Secret).Public().(ed25519.PublicKey)) {
		t.Error("the Move key wasn't renewed with the secret")
	}
	if n := count(t, db, `SELECT count(*) FROM helpers`); n != 1 {
		t.Errorf("%d helpers", n)
	}
}

// One that never said hello takes the facts of its new pairing, with the pairing's time.
func TestHelperPairingAgainBeforeAnyHelloTakesItsFacts(t *testing.T) {
	db := created(t)
	p := pairNew(t, db, "nas", t0)
	code := mintAt(t, db, t0+5)
	if _, err := PairHelper(bg, db, code, HelperPairing{HelperID: p.ID, MoveProof: moveProof(p.Secret, code),
		Facts: HelperFacts{OS: "windows", Arch: "amd64"}}, t0+5); err != nil {
		t.Fatal(err)
	}
	h, _ := GetHelper(bg, db, p.ID)
	if h.Facts != (HelperFacts{OS: "windows", Arch: "amd64"}) || h.FactsAt != t0+5 || h.AddedAt != t0 {
		t.Errorf("%+v", h)
	}
}

func TestHelperPairingAgainRefusedLeavesTheCodeUnused(t *testing.T) {
	db := created(t)
	p := pairNew(t, db, "nas", t0)
	code := mintAt(t, db, t0+1)
	before := helperRows(t, db)
	_, err := PairHelper(bg, db, code, HelperPairing{HelperID: p.ID, MoveProof: moveProof("another secret", code)}, t0+1)
	wantRefusal(t, err, ErrHelperProof, "Remove the computer", "Settings › HOPS helpers")
	_, err = PairHelper(bg, db, code, HelperPairing{HelperID: p.ID}, t0+1)
	wantRefusal(t, err, ErrHelperProof)

	mustExec(t, db, `DELETE FROM helper_move_keys`)
	_, err = PairHelper(bg, db, code, HelperPairing{HelperID: p.ID, MoveProof: moveProof(p.Secret, code)}, t0+1)
	wantRefusal(t, err, ErrHelperMoveKeyMissing, "Remove the computer")

	if ok, _ := CheckHelperCode(bg, db, code, t0+2); !ok {
		t.Error("a refused move used the code")
	}
	mustExec(t, db, `INSERT INTO helper_move_keys VALUES (?, ?)`, p.ID, []byte(helpers.MoveKey(p.Secret).Public().(ed25519.PublicKey)))
	if got := helperRows(t, db); got != before {
		t.Errorf("a refused move changed the helper:\n%s\nwas\n%s", got, before)
	}
}

// A computer removed from HOPS that pairs with its old id pairs as a new computer.
func TestHelperPairingWithAForgottenIDAddsANewOne(t *testing.T) {
	db := created(t)
	p := pairNew(t, db, "nas", t0)
	if err := RemoveHelper(bg, db, p.ID); err != nil {
		t.Fatal(err)
	}
	code := mintAt(t, db, t0+1)
	again, err := PairHelper(bg, db, code, HelperPairing{Name: "nas", HelperID: p.ID, MoveProof: moveProof(p.Secret, code)}, t0+1)
	if err != nil || again.Again || again.ID == p.ID {
		t.Fatalf("%+v %v", again, err)
	}
	if h, _ := GetHelper(bg, db, again.ID); h.AddedAt != t0+1 {
		t.Errorf("%+v", h)
	}
}

func TestHelperPairingNamesIt(t *testing.T) {
	db := created(t)
	if p := pairNew(t, db, "   ", t0); p.NameShortened {
		t.Error("an empty name said shortened")
	} else if h, _ := GetHelper(bg, db, p.ID); h.Name != "Computer" {
		t.Errorf("no name gives %q", h.Name)
	}
	// Unreadable bytes are replaced, and that is flagged too (one spelling of the replacement).
	if p := pairNew(t, db, "nas\xff", t0); !p.NameShortened {
		t.Error("an unreadable name wasn't flagged")
	} else if h, _ := GetHelper(bg, db, p.ID); h.Name != "nas\uFFFD" || !h.NameShortened {
		t.Errorf("an unreadable name kept as %q, flagged %v", h.Name, h.NameShortened)
	}
	long := strings.Repeat("é", 100)
	p := pairNew(t, db, long, t0)
	if h, _ := GetHelper(bg, db, p.ID); !p.NameShortened || h.Name != strings.Repeat("é", HelperNameMax) {
		t.Errorf("a long name: shortened %v, %q", p.NameShortened, h.Name)
	}
}

// What a helper says about itself that HOPS can't keep whole is shortened (unreadable bytes replaced) and
// flagged, fact by fact, so the screen says so; never refused (that would cut the computer off), never quiet.
func TestHelperPairingWithFactsTooLongShortensAndFlagsThem(t *testing.T) {
	db := created(t)
	code := mintAt(t, db, t0)
	p, err := PairHelper(bg, db, code, HelperPairing{Name: "nas", Facts: HelperFacts{OS: strings.Repeat("x", 33), Arch: "amd64",
		Account: "ho\xffps"}}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if want := (ShortenedFacts{OS: true, Account: true}); p.FactsShortened != want {
		t.Errorf("flagged %+v, want %+v", p.FactsShortened, want)
	}
	h, _ := GetHelper(bg, db, p.ID)
	if h.Facts != (HelperFacts{OS: strings.Repeat("x", 32), Arch: "amd64", Account: "ho\uFFFDps"}) {
		t.Errorf("kept %+v", h.Facts)
	}
	// Stored with the facts, so the page can say it (R2), not only told to the computer.
	if want := (ShortenedFacts{OS: true, Account: true}); h.FactsShortened != want || h.NameShortened {
		t.Errorf("stored flags %+v, name %v", h.FactsShortened, h.NameShortened)
	}
	if ok, _ := CheckHelperCode(bg, db, code, t0); ok {
		t.Error("the pairing didn't use the code")
	}
	// Facts HOPS keeps whole flag nothing.
	if p := pairNew(t, db, "box", t0); p.FactsShortened != (ShortenedFacts{}) {
		t.Errorf("flagged %+v", p.FactsShortened)
	}
}

// The flags are kept in the database: read back after HOPS restarts, cleared by a hello whose fact fits
// (each fact by itself) and, for the name, by a rename.
func TestHelperShortenedFlagsAreStoredAndCleared(t *testing.T) {
	file := filepath.Join(t.TempDir(), "hops.db")
	db := openFile(t, file, "_pragma=foreign_keys(1)")
	if err := Create(bg, db); err != nil {
		t.Fatal(err)
	}
	p, err := PairHelper(bg, db, mintAt(t, db, t0), HelperPairing{Name: strings.Repeat("n", 70),
		Facts: HelperFacts{OS: strings.Repeat("x", 40), Version: strings.Repeat("9", 70)}}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if !p.NameShortened {
		t.Fatal("the long name wasn't flagged")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = openFile(t, file, "_pragma=foreign_keys(1)") // HOPS restarted
	h, err := GetHelper(bg, db, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := (ShortenedFacts{OS: true, Version: true}); !h.NameShortened || h.FactsShortened != want {
		t.Fatalf("after a restart: name %v, facts %+v", h.NameShortened, h.FactsShortened)
	}
	// A hello whose system fits clears that flag; its version still too long keeps its own.
	if _, err := HelperHello(bg, db, p.ID, HelperHelloFacts{Protocol: 1, HelperFacts: HelperFacts{OS: "linux",
		Version: strings.Repeat("9", 70), Account: strings.Repeat("a", 2000)}}, t0+1); err != nil {
		t.Fatal(err)
	}
	if h, _ := GetHelper(bg, db, p.ID); h.FactsShortened != (ShortenedFacts{Version: true, Account: true}) || !h.NameShortened {
		t.Errorf("after a hello: name %v, facts %+v", h.NameShortened, h.FactsShortened)
	}
	if _, err := HelperHello(bg, db, p.ID, HelperHelloFacts{Protocol: 1, HelperFacts: HelperFacts{OS: "linux", Version: "3.2.0"}}, t0+2); err != nil {
		t.Fatal(err)
	}
	if h, _ := GetHelper(bg, db, p.ID); h.FactsShortened != (ShortenedFacts{}) {
		t.Errorf("a hello that fits left %+v", h.FactsShortened)
	}
	if err := RenameHelper(bg, db, p.ID, "NAS"); err != nil {
		t.Fatal(err)
	}
	if h, _ := GetHelper(bg, db, p.ID); h.NameShortened {
		t.Error("a rename left the name flagged")
	}
	if l, _ := ListHelpers(bg, db); len(l) != 1 || l[0].NameShortened || l[0].FactsShortened != (ShortenedFacts{}) {
		t.Errorf("listed %+v", l)
	}
}

// A pairing again after a hello doesn't store the pairing's facts, so it flags none of them.
func TestHelperPairingAgainAfterAHelloFlagsNoFactItDidntKeep(t *testing.T) {
	db := created(t)
	p := pairNew(t, db, "nas", t0)
	if _, err := HelperHello(bg, db, p.ID, HelperHelloFacts{Protocol: 1, HelperFacts: HelperFacts{OS: "linux"}}, t0+1); err != nil {
		t.Fatal(err)
	}
	code := mintAt(t, db, t0+2)
	again, err := PairHelper(bg, db, code, HelperPairing{HelperID: p.ID, MoveProof: moveProof(p.Secret, code),
		Facts: HelperFacts{OS: strings.Repeat("x", 40)}}, t0+2)
	if err != nil {
		t.Fatal(err)
	}
	if again.FactsShortened != (ShortenedFacts{}) {
		t.Errorf("flagged %+v for facts it didn't keep", again.FactsShortened)
	}
	if h, _ := GetHelper(bg, db, p.ID); h.FactsShortened != (ShortenedFacts{}) || h.Facts.OS != "linux" {
		t.Errorf("%+v", h)
	}
}

// Pairing fails partway: nothing is changed, and the code still works.
func TestHelperPairingFailingAtEachWriteChangesNothing(t *testing.T) {
	for _, again := range []bool{false, true} {
		// setup is a fresh database, with a paired helper when pairing again, and a new code.
		setup := func() (*sql.DB, string, HelperPairing) {
			db := created(t)
			in := HelperPairing{Name: "box"}
			var p *PairedHelper
			if again {
				p = pairNew(t, db, "nas", t0)
			}
			code := mintAt(t, db, t0+1)
			if again {
				in = HelperPairing{HelperID: p.ID, MoveProof: moveProof(p.Secret, code)}
			}
			return db, code, in
		}
		db, code, in := setup()
		var c *countingQ
		if _, err := pairHelper(bg, db, code, in, t0+1, func(q querier) querier { c = &countingQ{querier: q, failAt: -1}; return c }); err != nil {
			t.Fatal(err)
		}
		if c.n < 3 {
			t.Fatalf("pairing made %d writes; the test expects at least 3", c.n)
		}
		for i := 1; i <= c.n; i++ {
			db, code, in := setup()
			before := helperRows(t, db)
			_, err := pairHelper(bg, db, code, in, t0+1, func(q querier) querier { return &countingQ{querier: q, failAt: i} })
			var f *Failure
			if !errors.As(err, &f) || !strings.Contains(f.Plain(), "nothing was changed") {
				t.Errorf("again %v, write %d failing: %v", again, i, err)
			}
			if got := helperRows(t, db); got != before {
				t.Errorf("again %v, write %d failing changed the helpers:\n%s", again, i, got)
			}
			if ok, _ := CheckHelperCode(bg, db, code, t0+1); !ok {
				t.Errorf("again %v, write %d failing used the code", again, i)
			}
		}
	}
}

// helperRows is every helper, move key and code, as text, to compare before and after.
func helperRows(t *testing.T, db *sql.DB) string {
	t.Helper()
	var b strings.Builder
	for _, q := range []string{
		`SELECT id, name, hex(secret_hash), added_at, paired_at, last_seen_at, last_hello_at, hello_protocol, hello_os, hello_arch, hello_version, hello_account FROM helpers ORDER BY id`,
		`SELECT helper_id, hex(public_key) FROM helper_move_keys ORDER BY helper_id`,
		`SELECT hex(hash), expires_at, used_at FROM helper_codes ORDER BY hash`,
	} {
		rows, err := db.Query(q)
		if err != nil {
			t.Fatal(err)
		}
		cols, _ := rows.Columns()
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				t.Fatal(err)
			}
			for _, v := range vals {
				b.WriteString(strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(fmtAny(v), "\n", " "), "\t", " ")) + "|")
			}
			b.WriteString("\n")
		}
		rows.Close()
	}
	return b.String()
}

func fmtAny(v any) string {
	if v == nil {
		return "NULL"
	}
	if b, ok := v.([]byte); ok {
		return string(b)
	}
	return fmt.Sprint(v)
}

func TestHelperHelloIsKeptWithWhen(t *testing.T) {
	db := created(t)
	p := pairNew(t, db, "nas", t0)
	if err := HelperSeen(bg, db, p.ID, t0+5); err != nil {
		t.Fatal(err)
	}
	if _, err := HelperHello(bg, db, p.ID, HelperHelloFacts{Protocol: 2, HelperFacts: HelperFacts{OS: " darwin ", Arch: "arm64", Version: "3.3.0", Account: ""}}, t0+6); err != nil {
		t.Fatal(err)
	}
	h, _ := GetHelper(bg, db, p.ID)
	// A newer protocol is kept (the helper is told to update, as today); an empty fact is "not said".
	want := Helper{ID: p.ID, Name: "nas", AddedAt: t0, PairedAt: t0, LastSeenAt: t0 + 6, LastHelloAt: t0 + 6, Protocol: 2,
		FactsAt: t0 + 6, Facts: HelperFacts{OS: "darwin", Arch: "arm64", Version: "3.3.0"}}
	if h != want {
		t.Errorf("got %+v\nwant %+v", h, want)
	}
	if n := count(t, db, `SELECT count(*) FROM helpers WHERE hello_account IS NULL`); n != 1 {
		t.Error("an empty account wasn't stored as not said")
	}
	// The link closing later moves "last seen" on, never the hello's time.
	if err := HelperSeen(bg, db, p.ID, t0+60); err != nil {
		t.Fatal(err)
	}
	if h, _ := GetHelper(bg, db, p.ID); h.LastSeenAt != t0+60 || h.LastHelloAt != t0+6 || h.FactsAt != t0+6 {
		t.Errorf("after the link closed: %+v", h)
	}
}

// A hello with no link protocol is refused whole (HOPS can't tell what it speaks); nothing is changed.
func TestHelperHelloWithoutAProtocolIsRefusedAndChangesNothing(t *testing.T) {
	db := created(t)
	p := pairNew(t, db, "nas", t0)
	if _, err := HelperHello(bg, db, p.ID, HelperHelloFacts{Protocol: 1, HelperFacts: HelperFacts{OS: "linux"}}, t0+1); err != nil {
		t.Fatal(err)
	}
	before := helperRows(t, db)
	for _, proto := range []int{0, -3} {
		_, err := HelperHello(bg, db, p.ID, HelperHelloFacts{Protocol: proto, HelperFacts: HelperFacts{OS: "windows"}}, t0+2)
		wantRefusal(t, err, ErrHelperHello, "didn't say which link protocol", `Update the HOPS helper on "nas"`)
	}
	if got := helperRows(t, db); got != before {
		t.Errorf("a refused hello changed the helper:\n%s\nwas\n%s", got, before)
	}
}

// A hello's facts HOPS can't keep whole are shortened to what it keeps (unreadable bytes replaced) and
// flagged one by one; the hello is taken, so the computer stays linked.
func TestHelperHelloFactsTooLongAreShortenedAndFlagged(t *testing.T) {
	db := created(t)
	p := pairNew(t, db, "nas", t0)
	cases := []struct {
		facts HelperFacts
		flag  ShortenedFacts
		kept  HelperFacts
	}{
		{HelperFacts{Arch: strings.Repeat("a", 33)}, ShortenedFacts{Arch: true}, HelperFacts{Arch: strings.Repeat("a", 32)}},
		{HelperFacts{Version: strings.Repeat("1", 65)}, ShortenedFacts{Version: true}, HelperFacts{Version: strings.Repeat("1", 64)}},
		{HelperFacts{Account: strings.Repeat("é", 1025)}, ShortenedFacts{Account: true}, HelperFacts{Account: strings.Repeat("é", 1024)}},
		{HelperFacts{OS: "li\xffnux"}, ShortenedFacts{OS: true}, HelperFacts{OS: "li\uFFFDnux"}},
		{HelperFacts{OS: "linux", Arch: strings.Repeat("a", 32)}, ShortenedFacts{}, HelperFacts{OS: "linux", Arch: strings.Repeat("a", 32)}},
	}
	for i, c := range cases {
		at := t0 + int64(10+i)
		kept, err := HelperHello(bg, db, p.ID, HelperHelloFacts{Protocol: 1, HelperFacts: c.facts}, at)
		if err != nil {
			t.Fatalf("%+v: %v", c.facts, err)
		}
		if kept.FactsShortened != c.flag {
			t.Errorf("%+v: flagged %+v, want %+v", c.facts, kept.FactsShortened, c.flag)
		}
		if h, _ := GetHelper(bg, db, p.ID); h.Facts != c.kept || h.LastHelloAt != at || h.FactsShortened != c.flag {
			t.Errorf("%+v: kept %+v", c.facts, h)
		}
	}
}

func TestHelperHelloOrSeenFromAComputerNotPairedIsSaid(t *testing.T) {
	db := created(t)
	_, err := HelperHello(bg, db, "gone", HelperHelloFacts{Protocol: 1}, t0)
	wantRefusal(t, err, ErrNoHelper, "isn't paired")
	wantRefusal(t, HelperSeen(bg, db, "gone", t0), ErrNoHelper)
	wantRefusal(t, RenameHelper(bg, db, "gone", "x"), ErrNoHelper)
	wantRefusal(t, RemoveHelper(bg, db, "gone"), ErrNoHelper)
	wantRefusal(t, RemoveUnusedHelper(bg, db, "gone"), ErrNoHelper)
	if _, err := GetHelper(bg, db, "gone"); !errors.Is(err, ErrNoHelper) {
		t.Errorf("GetHelper: %v", err)
	}
}

// R27: a computer that remote script tiles run on can't be removed; the refusal names the tiles.
func TestHelperWithScriptTilesCantBeRemoved(t *testing.T) {
	db := seeded(t) // h1 "NAS" runs the remote script tile "Back up" on the "Main" tab of "Home"
	before := helperRows(t, db)
	err := RemoveHelper(bg, db, "h1")
	wantRefusal(t, err, ErrHelperInUse, `"NAS"`, `the remote script tile "Back up" in the "Main" tab on the dashboard "Home"`, "choose another computer for each of those tiles (in edit mode: the tile's Edit… › Computer), or delete them")
	var r *HelperRefusal
	errors.As(err, &r)
	if len(r.Uses) != 1 || r.MoreUses != 0 {
		t.Errorf("uses %+v, more %d", r.Uses, r.MoreUses)
	}
	if got := helperRows(t, db); got != before {
		t.Error("a refused remove changed the helpers")
	}
	// The same for the helper's own remove (a failed install), though it never linked.
	mustExec(t, db, `UPDATE helpers SET last_seen_at = NULL, last_hello_at = NULL, hello_protocol = NULL, uninstalled_at = NULL`)
	wantRefusal(t, RemoveUnusedHelper(bg, db, "h1"), ErrHelperInUse, `"Back up"`)

	// Once no tile runs on it, it goes, and its Move key with it.
	mustExec(t, db, `DELETE FROM items WHERE id = 's1'`)
	if err := RemoveHelper(bg, db, "h1"); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, `SELECT count(*) FROM helpers`) + count(t, db, `SELECT count(*) FROM helper_move_keys`); n != 0 {
		t.Errorf("%d rows left", n)
	}
}

func TestHelperInUseCountsTilesPastTheListed(t *testing.T) {
	db := seeded(t)
	for i := 0; i < maxUsesListed+2; i++ {
		id := "sx" + string(rune('a'+i))
		mustExec(t, db, `INSERT INTO items (id, kind, tab_id, position, x, y, name) VALUES (?, 'script', 't1', ?, 0, ?, 'Job')`, id, 10+i, 10+i)
		mustExec(t, db, `INSERT INTO script_tiles (item_id, kind, helper_id, script_name) VALUES (?, 'script', 'h1', 'job.sh')`, id)
	}
	err := RemoveHelper(bg, db, "h1")
	wantRefusal(t, err, ErrHelperInUse, "and 3 more")
	var r *HelperRefusal
	errors.As(err, &r)
	if len(r.Uses) != maxUsesListed || r.MoreUses != 3 {
		t.Errorf("listed %d, more %d", len(r.Uses), r.MoreUses)
	}
}

// The helper's own remove takes it out only while it has never connected and never said hello.
func TestHelperRemovesItselfOnlyWhileUnused(t *testing.T) {
	db := created(t)
	p := pairNew(t, db, "nas", t0)
	if err := RemoveUnusedHelper(bg, db, p.ID); err != nil {
		t.Fatalf("an unused helper: %v", err)
	}
	p = pairNew(t, db, "nas", t0)
	if err := HelperSeen(bg, db, p.ID, t0+1); err != nil {
		t.Fatal(err)
	}
	wantRefusal(t, RemoveUnusedHelper(bg, db, p.ID), ErrHelperEstablished, "Settings › HOPS helpers")
	if n := count(t, db, `SELECT count(*) FROM helpers`); n != 1 {
		t.Errorf("%d helpers", n)
	}
}

func TestHelperCredential(t *testing.T) {
	db := created(t)
	p := pairNew(t, db, "nas", t0)
	h, err := HelperAuth(bg, db, p.ID, p.Secret)
	if err != nil || h.ID != p.ID || h.Name != "nas" {
		t.Fatalf("%+v %v", h, err)
	}
	for _, c := range [][2]string{{p.ID, "wrong"}, {"unknown", p.Secret}, {"", ""}, {p.ID, ""}} {
		if _, err := HelperAuth(bg, db, c[0], c[1]); !errors.Is(err, ErrHelperCredential) {
			t.Errorf("%q: %v", c, err)
		}
	}
	// A removed computer's credential isn't one HOPS knows.
	if err := RemoveHelper(bg, db, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := HelperAuth(bg, db, p.ID, p.Secret); !errors.Is(err, ErrHelperCredential) {
		t.Errorf("a removed computer: %v", err)
	}
}

// One code, used by several pairings at once: exactly one pairs; the others are refused as a used code.
func TestHelperCodeUsedByPairingsAtOnce(t *testing.T) {
	db := created(t)
	code := mintAt(t, db, t0)
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		go func() { _, err := PairHelper(bg, db, code, HelperPairing{Name: "nas"}, t0); errs <- err }()
	}
	won := 0
	for i := 0; i < 8; i++ {
		if err := <-errs; err == nil {
			won++
		} else if !errors.Is(err, ErrHelperCode) {
			t.Errorf("pair: %v", err)
		}
	}
	if won != 1 || count(t, db, `SELECT count(*) FROM helpers`) != 1 {
		t.Errorf("%d pairings won, want 1", won)
	}
}

func TestHelperRenameAndList(t *testing.T) {
	db := created(t)
	a := pairNew(t, db, "zeta", t0)
	pairNew(t, db, "Alpha", t0)
	pairNew(t, db, "beta", t0)
	for _, bad := range []string{"", "   ", strings.Repeat("x", HelperNameMax+1), "a\xffb"} {
		wantRefusal(t, RenameHelper(bg, db, a.ID, bad), ErrHelperName, "1 to 64 characters")
	}
	if err := RenameHelper(bg, db, a.ID, "  Gamma "); err != nil {
		t.Fatal(err)
	}
	list, err := ListHelpers(bg, db)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, h := range list {
		names = append(names, h.Name)
	}
	if strings.Join(names, ",") != "Alpha,beta,Gamma" {
		t.Errorf("listed %v", names)
	}
	// None paired: an empty list, not an error.
	empty := created(t)
	if l, err := ListHelpers(bg, empty); err != nil || l == nil || len(l) != 0 {
		t.Errorf("%v %v", l, err)
	}
}
