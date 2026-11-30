package store

import "strings"

// Small rules about old addresses, each written once (batch-2 review W14).

// isDataAddress: s is a picture kept inside the data (a data: address).
func isDataAddress(s string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(s)), "data:")
}

// pathOf is an address without its ?… or #… ending (the file a browser fetched).
func pathOf(address string) string {
	a := strings.TrimSpace(address)
	if i := strings.IndexAny(a, "?#"); i >= 0 {
		a = a[:i]
	}
	return a
}

// oldFolderFile is the file of HOPS's old icons or backgrounds folder an address names ("/icons/a.png" is
// "icons/a.png", its path in the data folder), without its ?… or #… ending; false for any other address.
func oldFolderFile(address string) (rel string, ok bool) {
	a := pathOf(address)
	for _, dir := range []string{oldIconsDir, oldBackgroundsDir} {
		if name, cut := strings.CutPrefix(a, "/"+dir+"/"); cut && name != "" && !strings.ContainsAny(name, `/\`) {
			return dir + "/" + name, true
		}
	}
	return "", false
}

// The removed-pictures reasons (RemovalReasons) the conversion gives by name.
const (
	removalMissing    = "missing"
	removalNotPicture = "not-picture"
	removalTooBig     = "too-big"
	removalOther      = "other"
	removalSiteError  = "site-error"
	removalUnreached  = "unreached"
	removalTimeout    = "timeout"
	removalSave       = "save"
)

// unusableRemoval is the removed-pictures reason and detail for a picture HOPS couldn't use, from the change's
// reason: the one mapping between the two (the lists' pictures and the dashboards' alike).
func unusableRemoval(changeReason string) (reason, detail string) {
	switch changeReason {
	case reasonTooBig:
		return removalTooBig, ""
	case reasonNotAddress:
		return removalNotPicture, notAddressDetail
	case reasonEmptyFile:
		return removalNotPicture, "an empty file"
	}
	return removalNotPicture, ""
}

// The backups' reasons (BackupReasons) the conversion gives by name.
const (
	backupStartup       = "startup"
	backupBeforeSave    = "before-save"
	backupByYou         = "by-you"
	backupAdded         = "added"
	backupBeforeRestore = "before-restore"
	backupBeforeReset   = "before-factory-reset"
	backupBeforeUpgrade = "before-upgrade"
)
