// Package counted writes a count in HOPS's one number style (tenet 12): digits grouped in threes with commas
// ("1,234"), as the page's formatCount writes it, and a counted noun with its own word for one and for several
// ("1 tile", "1,500 tiles"), as the page's countWords does. Every message a reader sees counts through it; it is the
// one copy (review 3.6c list r4, R4-5), kept in a package of its own so that every other package can use it.
package counted

import "strconv"

// Text is n in the one number style: "7", "1,500", "-1,500".
func Text(n int) string {
	if n < 0 {
		return "-" + Text(-n)
	}
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// Words is n with one (when n is 1) or many after it: "1 tile", "0 tiles", "1,500 tiles". one and many may run on
// into the rest of the sentence ("1 backup has", "3 backups have"), so the verb agrees with the count.
func Words(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return Text(n) + " " + many
}
