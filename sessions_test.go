package main

import (
	"testing"
	"time"

	"github.com/felipeolliveira/ssm-helper/internal/env"
	"github.com/felipeolliveira/ssm-helper/internal/msg"
)

func TestSessionWarnings(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	at := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339) }
	profiles := []env.Profile{
		{Name: "qa", SSOURL: "a"}, {Name: "dev", SSOURL: "a"},
		{Name: "renews", SSOURL: "b"}, {Name: "ended", SSOURL: "c"}, {Name: "never", SSOURL: "d"},
	}
	statuses := []ProfileStatus{
		{Name: "qa", NeedsLogin: true, ExpiresAt: at(12 * time.Minute)},
		{Name: "dev", NeedsLogin: true, ExpiresAt: at(12 * time.Minute)},
		{Name: "renews", LoggedIn: true, ExpiresAt: at(12 * time.Minute)},
		{Name: "ended", NeedsLogin: true, ExpiresAt: at(-time.Minute)},
		{Name: "never", NeedsLogin: true},
	}
	warned := map[string]bool{}
	got := sessionWarnings(profiles, statuses, warned, now)
	if len(got) != 1 || got[0].Code != msg.SSOExpiring || got[0].Params["minutes"] != "12" || got[0].Params["profiles"] != "qa, dev" {
		t.Fatalf("warnings = %+v", got)
	}
	if again := sessionWarnings(profiles, statuses, warned, now.Add(time.Minute)); len(again) != 0 {
		t.Errorf("warned twice: %+v", again)
	}
	// The session after a new login is another one
	statuses[0].ExpiresAt, statuses[1].ExpiresAt = at(8*time.Hour), at(8*time.Hour)
	if next := sessionWarnings(profiles, statuses, warned, now.Add(8*time.Hour-10*time.Minute)); len(next) != 1 {
		t.Errorf("warnings of the next session = %+v", next)
	}
}
