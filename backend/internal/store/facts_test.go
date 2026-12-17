package store

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

// One-row facts, the admin, sign-ins, secrets and the version check (design §2.10).

func TestDataFactsAreOneRow(t *testing.T) {
	db := created(t)
	ctx := context.Background()
	if _, err := ReadDataFacts(ctx, db); !errors.Is(err, ErrNoDataFacts) {
		t.Fatalf("a new database: %v", err)
	}
	if err := WriteDataFacts(ctx, db, DataFacts{LastRunVersion: "3.2.0", StatusTrackingSinceAt: 5}); err != nil {
		t.Fatal(err)
	}
	if err := WriteDataFacts(ctx, db, DataFacts{LastRunVersion: "3.3.0", StatusTrackingSinceAt: 5}); err != nil {
		t.Fatal(err)
	}
	f, err := ReadDataFacts(ctx, db)
	if err != nil || f.LastRunVersion != "3.3.0" || f.StatusTrackingSinceAt != 5 {
		t.Fatalf("%+v %v", f, err)
	}
	if err := WriteDataFacts(ctx, db, DataFacts{LastRunVersion: "", StatusTrackingSinceAt: 5}); err == nil {
		t.Fatal("no version accepted")
	}
	if n := count(t, db, `SELECT count(*) FROM data_facts`); n != 1 {
		t.Fatalf("%d rows", n)
	}
}

func TestTheAdminIsOneRowAndNeverAnEmptyPassword(t *testing.T) {
	db := created(t)
	ctx := context.Background()
	if _, err := ReadAdmin(ctx, db); !errors.Is(err, ErrNoAdmin) {
		t.Fatalf("no admin yet: %v", err)
	}
	if err := SetAdmin(ctx, db, Admin{Username: "admin", PasswordHash: "$2a$x", MustChangePassword: true}); err != nil {
		t.Fatal(err)
	}
	if err := SetAdmin(ctx, db, Admin{Username: "me", PasswordHash: "$2a$y"}); err != nil {
		t.Fatal(err)
	}
	a, err := ReadAdmin(ctx, db)
	if err != nil || a.Username != "me" || a.PasswordHash != "$2a$y" || a.MustChangePassword {
		t.Fatalf("%+v %v", a, err)
	}
	if err := SetAdmin(ctx, db, Admin{Username: "me", PasswordHash: ""}); err == nil {
		t.Fatal(`"no password" stored as an empty text`)
	}
}

func TestSessionsExpireAndArePruned(t *testing.T) {
	db := created(t)
	ctx := context.Background()
	a, b := []byte("hash-a"), []byte("hash-b")
	if err := AddSession(ctx, db, a, 10, 100); err != nil {
		t.Fatal(err)
	}
	if err := AddSession(ctx, db, b, 10, 50); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		hash []byte
		now  int64
		want bool
	}{{a, 60, true}, {b, 60, false}, {[]byte("other"), 60, false}} {
		got, err := SessionValid(ctx, db, c.hash, c.now)
		if err != nil || got != c.want {
			t.Errorf("%s at %d: %v %v", c.hash, c.now, got, err)
		}
	}
	if err := TouchSession(ctx, db, a, 70); err != nil {
		t.Fatal(err)
	}
	n, err := PruneSessions(ctx, db, 60)
	if err != nil || n != 1 {
		t.Fatalf("pruned %d: %v", n, err)
	}
	if err := DeleteSession(ctx, db, a); err != nil {
		t.Fatal(err)
	}
	if c := count(t, db, `SELECT count(*) FROM sessions`); c != 0 {
		t.Fatalf("%d left", c)
	}
}

func TestAServerSecretIsMadeOnceAndKept(t *testing.T) {
	db := created(t)
	ctx := context.Background()
	first, err := ServerSecret(ctx, db, "csrf", []byte("one"), 5)
	if err != nil || !bytes.Equal(first, []byte("one")) {
		t.Fatalf("%s %v", first, err)
	}
	again, err := ServerSecret(ctx, db, "csrf", []byte("two"), 6)
	if err != nil || !bytes.Equal(again, []byte("one")) {
		t.Fatalf("the secret changed: %s %v", again, err)
	}
	if _, err := ServerSecret(ctx, db, "csrf2", nil, 6); err == nil {
		t.Fatal("an empty secret was stored")
	}
}

func TestTheVersionCheckKeepsTheLastAnswerThatWorked(t *testing.T) {
	db := created(t)
	ctx := context.Background()
	if v, err := ReadVersionCheck(ctx, db); err != nil || *v != (VersionCheck{}) {
		t.Fatalf("never checked: %+v %v", v, err)
	}
	if err := RecordVersionFailed(ctx, db, 5, "name not found"); err != nil {
		t.Fatal(err)
	}
	if err := RecordVersionOK(ctx, db, 10, "3.3.0", "https://example.com/r/3.3.0"); err != nil {
		t.Fatal(err)
	}
	if err := RecordVersionFailed(ctx, db, 20, "timed out"); err != nil {
		t.Fatal(err)
	}
	v, err := ReadVersionCheck(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	want := VersionCheck{LastTryAt: 20, LastTry: "failed", FailureDetail: "timed out", LatestVersion: "3.3.0",
		LatestURL: "https://example.com/r/3.3.0", LatestKnownAt: 10}
	if *v != want {
		t.Fatalf("%+v", v)
	}
	if err := RecordVersionFailed(ctx, db, 30, ""); err == nil {
		t.Fatal("a failure with no detail")
	}
}

// SessionValid says whether the sign-in is there and hasn't expired at now.
func SessionValid(ctx context.Context, q querier, tokenHash []byte, now int64) (bool, error) {
	var n int
	if err := q.QueryRowContext(ctx, `SELECT count(*) FROM sessions WHERE token_hash = ? AND expires_at > ?`, tokenHash, now).
		Scan(&n); err != nil {
		return false, failure(factsReadFailed, "reading a sign-in", err)
	}
	return n == 1, nil
}
