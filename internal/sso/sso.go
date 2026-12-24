// Package sso logs in to IAM Identity Center with the device authorization
// flow and turns the cached token into role credentials. Nothing from ~/.aws
// is read: profiles come only from the environment files.
package sso

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sso"
	"github.com/aws/aws-sdk-go-v2/service/ssooidc"
	ssooidctypes "github.com/aws/aws-sdk-go-v2/service/ssooidc/types"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/aws/smithy-go"

	"github.com/felipeolliveira/ssm-helper/internal/env"
	"github.com/felipeolliveira/ssm-helper/internal/msg"
)

// ErrLoginRequired means there is no valid SSO token for the profile's start URL.
var ErrLoginRequired = msg.Err(msg.SSOLoginExpired)

const (
	clientName      = "ssm-helper"
	clientType      = "public"
	accountScope    = "sso:account:access"
	deviceGrantType = "urn:ietf:params:oauth:grant-type:device_code"
	refreshGrant    = "refresh_token"
	// Tokens and credentials closer than this to expiring are treated as expired.
	expiryMargin = 5 * time.Minute
	// WarnBefore is how early Status tells that the user has to sign in again.
	WarnBefore = 15 * time.Minute
)

// DeviceCode is shown to the user while the browser login is pending.
type DeviceCode struct {
	UserCode                string `json:"userCode"`
	VerificationURI         string `json:"verificationUri"`
	VerificationURIComplete string `json:"verificationUriComplete"`
}

// Status describes the SSO session of a profile.
type Status struct {
	LoggedIn bool
	// ExpiresAt is when the token ends, or ended; zero without a token.
	ExpiresAt time.Time
	// NeedsLogin means the token ended, or ends within WarnBefore, and only
	// the user can renew it. It stays false when AWS could not be reached.
	NeedsLogin bool
}

type cachedToken struct {
	StartURL              string    `json:"startUrl"`
	Region                string    `json:"region"`
	AccessToken           string    `json:"accessToken"`
	ExpiresAt             time.Time `json:"expiresAt"`
	RefreshToken          string    `json:"refreshToken,omitempty"`
	ClientID              string    `json:"clientId"`
	ClientSecret          string    `json:"clientSecret"`
	ClientSecretExpiresAt time.Time `json:"clientSecretExpiresAt"`
}

// Manager keeps one token per start URL, so profiles sharing AWS_SSO_URL share the login.
type Manager struct {
	cacheDir   string
	openURL    func(string)
	httpClient aws.HTTPClient // nil uses the SDK's; replaced in tests

	mu          sync.Mutex
	credentials map[credentialsKey]aws.Credentials
	logins      map[string]*sync.Mutex   // by start URL
	refreshes   map[string]chan struct{} // by start URL; see lockToken
}

// credentialsKey identifies role credentials by what they give access to.
// Profile names are not enough: they repeat across environments, and editing
// a profile keeps its name.
type credentialsKey struct {
	ssoURL, ssoRegion, accountID, roleName string
}

func keyOf(p env.Profile) credentialsKey {
	return credentialsKey{p.SSOURL, p.SSORegion, p.AccountID, p.RoleName}
}

// NewManager stores tokens in cacheDir; openURL opens the login page in the browser.
func NewManager(cacheDir string, openURL func(string)) *Manager {
	return &Manager{
		cacheDir:    cacheDir,
		openURL:     openURL,
		credentials: map[credentialsKey]aws.Credentials{},
		logins:      map[string]*sync.Mutex{},
		refreshes:   map[string]chan struct{}{},
	}
}

// Status reports whether the profile has a usable SSO token. It renews a token
// that is about to end, so NeedsLogin is only for the ones that cannot be renewed.
func (m *Manager) Status(ctx context.Context, p env.Profile) Status {
	token, err := m.freshToken(ctx, p, WarnBefore)
	st := Status{NeedsLogin: errors.Is(err, ErrLoginRequired)}
	if err != nil {
		if token, _ = m.readCache(p.SSOURL); token == nil {
			return st
		}
	}
	st.LoggedIn = time.Now().Add(expiryMargin).Before(token.ExpiresAt)
	st.ExpiresAt = token.ExpiresAt
	return st
}

