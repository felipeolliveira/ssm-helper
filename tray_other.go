//go:build !windows

package main

// tray is only available on Windows; elsewhere closing the window closes the app.
type tray struct{}

func (*tray) start(*App)      {}
func (*tray) stop()           {}
func (*tray) ready() bool     { return false }
func (*tray) update(trayMenu) {}
