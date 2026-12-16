package main

import (
	_ "embed"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"fyne.io/systray"

	"github.com/felipeolliveira/ssm-helper/internal/msg"
)

//go:embed build/windows/icon.ico
var trayIcon []byte

// trayMaxTargets is how many targets fit in the menu; the window has them all.
const trayMaxTargets = 40

// tray is the icon next to the clock. The menu items are created once and then
// changed, shown and hidden: removing them while the menu is open is not safe
// in the library.
type tray struct {
	mu      sync.Mutex
	up      bool
	menu    trayMenu
	open    *systray.MenuItem
	quit    *systray.MenuItem
	targets []*systray.MenuItem
}

// start adds the icon. Its window and messages belong to a single thread.
func (tr *tray) start(a *App) {
	go func() {
		runtime.LockOSThread()
		systray.Run(func() { tr.build(a) }, nil)
	}()
}

func (tr *tray) build(a *App) {
	// The library only reads icons from files
	icon := filepath.Join(a.dataDir, "tray.ico")
	err := os.WriteFile(icon, trayIcon, 0o600)
	if err == nil {
		err = systray.SetIconFromFilePath(icon)
	}
	if err != nil {
		// Without an icon the window could not come back, so closing it closes the app
		a.logf("tray", msg.From(msg.Wrap(msg.TrayFailed, err)))
		return
	}
	systray.SetOnTapped(func() { go a.showWindow() })

	tr.mu.Lock()
	tr.open = systray.AddMenuItem("SSM Helper", "")
	systray.AddSeparator()
	for i := range trayMaxTargets {
		item := systray.AddMenuItemCheckbox("", "", false)
		item.Hide()
		tr.targets = append(tr.targets, item)
		go func() {
			for range item.ClickedCh {
				tr.mu.Lock()
				var clicked trayTarget
				if i < len(tr.menu.targets) {
					clicked = tr.menu.targets[i]
				}
				tr.mu.Unlock()
				if clicked.target != "" {
					a.toggleFromTray(clicked)
				}
			}
		}()
	}
	systray.AddSeparator()
	tr.quit = systray.AddMenuItem("Quit", "")
	tr.up = true
	tr.mu.Unlock()

	go func() {
		for range tr.open.ClickedCh {
			a.showWindow()
		}
	}()
	go func() {
		for range tr.quit.ClickedCh {
			a.quit()
		}
	}()
	a.refreshTray()
}

func (tr *tray) stop() {
	if tr.ready() {
		systray.Quit()
	}
}

func (tr *tray) ready() bool {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	return tr.up
}

func (tr *tray) update(m trayMenu) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if !tr.up {
		return
	}
	if m.tooltip != tr.menu.tooltip {
		systray.SetTooltip(m.tooltip)
	}
	if m.open != tr.menu.open {
		tr.open.SetTitle(m.open)
	}
	if m.quit != tr.menu.quit {
		tr.quit.SetTitle(m.quit)
	}
	for i, item := range tr.targets {
		var old, now trayTarget
		if i < len(tr.menu.targets) {
			old = tr.menu.targets[i]
		}
		if i < len(m.targets) {
			now = m.targets[i]
		}
		if old == now {
			continue
		}
		if now.target == "" {
			item.Hide()
			continue
		}
		if now.on {
			item.Check()
		} else {
			item.Uncheck()
		}
		item.SetTitle(now.label)
		item.Show()
	}
	tr.menu = m
}