// Login runs the device authorization flow, calling onCode with the code to confirm.
func (m *Manager) Login(ctx context.Context, p env.Profile, onCode func(DeviceCode)) error {
	lock := m.loginLock(p.SSOURL)
	lock.Lock()
	defer lock.Unlock()

	if err := checkRegion(p.SSORegion); err != nil {
		return err
	}
	client := ssooidc.NewFromConfig(m.config(p.SSORegion))
	cached, _ := m.readCache(p.SSOURL)

	clientID, clientSecret := "", ""
	if cached != nil && cached.Region == p.SSORegion && time.Now().Add(expiryMargin).Before(cached.ClientSecretExpiresAt) {
		clientID, clientSecret = cached.ClientID, cached.ClientSecret
	}
	var clientSecretExpiresAt time.Time
	if clientID == "" {
		reg, err := client.RegisterClient(ctx, &ssooidc.RegisterClientInput{
			ClientName: aws.String(clientName),
			ClientType: aws.String(clientType),
			Scopes:     []string{accountScope},
		})
		if err != nil {
			return msg.Wrap(msg.SSORegisterFailed, err)
		}
		clientID, clientSecret = aws.ToString(reg.ClientId), aws.ToString(reg.ClientSecret)
		clientSecretExpiresAt = time.Unix(reg.ClientSecretExpiresAt, 0)
	} else {
		clientSecretExpiresAt = cached.ClientSecretExpiresAt
	}

	auth, err := client.StartDeviceAuthorization(ctx, &ssooidc.StartDeviceAuthorizationInput{
		ClientId:     aws.String(clientID),
		ClientSecret: aws.String(clientSecret),
		StartUrl:     aws.String(p.SSOURL),
	})
	if err != nil {
		return msg.Wrap(msg.SSOStartFailed, err)
	}

	code := DeviceCode{
		UserCode:                aws.ToString(auth.UserCode),
		VerificationURI:         aws.ToString(auth.VerificationUri),
		VerificationURIComplete: aws.ToString(auth.VerificationUriComplete),
	}
	if onCode != nil {
		onCode(code)
	}
	if m.openURL != nil {
		m.openURL(code.VerificationURIComplete)
	}

	interval := time.Duration(auth.Interval) * time.Second
	if interval <= 0 {
		interval = 5 * time.Second
	}
	deadline := time.Now().Add(time.Duration(auth.ExpiresIn) * time.Second)

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
		if time.Now().After(deadline) {
			return msg.Err(msg.SSOCodeExpired)
		}

		out, err := client.CreateToken(ctx, &ssooidc.CreateTokenInput{
			ClientId:     aws.String(clientID),
			ClientSecret: aws.String(clientSecret),
			DeviceCode:   auth.DeviceCode,
			GrantType:    aws.String(deviceGrantType),
		})
		var pending *ssooidctypes.AuthorizationPendingException
		var slowDown *ssooidctypes.SlowDownException
		switch {
		case errors.As(err, &pending):
			continue
		case errors.As(err, &slowDown):
			interval += 5 * time.Second
			continue
		case err != nil:
			return msg.Wrap(msg.SSOLoginFailed, err)
		}

		token := &cachedToken{
			StartURL:              p.SSOURL,
			Region:                p.SSORegion,
			AccessToken:           aws.ToString(out.AccessToken),
			ExpiresAt:             time.Now().Add(time.Duration(out.ExpiresIn) * time.Second),
			RefreshToken:          aws.ToString(out.RefreshToken),
			ClientID:              clientID,
			ClientSecret:          clientSecret,
			ClientSecretExpiresAt: clientSecretExpiresAt,
		}
		// A refresh in progress must not overwrite the new token
		unlock, err := m.lockToken(ctx, p.SSOURL)
		if err != nil {
			return err
		}
		defer unlock()
		m.clearCredentials()
		return m.writeCache(token)
	}
}

