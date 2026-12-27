//go:build !linux

package selfinstall

// OS is this computer. Only Linux is covered.
func OS(Layout, func(string)) (Computer, error) { return nil, ErrNotCovered }

// OpenTerminal and OwnAddress are for a computer that OS covers.
func OpenTerminal() (Terminal, error) { return nil, nil }
func OwnAddress() string              { return "" }
