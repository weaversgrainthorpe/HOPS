// Package autostart starts the HOPS helper at login, for this account only,
// with no admin rights:
//   - Windows: a value in HKCU\Software\Microsoft\Windows\CurrentVersion\Run.
//   - Linux: a systemd --user unit tied to graphical-session.target when the
//     session has one (GNOME, KDE Plasma), else an XDG autostart .desktop
//     file, which every desktop runs with the session's DISPLAY.
//
// Start runs the installed helper now, the same way login will.
package autostart

// unitName is the systemd --user unit, and the base name of the other
// entries.
const unitName = "hops-helper.service"
