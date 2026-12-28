package selfinstall

// OS is this computer. Windows isn't covered.
func OS(Layout, func(string)) (Sys, error) { return nil, ErrNotCovered }

// OpenTerminal and OwnAddress are for a computer that OS covers.
func OpenTerminal() (Terminal, error) { return nil, nil }
func OwnAddress() string              { return "" }