// Credentials returns role credentials for the profile. The error is
// ErrLoginRequired only when the user has to sign in again; others, such as a
// network failure, can be retried.
func (m *Manager) Credentials(ctx context.Context, p env.Profile) (aws.Credentials, error) {
	m.mu.Lock()
	creds, ok := m.credentials[keyOf(p)]
	m.mu.Unlock()
	if ok && time.Now().Add(expiryMargin).Before(creds.Expires) {
		return creds, nil
	}

	token, err := m.token(ctx, p)
	if err != nil {
		return aws.Credentials{}, err
	}

	if err := checkRegion(p.SSORegion); err != nil {
		return aws.Credentials{}, err
	}
	client := sso.NewFromConfig(m.config(p.SSORegion))
	out, err := client.GetRoleCredentials(ctx, &sso.GetRoleCredentialsInput{
		AccessToken: aws.String(token.AccessToken),
		AccountId:   aws.String(p.AccountID),
		RoleName:    aws.String(p.RoleName),
	})
	if err != nil {
		return aws.Credentials{}, msg.Wrap(msg.SSORoleCredentialsFailed, err)
	}
	rc := out.RoleCredentials
	creds = aws.Credentials{
		AccessKeyID:     aws.ToString(rc.AccessKeyId),
		SecretAccessKey: aws.ToString(rc.SecretAccessKey),
		SessionToken:    aws.ToString(rc.SessionToken),
		Source:          "ssm-helper-sso",
		CanExpire:       true,
		Expires:         time.UnixMilli(rc.Expiration),
	}

	m.mu.Lock()
	m.credentials[keyOf(p)] = creds
	m.mu.Unlock()
	return creds, nil
}

// Verify confirms the role works by calling STS GetCallerIdentity.
func (m *Manager) Verify(ctx context.Context, p env.Profile) error {
	creds, err := m.Credentials(ctx, p)
	if err != nil {
		return err
	}
	client := sts.NewFromConfig(AWSConfig(creds, p.SSORegion))
	if _, err := client.GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{}); err != nil {
		return msg.Wrap(msg.SSOVerifyFailed, err, "role", p.RoleName)
	}
	return nil
}

// AWSConfig builds an SDK config from static credentials only.
func AWSConfig(creds aws.Credentials, region string) aws.Config {
	return aws.Config{
		Region: region,
		Credentials: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
			return creds, nil
		}),
	}
}

// config is the SDK config of the SSO services, which take no credentials.
func (m *Manager) config(region string) aws.Config {
	return aws.Config{Region: region, HTTPClient: m.httpClient}
}

// token returns a valid cached token, refreshing it when possible.
func (m *Manager) token(ctx context.Context, p env.Profile) (*cachedToken, error) {
	return m.freshToken(ctx, p, expiryMargin)
}

