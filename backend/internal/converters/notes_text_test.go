package converters

// texts is each note's words, for the tests that read them.
func texts(notes []Note) []string {
	out := make([]string, 0, len(notes))
	for _, n := range notes {
		out = append(out, n.Text)
	}
	return out
}

// noteLines is a converter's notes, or their words (convertFixture's).
type noteLines interface{ ~[]string | ~[]Note }

// linesOf is the words of notes, whichever form they are in.
func linesOf[T noteLines](notes T) []string {
	switch v := any(notes).(type) {
	case []Note:
		return texts(v)
	case []string:
		return v
	}
	return nil
}
