package auth

import (
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

// bcrypt cost: a stored hash uses the library default (10), never MinCost; a new password outside the policy is
// refused before anything is hashed. (The store's sign-in stores these hashes: store's TestSignIns_PasswordHashCost.)
func TestPasswordHashCost(t *testing.T) {
	hash, err := HashNewPassword("newpass1")
	if err != nil {
		t.Fatal(err)
	}
	if cost, err := bcrypt.Cost([]byte(hash)); err != nil || cost != passwordHashingCost || cost < 10 {
		t.Fatalf("bcrypt cost = %d (%v), want %d", cost, err, passwordHashingCost)
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte("newpass1")) != nil {
		t.Fatal("the hash doesn't match its password")
	}
	for pw, want := range map[string]error{"short7c": ErrPasswordTooShort, strings.Repeat("x", MaxPasswordBytes+1): ErrPasswordTooLong} {
		if _, err := HashNewPassword(pw); !errors.Is(err, want) {
			t.Errorf("HashNewPassword(%d characters) = %v, want %v", len(pw), err, want)
		}
	}
}

// The forgotten-password reset's temporary password: TempPasswordLength characters, all from the alphabet that
// leaves out the easily misread ones, different each time.
func TestNewTempPassword(t *testing.T) {
	a, err := NewTempPassword()
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewTempPassword()
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != TempPasswordLength || a == b {
		t.Fatalf("temporary passwords %q, %q", a, b)
	}
	for _, c := range a {
		if !strings.ContainsRune(TempPasswordAlphabet, c) {
			t.Fatalf("%q holds %q, outside the alphabet", a, c)
		}
	}
}

// A session token is 32 random bytes in hex; its kept sum is the standard SHA-256 (test vector of "abc").
func TestSessionToken(t *testing.T) {
	tok, err := NewSessionToken()
	if err != nil || len(tok) != 64 {
		t.Fatalf("token %q, %v", tok, err)
	}
	if got := SessionTokenSum("abc"); len(got) != 32 || got[0] != 0xba || got[31] != 0xad {
		t.Fatalf("SessionTokenSum(abc) = %x", got)
	}
}
