package install

// refuseElevationType is the Windows rule (no build tag, so it is tested on
// Linux), on the token's TOKEN_ELEVATION_TYPE:
//   - 1 Default: UAC is off, or the built-in Administrator. Every process
//     of this account is like this, so it is allowed: a per-user install
//     works and there is no other way to run it.
//   - 2 Full: "Run as administrator" with UAC on. A normal run is possible,
//     so this one is refused.
//   - 3 Limited: a normal run. Allowed.
func refuseElevationType(t uint32) bool { return t == 2 }
