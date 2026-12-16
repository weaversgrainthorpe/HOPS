package auth

import "time"

// SignInService is what HOPS's server asks of the admin's sign-in: the store's SignIns, on the admin row and
// sessions table of hops.db (phase 3.12).
type SignInService interface {
	Login(password string, lifetimeHours int) (LoginResult, error)
	LoginReplacing(password string, lifetimeHours int, priorSessionID string) (LoginResult, error)
	MustChangePassword(userID int) (bool, error)
	ValidateSession(sessionID string) (int, error)
	ValidateSessionActivity(sessionID string) (int, error)
	Logout(sessionID string) error
	ChangePassword(userID int, oldPassword, newPassword string, lifetimeHours int) (string, error)
	CleanupExpiredSessions() error
	StartCleanupRoutine(interval time.Duration, stop <-chan struct{}) (wait func())
	OtherSignIns(sessionID string) ([]time.Time, error)
	SetClock(now func() time.Time)
	SetIdleLimit(f func() time.Duration)
}
