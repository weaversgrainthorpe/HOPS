package auth

// The fresh install's admin (and the start-up upgrade's, phase 2.4 F7d, when old data has none HOPS can
// keep): the user name admin with the password "admin" (FreshAdminHash is its bcrypt hash), which must be
// changed at the first sign-in.
const (
	FreshAdminName = "admin"
	FreshAdminHash = "$2a$10$trkEbQD4PIkE23o.7Gn4TOBCOYo48m70IlqFpJZH98JcIi1s6oeTG"
)
