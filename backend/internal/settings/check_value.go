package settings

import "fmt"

// CheckValue is the one check of a setting's value, in plain words: the value as it is kept
// (normalised: a domain lower-cased, say), or the refusal. The settings row (store.SetSetting), a
// dashboard's own value and the upgrade all run it, so a value is refused everywhere with the same
// words. Syslog's On/Off has no check against its server here: sending is On exactly while a server
// is saved (the store's rule).
func CheckValue(key, value string) (string, error) {
	def, ok := defByKey[key]
	if !ok {
		return "", fmt.Errorf("unknown setting key %q", key)
	}
	value = normalise(def, value)
	if err := validate(def, value); err != nil {
		return "", err
	}
	return value, nil
}
