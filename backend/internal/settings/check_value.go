package settings

import "fmt"

// CheckValue is the one check of a setting's value, in plain words: the value as it is kept
// (normalised: a domain lower-cased, say), or the refusal. The settings row (store.SetSetting), a
// dashboard's own value and the upgrade all run it, so a value is refused everywhere with the same
// words. Syslog has no On/Off to check: sending is On exactly while a server is saved (the store's rule).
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

// CheckList is the one check of a list setting's entries, as they are kept (one row each): the trusted proxies, each
// an address with a range, and Other names for HOPS, each a name. The refusal is in plain words; any other setting is refused (the
// certificates for syslog are checked by syslogsend.ParseCerts).
func CheckList(key string, list []string) error {
	def, ok := defByKey[key]
	if !ok {
		return fmt.Errorf("unknown setting key %q", key)
	}
	switch def.Type {
	case "cidr_list":
		return checkCIDRs(list)
	case "host_list":
		return checkHostNames(list)
	}
	return fmt.Errorf("setting %q isn't a list of addresses or names", key)
}
