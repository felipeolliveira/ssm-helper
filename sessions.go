package main

import (
	"fmt"
	"strings"
	"time"

	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/felipeolliveira/ssm-helper/internal/env"
	"github.com/felipeolliveira/ssm-helper/internal/msg"
)

const sessionCheckEvery = time.Minute

// watchSessions checks the SSO sessions of the active environment, so the
// user can sign in again before a tunnel drops and cannot reconnect. The
// screen reads the statuses again on each check.
func (a *App) watchSessions() {
	warned := map[string]bool{}
	for {
		select {
		case <-time.After(sessionCheckEvery):
		case <-a.ctx.Done():
			return
		}
		current := a.currentEnv()
		if current == nil {
			continue
		}
		for _, m := range sessionWarnings(current.Profiles, a.ProfileStatuses(), warned, time.Now()) {
			a.logf("sso", m)
			a.notifyTunnel("SSO", m)
		}
		wruntime.EventsEmit(a.ctx, eventSSOStatus)
	}
}

// sessionWarnings returns one message per SSO session that ends soon and was
// not warned about yet. Profiles with the same start URL share the session.
func sessionWarnings(profiles []env.Profile, statuses []ProfileStatus, warned map[string]bool, now time.Time) []msg.Message {
	byName := map[string]ProfileStatus{}
	for _, st := range statuses {
		byName[st.Name] = st
	}
	names := map[string][]string{}
	ends := map[string]time.Time{}
	var order []string
	for _, p := range profiles {
		st := byName[p.Name]
		expires, err := time.Parse(time.RFC3339, st.ExpiresAt)
		if !st.NeedsLogin || err != nil || !expires.After(now) {
			continue
		}
		key := p.SSOURL + " " + st.ExpiresAt
		if warned[key] {
			continue
		}
		if names[key] == nil {
			order = append(order, key)
			ends[key] = expires
		}
		names[key] = append(names[key], p.Name)
	}
	var messages []msg.Message
	for _, key := range order {
		warned[key] = true
		minutes := int(ends[key].Sub(now).Minutes())
		messages = append(messages, msg.New(msg.SSOExpiring, "minutes", fmt.Sprint(max(minutes, 1)), "profiles", strings.Join(names[key], ", ")))
	}
	return messages
}
