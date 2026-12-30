package safemode

// UnsafeStartError means the files are in a state HOPS can't resolve with
// certainty after an interrupted or half-failed restore. HOPS must NOT start
// (opening the database would create an empty one and serve it as real
// data); the message names the files and what to do.
type UnsafeStartError struct {
	Msg   string   // for HOPS's log alone, with the technical reason
	Lead  string   // the recovery page's opening sentence; empty means an interrupted restore (What)
	What  string   // what went wrong, in plain words: the page shows it
	Files []string // the files present (full paths)
	Steps []string // numbered recovery steps for exactly those files
	// DB is the database safe mode checks the admin's password in, read-only (savedSignIn); empty:
	// there is none, so no one can sign in and only HOPS's log says why.
	DB string
	// NoSignIn: the password in DB can't be read (SignInProblem), so the page asks for none and says that the log says why.
	NoSignIn bool
	// Restored: this start put a restored database in place first, so the page never says that nothing has changed.
	Restored bool
}

func (e *UnsafeStartError) Error() string { return e.Msg }
