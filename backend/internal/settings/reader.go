package settings

// Reader is how HOPS's code reads the settings in use: the value in effect (what the admin chose,
// else the running HOPS's default), from the copy the settings service keeps in memory, so a read
// never touches the database and never fails. The service is store.LiveSettings (the one settings
// row); the packages the store itself imports (configdoc, discovery) and status take this interface.
//
// A key that isn't a setting with a value of that kind is a fault in HOPS's code, never a quiet 0 or
// "": Text, Int and Bool panic on it, and a test calls every key HOPS's code reads
// (api.TestEverySettingReadHasAColumn), so that can't happen in the field.
type Reader interface {
	// Text is the value in effect as text ("info", "all", "true", "8080"; "" for an empty one).
	Text(key string) string
	// Int is a number setting's value in effect.
	Int(key string) int
	// Bool is a yes/no setting's value in effect.
	Bool(key string) bool
	// Subscribe has fn called after every save that changed key's value in effect (not before the
	// save is stored, and not when a save left it as it was). fn reads the new value itself.
	Subscribe(key string, fn func())
}

// Lookup is one setting's definition.
func Lookup(key string) (Definition, bool) {
	d, ok := defByKey[key]
	return d, ok
}

// IsList: key is one of the three settings kept as a list of its own (the trusted proxy addresses, Other names
// for HOPS, the certificates for syslog), not as one value. A Reader can follow one (Subscribe), never read it as a value.
func IsList(key string) bool {
	return key == KeyProxyTrustedCIDRs || key == KeySyslogCertificate || key == KeyServerOtherNames
}

// HasValue: key is a setting a Reader answers with Text, Int or Bool: every setting except the three lists
// and syslog's old On/Off (sending is On exactly while a server is saved, so it holds no value of its own).
func HasValue(key string) bool {
	_, ok := defByKey[key]
	return ok && !IsList(key) && key != KeySyslogEnabled
}
