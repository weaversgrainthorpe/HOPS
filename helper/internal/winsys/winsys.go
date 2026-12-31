// Package winsys is where Windows keeps its own programs that the HOPS helper
// starts. They are always named by their full place under the folder Windows
// itself gives (Dir), never looked for in the search path or taken from an
// environment variable, which others may have changed.
package winsys

import "strings"

// Cmd is cmd.exe in the system folder dir.
func Cmd(dir string) string { return join(dir, "cmd.exe") }

// Schtasks is the Task Scheduler's program in the system folder dir.
func Schtasks(dir string) string { return join(dir, "schtasks.exe") }

// PowerShell is Windows PowerShell in the system folder dir.
func PowerShell(dir string) string { return join(dir, `WindowsPowerShell\v1.0\powershell.exe`) }

func join(dir, name string) string { return strings.TrimRight(dir, `\`) + `\` + name }
