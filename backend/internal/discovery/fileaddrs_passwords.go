package discovery

// A user name or password with no "@" after it (Task 9.09, R08-2): one that looks like a site's name ("Summer.holiday")
// can't be told from one by how it is written, only by where it stands. Three places say so: after a setting's name for
// a password or key (hideSecretValues), in a password list (passwordHeading), and after a full address on its line
// (afterAddresses). There, only addresses written with http:// are read; anything else that looks like one is listed as
// "an address".

import (
	"net/netip"
	"regexp"
	"slices"
	"strings"
)

var (
	// fileSecretNameRe: the end of a setting's name for a password or key, in one of its forms ("passwords", "SECRET_KEY",
	// "DB_PASSWORD_1"), with what stands before its value: ":", "=", "," or ">" ("<password>"), or after the longer words a
	// space (".netrc"). "pass" counts only where no letter stands straight before it: "Compass" and "Bypass" are no passwords.
	fileSecretNameRe = regexp.MustCompile(`(?i)(?:(?:password|passwort|passwd|passphrase|pwd|(?:^|\P{L})pass|secret|token|api[ _-]?key)` +
		`(?:s|[ _-]?key|[ _-]?\d{1,3})?(?:\\?["'])?[ \t]*[:=,>][ \t]*|(?:password|passwort|passwd|passphrase|pwd)[ \t]+)`)
	// passwordColumnRe: a column's heading in a password list ("login_password", "Password (old)").
	passwordColumnRe = regexp.MustCompile(`(?i)^[^:={/.]{0,12}(?:password|passwort|passwd|pwd)[^:={/.]{0,12}$`)
)

// passwordHeading: a line in the first 1,024 bytes of text is the heading of a password list: 2 columns or more that
// aren't empty, with a ",", ";", tab or "|" between them, one of them for passwords, and the next line that isn't empty
// has as many. So nginx's "auth_basic "Password";" and a command's "--password" are none.
func passwordHeading(text string) bool {
	for at := 0; at < min(len(text), 1024); {
		end := lineEnd(text, at, false)
		line := strings.Trim(text[at:min(end, at+4096)], " \t|")
		for _, sep := range []string{",", ";", "\t", "|"} {
			cols := strings.Split(line, sep)
			empty := 0
			for _, c := range cols {
				if strings.TrimSpace(c) == "" {
					empty++
				}
			}
			if len(cols)-empty > 1 && slices.ContainsFunc(cols, passwordColumnRe.MatchString) && strings.Count(nextLine(text, end), sep) >= len(cols)-1 {
				return true
			}
		}
		at = end + 1
	}
	return false
}

// nextLine is the first line of text after i, where a line ends, that isn't empty ("" for none).
func nextLine(text string, i int) string {
	for i < len(text) {
		end := lineEnd(text, i+1, false)
		if line := text[i+1 : end]; strings.TrimSpace(line) != "" {
			return line
		}
		i = end
	}
	return ""
}

// lineCarry is what a line too long for one piece of the text carries to the next: a password or key's value that isn't
// over (value; begun: its first sign was read; end: the sign that ends it, 0 for its line's end), and an address on the
// line before (address).
type lineCarry struct {
	value, begun bool
	end          byte
	address      bool
}

// hideSecretValues blanks in hidden the value of each setting that chunk names for a password or key, to the end of its
// quotes or line, but for the addresses written with http:// in it, and lists "an address" where one of another kind stood.
// hidden is chunk without its sign-ins (hideSignIns): that blanks the name too when the password has an "@" in it, so the
// names are looked for in chunk.
func hideSecretValues(chunk, hidden string, validJSON bool, c *lineCarry, set *addrSet) string {
	if !c.value && !fileSecretNameRe.MatchString(chunk) {
		return hidden
	}
	b, inURL := []byte(hidden), make([]bool, len(chunk))
	for _, u := range fileURLRe.FindAllStringIndex(chunk, -1) {
		for k := u[0]; k < u[1]; k++ {
			inURL[k] = true
		}
	}
	hide := func(from int) int { // from: where the value, or what is left of it, starts
		if !c.begun && from < len(chunk) {
			c.begun, c.end = true, 0
			if q := chunk[from]; q == '"' || q == '\'' && !validJSON {
				c.end = q
				from++
			} else if q == '[' && validJSON {
				c.end = ']'
			}
		}
		i := from
		if c.end == 0 {
			i = lineEnd(chunk, from, validJSON)
		}
		for c.end != 0 && i < len(chunk) && chunk[i] != '\n' && chunk[i] != '\r' {
			if chunk[i] == '\\' || chunk[i] == c.end && c.end != ']' && i+1 < len(chunk) && chunk[i+1] == c.end {
				i++ // a quote inside it: \" or ""
			} else if chunk[i] == c.end {
				break
			}
			i++
		}
		i = min(i, len(chunk))
		c.value = i == len(chunk)
		found, value := false, b[from:i]
		for _, loc := range fileHostRe.FindAllIndex(value, -1) {
			_, ok := hostToken(value, loc[0], loc[1])
			found = found || ok && !inURL[from+loc[0]]
		}
		if found {
			set.couldntRead(unnamedAddress)
		}
		for k := from; k < i; k++ {
			if !inURL[k] {
				b[k] = ' '
			}
		}
		return i
	}
	at := 0
	if c.value {
		at = hide(0)
	}
	for at < len(chunk) {
		m := fileSecretNameRe.FindStringIndex(chunk[at:])
		if m == nil {
			break
		}
		name := at + m[0]
		at += m[1]
		if !inURL[name] { // part of an address is no setting
			c.begun = false
			at = hide(at)
		}
	}
	return string(b)
}

// afterAddresses is where, in chunk, a name stands on a line after an address written with http:// (in valid JSON: in
// its quoted text): each from and to, in order.
func afterAddresses(chunk string, validJSON bool, c *lineCarry) [][2]int {
	var out [][2]int
	from := func(i int) {
		to := lineEnd(chunk, i, validJSON)
		out = append(out, [2]int{i, to})
		c.address = to == len(chunk)
	}
	if c.address {
		from(0)
	}
	for _, u := range fileURLRe.FindAllStringIndex(chunk, -1) {
		if len(out) == 0 || u[1] > out[len(out)-1][1] {
			from(u[1])
		}
	}
	return out
}

// maybeSecret: the name at i of the piece being read stands after an address on its line (set.after), and is no IP
// address or home name (nas.lan), so it may be a user name or a password.
func (s *addrSet) maybeSecret(i int, host string) bool {
	for len(s.after) > 0 && s.after[0][1] <= i {
		s.after = s.after[1:]
	}
	if len(s.after) == 0 || i < s.after[0][0] || hasHomeSuffix(host) {
		return false
	}
	_, err := netip.ParseAddr(host)
	return err != nil
}
