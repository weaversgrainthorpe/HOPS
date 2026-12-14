package api

// The import result's own sentences, from the admin's side (Ruling R29; review 3.6c list r10, R10-1 … R10-7).

// quotedAt is each name in double quotes, followed by its address note (at[i], "" for none).
func quotedAt(names, at []string) []string {
	out := quoted(names)
	for i := range out {
		if i < len(at) {
			out[i] += at[i]
		}
	}
	return out
}
