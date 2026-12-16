package main

import (
	"reflect"
	"testing"

	"github.com/felipeolliveira/ssm-helper/internal/env"
	"github.com/felipeolliveira/ssm-helper/internal/msg"
	"github.com/felipeolliveira/ssm-helper/internal/settings"
)

func TestTrayTargets(t *testing.T) {
	current := &env.Env{Targets: []env.Target{{Name: "web"}, {Name: "db"}, {Name: "api"}}}
	states := map[string]TunnelState{}
	for _, st := range []TunnelState{
		{Env: "qa", Target: "web", Status: StatusConnected},
		{Env: "qa", Target: "db", Status: StatusConnecting},
		{Env: "qa", Target: "api", Status: StatusError},
		{Env: "prod", Target: "web", Status: StatusConnected},
		{Env: env.DefaultName, Target: "old", Status: StatusConnected},
		{Env: "prod", Target: "db", Status: StatusIdle},
	} {
		states[tunnelKey(st.Env, st.Target)] = st
	}
	want := []trayTarget{
		{env: "qa", target: "web", label: "web", on: true},
		{env: "qa", target: "db", label: "db (connecting)", on: true},
		{env: "qa", target: "api", label: "api"},
		{env: "", target: "old", label: "default / old", on: true},
		{env: "prod", target: "web", label: "prod / web", on: true},
	}
	if got := trayTargets(current, "qa", states, loadDictionary("en")); !reflect.DeepEqual(got, want) {
		t.Errorf("trayTargets:\n got %+v\nwant %+v", got, want)
	}
	// An environment with problems has no current targets, only open tunnels
	if got := trayTargets(nil, "qa", states, loadDictionary("en")); len(got) != 4 {
		t.Errorf("without a valid environment: %+v", got)
	}
}

func TestDictionary(t *testing.T) {
	for _, lang := range settings.Languages {
		d := loadDictionary(lang)
		for _, key := range []string{"open", "quit", "connecting"} {
			if d.UI.Tray[key] == "" {
				t.Errorf("%s: no text for tray.%s", lang, key)
			}
		}
	}
	m := msg.New(msg.TunnelActive, "port", "8443")
	if got, want := loadDictionary("pt-BR").message(m), "Túnel ativo em localhost:8443"; got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
	if loadDictionary("").tray("quit") != "Quit" || loadDictionary("xx").tray("quit") != "Quit" {
		t.Error("unknown languages should fall back to English")
	}
}

func TestCloseDecision(t *testing.T) {
	for _, tt := range []struct {
		name                            string
		action                          string
		quitting, trayReady, unanswered bool
		want                            string
	}{
		{"asks", settings.CloseAsk, false, true, false, settings.CloseAsk},
		{"stays in the tray", settings.CloseTray, false, true, false, settings.CloseTray},
		{"quits", settings.CloseQuit, false, true, false, settings.CloseQuit},
		{"quit from the tray menu or an update", settings.CloseTray, true, true, false, settings.CloseQuit},
		{"no tray icon", settings.CloseTray, false, false, false, settings.CloseQuit},
		{"no tray icon to ask about", settings.CloseAsk, false, false, false, settings.CloseQuit},
		{"screen not answering", settings.CloseAsk, false, true, true, settings.CloseQuit},
	} {
		if got := closeDecision(tt.action, tt.quitting, tt.trayReady, tt.unanswered); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}
