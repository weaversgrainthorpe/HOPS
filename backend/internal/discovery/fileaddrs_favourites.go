package discovery

// Favourite is one favourite of a favourites file that isn't a website (phase 3.7c d2): a bookmarklet, one of the
// browser's own pages or lists, a file, another kind of address, or one with no address HOPS can read. Name is how
// it is listed: its title in double quotes when short, else "a favourite"; Why its reason (scanfacts'
// FileFavourite…); Scheme, for FileFavouriteOther only, how its address starts ("mailto:").
type Favourite struct {
	Name, Why, Scheme string
}

// indexFold is the first index of sub in s, ignoring ASCII case, or -1. It makes no copy of s (a file may be 200 MB).
func indexFold(s, sub string) int {
	n := len(sub)
	if n == 0 {
		return 0
	}
	first := lower(sub[0])
	for i := 0; i+n <= len(s); i++ {
		if lower(s[i]) != first {
			continue
		}
		j := 1
		for j < n && lower(s[i+j]) == lower(sub[j]) {
			j++
		}
		if j == n {
			return i
		}
	}
	return -1
}
