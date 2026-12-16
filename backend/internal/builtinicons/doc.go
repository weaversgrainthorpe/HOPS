// Package builtinicons holds HOPS's own icon lists and rules, written once: the icon categories HOPS ships
// (BuiltInIconCategories), HOPS's picks (BuiltInIconPicks), and the rules that put each app icon HOPS ships (a
// Dashboard Icons logo) in a category and give it its name (BuiltInAppIcon, IconDisplayName), with the test that
// says whether an older HOPS's icons row is still as HOPS made it (AppIconUntouched). The store's built-in catalogue
// and its upgrade read them from here, never from a copy. A leaf: it imports nothing of HOPS's but the embedded
// assets, so the store and the old database package (until it goes) both use it.
package builtinicons
