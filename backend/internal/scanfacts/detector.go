package scanfacts

import "strconv"

// YoursPrefix starts a pointer at one of the admin's own rows ("yours:<id>"): a detector, icon or category.
const YoursPrefix = "yours:"

// YoursRef is the pointer at the admin's own row with id id.
func YoursRef(id int64) string { return YoursPrefix + strconv.FormatInt(id, 10) }

// Detector is one detector's definition, as the tables hold it: one of yours, or a built-in you changed.
type Detector struct {
	ID          int64  // set when read or saved
	BuiltinKey  string // the built-in it is a changed copy of; "" for yours
	Changed     bool   // read: holds its own definition (always, for one of yours)
	Name        string
	Description string
	// Icon and Category are pointers, as the wire tree names them: "" nothing chosen, "none" No icon (icon
	// only), a built-in key ("mdi:home"; a category's slug), or "yours:<id>".
	Icon       string
	Category   string // "" = Other
	URLPath    string
	Confidence string
	Enabled    bool
	Ports      []int
	Rules      map[string][]string // by DetectorRuleKinds, each list in its order; absent = none
	BasedOn    string              // read: a changed built-in's fingerprint when it was changed
	// OutOfDate (read): a changed built-in whose built-in has changed since, or that this HOPS doesn't have.
	OutOfDate bool
	// Unknown (read): a changed built-in this HOPS doesn't have (from a newer release): shown, never dropped.
	Unknown   bool
	CreatedAt int64
	UpdatedAt int64
}

// Ref is how a result names the detector: "yours:<id>" for one of yours, the built-in's key for a changed one.
func (d Detector) Ref() string {
	if d.BuiltinKey != "" {
		return d.BuiltinKey
	}
	return YoursRef(d.ID)
}

// A detector's rule lists (Detector.Rules; store.DetectorRuleKinds).
const (
	RulePath          = "path"
	RuleBodyContains  = "body-contains"
	RuleTitleContains = "title-contains"
	RuleHeaderKey     = "header-key"
	RuleBodyPattern   = "body-pattern"
	RuleTitlePattern  = "title-pattern"
	RuleHeaderPattern = "header-pattern"
	RuleCertName      = "cert-name"
	RuleCertPattern   = "cert-pattern"
)

// DetectorRuleKinds is every rule list, in the order above.
var DetectorRuleKinds = []string{RulePath, RuleBodyContains, RuleTitleContains, RuleHeaderKey, RuleBodyPattern,
	RuleTitlePattern, RuleHeaderPattern, RuleCertName, RuleCertPattern}
