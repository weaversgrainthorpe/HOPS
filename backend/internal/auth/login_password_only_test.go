package auth

import (
	"errors"
	"testing"
)

// HOPS has one admin and no way to add or rename one, so the sign-in takes only the password and signs in
// that admin, whatever its name: an upgrader may have kept another name than "admin" (owner, 2026-12-13).
func TestLoginSignsInTheOneAdminWhateverItsName(t *testing.T) {
	db := setupTestDB(t)
	if _, err := db.Exec("UPDATE users SET username = 'keeper'"); err != nil {
		t.Fatal(err)
	}
	svc := NewService(db)
	res, err := svc.Login("testpass", 24)
	if err != nil {
		t.Fatalf("the admin's password didn't sign in: %v", err)
	}
	if _, err := svc.ValidateSession(res.SessionID); err != nil {
		t.Fatalf("the new sign-in doesn't work: %v", err)
	}
	if _, err := svc.Login("wrong", 24); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("a wrong password: %v, want ErrInvalidCredentials", err)
	}
}

// The sign-in and the forgotten-password reset pick the same admin, so the temporary password the reset prints
// always signs in.
func TestResetPasswordSignsInWithTheTemporaryPassword(t *testing.T) {
	db := setupTestDB(t)
	if _, err := db.Exec("DELETE FROM users"); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"zed", "admin", "amy"} {
		if _, err := db.Exec("INSERT INTO users (username, password_hash) VALUES (?, 'x')", u); err != nil {
			t.Fatal(err)
		}
	}
	temp, err := ResetPassword(db)
	if err != nil {
		t.Fatal(err)
	}
	res, err := NewService(db).Login(temp, 24)
	if err != nil || !res.MustChangePassword {
		t.Fatalf("the temporary password: %+v, %v", res, err)
	}
}
