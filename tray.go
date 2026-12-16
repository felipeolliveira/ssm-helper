package main

import (
	"context"
	"slices"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/felipeolliveira/ssm-helper/internal/env"
	"github.com/felipeolliveira/ssm-helper/internal/msg"
	"github.com/felipeolliveira/ssm-helper/internal/settings"
)

// trayTarget is a target in the tray menu. Clicking it connects or disconnects.
type trayTarget struct {
	env, target string
	label       string
	on          bool // connected or connecting
}

type trayMenu struct {
	tooltip, open, quit string
	targets             []trayTarget
}

// trayTargets lists the targets of the active environment, in its order, and
// then the open tunnels of the other environments.
func trayTargets(current *env.Env, active string, states map[string]TunnelState, d dictionary) []trayTarget {
	on := func(st TunnelState) bool {
		return st.Status == StatusConnected || st.Status == StatusConnecting || st.Status == StatusLogin
	}
	label := func(name string, st TunnelState) string {
		if st.Status == StatusConnecting || st.Status == StatusLogin {
			return name + " (" + d.tray("connecting") + ")"
		}
		return name
	}
	var items []trayTarget
	listed := map[string]bool{}
	if current != nil {
		for _, t := range current.Targets {
			key := tunnelKey(active, t.Name)
			listed[key] = true
			items = append(items, trayTarget{env: active, target: t.Name, label: label(t.Name, states[key]), on: on(states[key])})
		}
	}
	var others []string
	for key, st := range states {
		if !listed[key] && on(st) {
			others = append(others, key)
		}
	}
	slices.Sort(others)
	for _, key := range others {
		st := states[key]
		name := st.Env
		if name == env.DefaultName {
			name = "default"
		}
		items = append(items, trayTarget{env: st.Env, target: st.Target, label: label(name+" / "+st.Target, st), on: true})
	}
	return items
}

func (a *App) dictionary() dictionary {
	a.mu.Lock()
	lang := a.settings.Language
	a.mu.Unlock()
	return loadDictionary(lang)
}

// refreshTray shows the current targets and tunnels in the tray menu.
func (a *App) refreshTray() {
	d := a.dictionary()
	a.mu.Lock()
	targets := trayTargets(a.current, a.settings.ActiveEnv, a.states, d)
	a.mu.Unlock()
	a.tray.update(trayMenu{tooltip: "SSM Helper", open: d.tray("open"), quit: d.tray("quit"), targets: targets})
}

// toggleFromTray connects or disconnects a target clicked in the tray menu.
func (a *App) toggleFromTray(t trayTarget) {
	if t.on {
		a.Disconnect(t.env, t.target)
		return
	}
	a.mu.Lock()
	openChrome := a.settings.OpenChromeOnConnect
	active := a.settings.ActiveEnv
	a.mu.Unlock()
	if t.env != active {
		return // the environment changed while the menu was open
	}
	if err := a.Connect(t.target, openChrome); err != nil {
		a.logf(t.target, msg.From(err))
		a.showWindow()
	}
}

func (a *App) showWindow() {
	if a.ctx != nil {
		wruntime.WindowShow(a.ctx)
	}
}

// closeDecision is what to do when the window is about to close. Without the
// tray icon the window could not come back, so the app closes. It also closes
// when a question is still unanswered by the screen, which then is not working:
// otherwise there would be no way to close the app.
func closeDecision(action string, quitting, trayReady, unanswered bool) string {
	if quitting || !trayReady || (action == settings.CloseAsk && unanswered) {
		return settings.CloseQuit
	}
	return action
}

// beforeClose decides what closing the window does. Wails also calls it when
// the app itself quits.
func (a *App) beforeClose(ctx context.Context) (prevent bool) {
	a.mu.Lock()
	decision := closeDecision(a.settings.CloseAction, a.quitting, a.tray.ready(), a.closeAsked)
	a.closeAsked = decision == settings.CloseAsk
	a.mu.Unlock()
	switch decision {
	case settings.CloseTray:
		wruntime.WindowHide(ctx)
		return true
	case settings.CloseAsk:
		go func() {
			a.showWindow() // it can be closed from the taskbar while minimized
			wruntime.EventsEmit(ctx, eventCloseAsk)
		}()
		return true
	}
	return false
}

// CloseAskShown tells that the screen is showing the question of eventCloseAsk.
func (a *App) CloseAskShown() {
	a.mu.Lock()
	a.closeAsked = false
	a.mu.Unlock()
}

// CloseWindow does what the user answered: settings.CloseTray or
// settings.CloseQuit. With remember, it is not asked again.
func (a *App) CloseWindow(action string, remember bool) {
	if action != settings.CloseTray && action != settings.CloseQuit {
		return
	}
	if remember {
		a.SetCloseAction(action)
	}
	if action == settings.CloseQuit {
		a.quit()
		return
	}
	wruntime.WindowHide(a.ctx)
}

// quit closes the app even when closing the window only hides it.
func (a *App) quit() {
	a.mu.Lock()
	a.quitting = true
	a.mu.Unlock()
	wruntime.Quit(a.ctx)
}

// notifyTunnel tells about a tunnel that stopped without the user asking.
func (a *App) notifyTunnel(target string, m msg.Message) {
	a.mu.Lock()
	enabled := a.settings.Notifications
	a.mu.Unlock()
	if enabled {
		a.sendNotification(target, a.dictionary().message(m))
	}
}

func (a *App) sendNotification(title, body string) {
	if a.ctx == nil || !wruntime.IsNotificationAvailable(a.ctx) {
		return
	}
	a.notifyOnce.Do(func() {
		a.notifyErr = wruntime.InitializeNotifications(a.ctx)
		// Clicking a notification brings the window back
		wruntime.OnNotificationResponse(a.ctx, func(wruntime.NotificationResult) { a.showWindow() })
	})
	err := a.notifyErr
	if err == nil {
		err = wruntime.SendNotification(a.ctx, wruntime.NotificationOptions{ID: title, Title: title, Body: body})
	}
	if err != nil {
		a.logf("notification", msg.From(msg.Wrap(msg.NotificationFailed, err)))
	}
}