// freshToken returns a token valid for longer than margin, refreshing the
// cached one when needed. Only one refresh runs per start URL: a refresh token
// may work only once, so whoever waited reads the token the other one saved.
func (m *Manager) freshToken(ctx context.Context, p env.Profile, margin time.Duration) (*cachedToken, error) {
	unlock, err := m.lockToken(ctx, p.SSOURL)
	if err != nil {
		return nil, err
	}
	defer unlock()

	cached, err := m.readCache(p.SSOURL)
	if err != nil || cached == nil {
		return nil, ErrLoginRequired
	}
	if time.Now().Add(margin).Before(cached.ExpiresAt) {
		return cached, nil
	}
	if cached.RefreshToken == "" || !time.Now().Before(cached.ClientSecretExpiresAt) {
		return nil, ErrLoginRequired
	}

	if checkRegion(cached.Region) != nil {
		return nil, ErrLoginRequired
	}
	client := ssooidc.NewFromConfig(m.config(cached.Region))
	out, err := client.CreateToken(ctx, &ssooidc.CreateTokenInput{
		ClientId:     aws.String(cached.ClientID),
		ClientSecret: aws.String(cached.ClientSecret),
		GrantType:    aws.String(refreshGrant),
		RefreshToken: aws.String(cached.RefreshToken),
	})
	if refreshRejected(err) {
		// Forgotten, so it is not sent again on every check
		cached.RefreshToken = ""
		_ = m.writeCache(cached)
		return nil, ErrLoginRequired
	}
	if err != nil {
		return nil, msg.Wrap(msg.SSORefreshFailed, err)
	}
	cached.AccessToken = aws.ToString(out.AccessToken)
	cached.ExpiresAt = time.Now().Add(time.Duration(out.ExpiresIn) * time.Second)
	if rt := aws.ToString(out.RefreshToken); rt != "" {
		cached.RefreshToken = rt
	}
	if err := m.writeCache(cached); err != nil {
		return nil, err
	}
	return cached, nil
}

// refreshRejected reports whether AWS refused the refresh token. Network
// failures, throttling and server errors say nothing about the session.
func refreshRejected(err error) bool {
	var slowDown *ssooidctypes.SlowDownException
	if errors.As(err, &slowDown) {
		return false
	}
	var apiErr smithy.APIError
	return errors.As(err, &apiErr) && apiErr.ErrorFault() == smithy.FaultClient
}

// lockToken takes the lock of the cached token of a start URL, giving up when
// ctx is cancelled. It is separate from loginLock, which is held while the
// user confirms the login in the browser.
func (m *Manager) lockToken(ctx context.Context, startURL string) (unlock func(), err error) {
	m.mu.Lock()
	lock, ok := m.refreshes[startURL]
	if !ok {
		lock = make(chan struct{}, 1)
		m.refreshes[startURL] = lock
	}
	m.mu.Unlock()
	select {
	case lock <- struct{}{}:
		return func() { <-lock }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (m *Manager) loginLock(startURL string) *sync.Mutex {
	m.mu.Lock()
	defer m.mu.Unlock()
	lock, ok := m.logins[startURL]
	if !ok {
		lock = &sync.Mutex{}
		m.logins[startURL] = lock
	}
	return lock
}

// clearCredentials drops cached role credentials after a new login; they are
// cheap to fetch again.
func (m *Manager) clearCredentials() {
	m.mu.Lock()
	m.credentials = map[credentialsKey]aws.Credentials{}
	m.mu.Unlock()
}

func (m *Manager) cachePath(startURL string) string {
	sum := sha1.Sum([]byte(startURL))
	return filepath.Join(m.cacheDir, hex.EncodeToString(sum[:])+".json")
}

func (m *Manager) readCache(startURL string) (*cachedToken, error) {
	data, err := os.ReadFile(m.cachePath(startURL))
	if err != nil {
		return nil, err
	}
	var token cachedToken
	if err := json.Unmarshal(data, &token); err != nil {
		return nil, err
	}
	if token.StartURL != startURL {
		return nil, nil
	}
	return &token, nil
}

func (m *Manager) writeCache(token *cachedToken) error {
	if err := os.MkdirAll(m.cacheDir, 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(token)
	if err != nil {
		return err
	}
	tmp := m.cachePath(token.StartURL) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, m.cachePath(token.StartURL))
}

// checkRegion refuses regions that are not AWS region names: the SDK builds the
// endpoint host from the region, so another value could send the SSO token or
// signed requests to a host outside AWS.
func checkRegion(region string) error {
	if !env.ValidRegion(region) {
		return msg.Err(msg.RegionInvalid, "region", region)
	}
	return nil
}
