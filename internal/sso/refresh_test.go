package sso

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/felipeolliveira/ssm-helper/internal/env"
	"github.com/felipeolliveira/ssm-helper/internal/msg"
)

// fakeAWS answers the SSO requests instead of the network.
type fakeAWS func(*http.Request) (*http.Response, error)

func (f fakeAWS) Do(r *http.Request) (*http.Response, error) { return f(r) }

func respond(r *http.Request, status int, errorType, body string) *http.Response {
	h := http.Header{"Content-Type": {"application/json"}}
	if errorType != "" {
		h.Set("X-Amzn-ErrorType", errorType)
	}
	return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body)), Request: r}
}

var testProfile = env.Profile{
	Name: "admin", SSOURL: "https://example.awsapps.com/start", SSORegion: "us-east-1",
	AccountID: "111111111111", RoleName: "Admin",
}

// newTestManager has a cached token that expires after the given time and can be refreshed.
func newTestManager(t *testing.T, expiresIn time.Duration, client fakeAWS) *Manager {
	t.Helper()
	m := NewManager(t.TempDir(), nil)
	m.httpClient = client
	err := m.writeCache(&cachedToken{
		StartURL: testProfile.SSOURL, Region: testProfile.SSORegion,
		AccessToken: "old", ExpiresAt: time.Now().Add(expiresIn),
		RefreshToken: "refresh-1", ClientID: "id", ClientSecret: "secret",
		ClientSecretExpiresAt: time.Now().Add(24 * time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// Profiles with the same name in two environments, or edited in place, must
// not get each other's credentials.
func TestCredentialsAreNotSharedByProfileName(t *testing.T) {
	var requests atomic.Int32
	m := newTestManager(t, time.Hour, func(r *http.Request) (*http.Response, error) {
		requests.Add(1)
		q := r.URL.Query()
		return respond(r, 200, "", fmt.Sprintf(
			`{"roleCredentials":{"accessKeyId":"%s/%s","secretAccessKey":"s","sessionToken":"t","expiration":%d}}`,
			q.Get("account_id"), q.Get("role_name"), time.Now().Add(time.Hour).UnixMilli())), nil
	})
	otherAccount, otherRole, otherName := testProfile, testProfile, testProfile
	otherAccount.AccountID = "222222222222"
	otherRole.RoleName = "ReadOnly"
	otherName.Name = "renamed"

	for _, p := range []env.Profile{testProfile, otherAccount, otherRole, otherName} {
		creds, err := m.Credentials(context.Background(), p)
		if err != nil {
			t.Fatal(err)
		}
		if want := p.AccountID + "/" + p.RoleName; creds.AccessKeyID != want {
			t.Errorf("credentials of %s, want %s", creds.AccessKeyID, want)
		}
	}
	// The renamed profile gives the same access, so it uses the cache
	if n := requests.Load(); n != 3 {
		t.Errorf("%d requests, want 3", n)
	}
}

func TestRefreshErrors(t *testing.T) {
	apiError := func(status int, errorType string) fakeAWS {
		return func(r *http.Request) (*http.Response, error) { return respond(r, status, errorType, `{}`), nil }
	}
	for _, tt := range []struct {
		name   string
		client fakeAWS
		want   string
	}{
		{"offline", func(*http.Request) (*http.Response, error) { return nil, errors.New("no such host") }, msg.SSORefreshFailed},
		{"server error", apiError(500, "InternalServerException"), msg.SSORefreshFailed},
		{"throttled", apiError(400, "SlowDownException"), msg.SSORefreshFailed},
		{"blocked by a proxy", apiError(403, ""), msg.SSORefreshFailed},
		{"refresh token refused", apiError(400, "InvalidGrantException"), msg.SSOLoginExpired},
		{"client expired", apiError(401, "InvalidClientException"), msg.SSOLoginExpired},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := newTestManager(t, -time.Hour, tt.client)
			_, err := m.Credentials(context.Background(), testProfile)
			if code := msg.From(err).Code; code != tt.want {
				t.Fatalf("err = %v (%s), want %s", err, code, tt.want)
			}
			if got, want := errors.Is(err, ErrLoginRequired), tt.want == msg.SSOLoginExpired; got != want {
				t.Errorf("login required = %v, want %v", got, want)
			}
		})
	}
}

// Tunnels that reconnect together must refresh the session once, because the
// refresh token may be replaced by the first use.
func TestConcurrentRefreshRunsOnce(t *testing.T) {
	var requests atomic.Int32
	m := newTestManager(t, -time.Hour, func(r *http.Request) (*http.Response, error) {
		if requests.Add(1) > 1 {
			return respond(r, 400, "InvalidGrantException", `{}`), nil
		}
		time.Sleep(50 * time.Millisecond) // lets the others arrive
		return respond(r, 200, "", `{"accessToken":"new","expiresIn":3600,"refreshToken":"refresh-2"}`), nil
	})

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			token, err := m.token(context.Background(), testProfile)
			if err != nil {
				t.Errorf("token: %v", err)
			} else if token.AccessToken != "new" || token.RefreshToken != "refresh-2" {
				t.Errorf("token = %+v", token)
			}
		})
	}
	wg.Wait()
	if n := requests.Load(); n != 1 {
		t.Errorf("%d refreshes, want 1", n)
	}
}

// Disconnecting must not wait for the refresh of another tunnel.
func TestTokenStopsWaitingWhenCancelled(t *testing.T) {
	m := newTestManager(t, time.Hour, nil)
	unlock, err := m.lockToken(context.Background(), testProfile.SSOURL)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := m.token(ctx, testProfile); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestStatusNeedsLogin(t *testing.T) {
	refused := func(r *http.Request) (*http.Response, error) {
		return respond(r, 400, "InvalidGrantException", `{}`), nil
	}
	renewed := func(r *http.Request) (*http.Response, error) {
		return respond(r, 200, "", `{"accessToken":"new","expiresIn":3600}`), nil
	}
	offline := func(*http.Request) (*http.Response, error) { return nil, errors.New("no such host") }
	for _, tt := range []struct {
		name                 string
		expiresIn            time.Duration
		client               fakeAWS
		loggedIn, needsLogin bool
	}{
		{"far from the end", time.Hour, refused, true, false},
		{"ends soon", 10 * time.Minute, refused, true, true},
		{"ends soon and renews", 10 * time.Minute, renewed, true, false},
		{"ends soon and offline", 10 * time.Minute, offline, true, false},
		{"ended", -time.Hour, refused, false, true},
		{"ended and offline", -time.Hour, offline, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var requests atomic.Int32
			m := newTestManager(t, tt.expiresIn, func(r *http.Request) (*http.Response, error) {
				requests.Add(1)
				return tt.client(r)
			})
			st := m.Status(context.Background(), testProfile)
			if st.LoggedIn != tt.loggedIn || st.NeedsLogin != tt.needsLogin || st.ExpiresAt.IsZero() {
				t.Errorf("status = %+v", st)
			}
			if !tt.needsLogin {
				return
			}
			// A refused refresh token is not sent again
			if again := m.Status(context.Background(), testProfile); !again.NeedsLogin || requests.Load() != 1 {
				t.Errorf("second status = %+v after %d requests", again, requests.Load())
			}
		})
	}
	if st := NewManager(t.TempDir(), nil).Status(context.Background(), testProfile); st.LoggedIn || !st.NeedsLogin || !st.ExpiresAt.IsZero() {
		t.Errorf("status without a token = %+v", st)
	}
}
