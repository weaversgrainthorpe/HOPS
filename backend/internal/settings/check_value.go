package settings

import "fmt"

// CheckValue is the one check of a setting's value, in plain words: the value as it is kept
// (normalised: a domain lower-cased, say), or the refusal. Set and Validate run it; so does the
// rework's settings row (store.SetSetting), so a value is refused there with exactly the words it is
// refused with here. It doesn't run Set's cross-check between syslog's On/Off and its server, which
// the settings row has no need of (decision 4: syslog is On exactly when a server is set).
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
