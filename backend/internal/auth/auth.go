// Package auth is the admin sign-in's rules that more than one place uses: the password policy and its words,
// the session token and its hash, the temporary password of the forgotten-password reset, the fresh install's
// admin, and which user is the admin of an older release's data (TheAdmin). The sign-in itself is the store's
// (store.SignIns, on hops.db's admin row and sessions table).
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

// ErrSessionIdle: the session was not used for longer than the idle limit.
var ErrSessionIdle = errors.New("session idle too long")

// ErrSessionStore: HOPS couldn't read its sign-ins (the sessions or users table didn't answer). It says
// nothing about the session itself, so a caller must never treat it as "not signed in" (Task 162, H2).
var ErrSessionStore = errors.New("couldn't read the sign-ins from the database")

// LoginResult holds the result of a successful login
type LoginResult struct {
	SessionID          string
	MustChangePassword bool
}

// Password policy for a new password. The minimum is a length floor, not a
// complexity rule: HOPS has one admin and is meant for a LAN or behind an
// auth-aware proxy. The maximum
// is bcrypt's: it ignores (and x/crypto rejects) input past 72 bytes.
const (
	MinPasswordLength   = 8
	MaxPasswordBytes    = 72
	passwordHashingCost = bcrypt.DefaultCost // 10; checked by TestPasswordHashCost
)

// WrongPasswordText is what the admin is told when the password given at a sign-in is wrong: HOPS's sign-in
// box and the safe-mode page's sign-in alike. HOPS has one admin, so it says nothing about names.
const WrongPasswordText = "That password is wrong, so you aren't signed in. Check it and try again."

// Errors a caller may show the user as-is; any other error is internal.
var (
	ErrInvalidCredentials     = errors.New("invalid credentials")
	ErrInvalidCurrentPassword = errors.New("The current password is wrong. Nothing was changed.")
	ErrPasswordTooShort       = fmt.Errorf("The new password needs at least %d characters. Nothing was changed.", MinPasswordLength)
	ErrPasswordTooLong        = fmt.Errorf("The new password is too long: use at most %d characters (fewer if it has accents or emoji). Nothing was changed.", MaxPasswordBytes)
	ErrPasswordUnchanged      = errors.New("The new password must be different from the current one. Nothing was changed.")
)

// ValidateNewPassword applies the password policy: 8 to 72 characters, the
// maximum counted in bytes as bcrypt counts them. Twin of the browser's
// validateNewPassword (frontend/src/lib/utils/validation.ts); shared cases:
// backend/internal/auth/testdata/new_password_cases.json.
func ValidateNewPassword(newPassword string) error {
	if utf8.RuneCountInString(newPassword) < MinPasswordLength {
		return ErrPasswordTooShort
	}
	if len(newPassword) > MaxPasswordBytes {
		return ErrPasswordTooLong
	}
	return nil
}

// HashNewPassword applies the password policy to a new password and returns
// its hash, as Change password stores it: for a restore's new admin password
// (Task 187), set in the restored copy before it is put in place.
func HashNewPassword(newPassword string) (string, error) {
	if err := ValidateNewPassword(newPassword); err != nil {
		return "", err
	}
	h, err := bcrypt.GenerateFromPassword([]byte(newPassword), passwordHashingCost)
	if err != nil {
		return "", fmt.Errorf("failed to hash password: %w", err)
	}
	return string(h), nil
}

// TheAdmin picks HOPS's one admin from an older form's users table (R13: one admin, no way to add or rename
// one): the first user (the lowest id), whatever its name. That is the one the upgrade keeps (store's oldConv
// admin, which drops every other user), so it is the one rule for "the admin" of old data (tenet 12): the
// safe-mode page's sign-in and a restore's new password on an older release's backup both use it, so a password
// set before the upgrade still signs in after it. The new form keeps its one admin row instead.
const TheAdmin = "FROM users ORDER BY id LIMIT 1"

// SessionTokenSum is the SHA-256 of a session token, as the new form's sessions table keeps it (token_hash, a
// BLOB): only the hash is kept, so a copy of the database (a backup, a stolen file) holds nothing that signs in.
// The token is 32 random bytes, so a plain SHA-256 is enough (no salt or slow hash needed).
func SessionTokenSum(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// NewSessionToken makes a fresh random session token (32 random bytes, in hex): the cookie's value.
func NewSessionToken() (string, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes), nil
}

// ErrNoUser means the database has no admin to reset.
var ErrNoUser = errors.New("there is no user in the database")

// TempPasswordAlphabet leaves out characters that are easy to misread
// (0/O, 1/l/I) so a password read off a screen can be typed back.
const (
	TempPasswordAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZabcdefghjkmnpqrstuvwxyz23456789"
	TempPasswordLength   = 16
)

// NewTempPassword is a random temporary password from TempPasswordAlphabet, TempPasswordLength long: the one
// the forgotten-password reset prints.
func NewTempPassword() (string, error) {
	n := len(TempPasswordAlphabet)
	// Reject bytes past the largest multiple of n so every character is equally likely.
	limit := 256 - 256%n
	out := make([]byte, 0, TempPasswordLength)
	buf := make([]byte, 32)
	for len(out) < TempPasswordLength {
		if _, err := rand.Read(buf); err != nil {
			return "", fmt.Errorf("failed to generate a password: %w", err)
		}
		for _, b := range buf {
			if int(b) >= limit {
				continue
			}
			out = append(out, TempPasswordAlphabet[int(b)%n])
			if len(out) == TempPasswordLength {
				break
			}
		}
	}
	return string(out), nil
}
