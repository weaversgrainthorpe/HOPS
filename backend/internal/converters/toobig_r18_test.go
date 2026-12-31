package converters

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// Review 3.6c list r17, R17-1: which of the import's limits a file is over, so the refusal ends with what to do about
// that one (the api chooses the ending from it).

func TestTooBigSaysWhichLimit(t *testing.T) {
	deepJSON := strings.Repeat("[", MaxImportDepth+1) + strings.Repeat("]", MaxImportDepth+1)
	deepYAML := "a: " + strings.Repeat("[", MaxImportDepth+1) + strings.Repeat("]", MaxImportDepth+1) + "\n"
	manyJSON := "[" + strings.Repeat("1,", MaxImportNodes) + "1]"
	tags := make([]string, MaxImportTagsPerApp+1)
	for i := range tags {
		tags[i] = fmt.Sprintf("%q", fmt.Sprintf("tag%d", i))
	}
	heimdall := `[{"title":"Plex","url":"https://plex.example","tags":[` + strings.Join(tags, ",") + `]}]`
	_, _, appErr := ConvertFromHeimdall([]byte(heimdall))
	for _, c := range []struct {
		name string
		err  error
		want TooBigKind
	}{
		{"JSON nested too deep", CheckImportLimits([]byte(deepJSON)), TooBigDepth},
		{"YAML nested too deep", CheckImportLimits([]byte(deepYAML)), TooBigDepth},
		{"too many values", CheckImportLimits([]byte(manyJSON)), TooBigSize},
		{"a Heimdall app in too many tags", appErr, TooBigHeimdall},
	} {
		if !errors.Is(c.err, ErrImportTooLarge) {
			t.Fatalf("%s: want refused, got %v", c.name, c.err)
		}
		if got := TooBigKindOf(fmt.Errorf("wrapped: %w", c.err)); got != c.want {
			t.Errorf("%s: kind %v, want %v", c.name, got, c.want)
		}
	}
	if got := TooBigKindOf(errors.New("other")); got != TooBigSize {
		t.Errorf("another error: %v", got)
	}
}
