package api

import (
	"strings"

	"github.com/weaversgrainthorpe/HOPS/internal/iconnames"
)

// iconNameProblem says why an icon name (a tab's, folder's or tile's "icon") can't be used, or "" when
// it can (or is empty). Task 166 (owner's ruling): only the icon sets HOPS includes (iconnames.Prefixes:
// Material Design Icons, Simple Icons, Font Awesome and Iconoir, every one sent by HOPS itself) are ever
// drawn by name; any other Iconify set would be fetched from a third party, so it is refused.
func iconNameProblem(name string) string {
	s := strings.TrimSpace(name)
	if s == "" {
		return ""
	}
	prefix, rest, ok := strings.Cut(s, ":")
	if ok && rest != "" {
		for _, p := range iconnames.Prefixes {
			if prefix == p {
				return ""
			}
		}
	}
	return iconSetsWords
}

// iconSetsWords is why another icon name can't be used, and which can.
const iconSetsWords = "it isn't from an icon set HOPS includes; only names starting mdi: (Material Design Icons), " +
	"simple-icons: (Simple Icons), fa6-solid:, fa6-regular: or fa6-brands: (Font Awesome), or iconoir: (Iconoir) can be used"
