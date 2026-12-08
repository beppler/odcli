package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// DefaultScope is the delegated permission set odcli needs.
	DefaultScope    = "Files.ReadWrite.All offline_access"
	deviceCodeGrant = "urn:ietf:params:oauth:grant-type:device_code"
)

// OAuthError is an error returned by the Microsoft identity platform.
type OAuthError struct {
	Code        string `json:"error"`
	Description string `json:"error_description"`
	StatusCode  int    `json:"-"`
}

func (e *OAuthError) Error() string {
	if e.Description != "" {
		return fmt.Sprintf("%s: %s", e.Code, e.Description)
	}
	return e.Code
}

// DeviceCode holds the response from the device authorization endpoint.
type DeviceCode struct {
	DeviceCode      string `json:"device_code"`
	UserCode        string `json:"user_code"`
	VerificationURI string `json:"verification_uri"`
	ExpiresIn       int    `json:"expires_in"`
	Interval        int    `json:"interval"`
	Message         string `json:"message"`
}

// RefreshToken exchanges a refresh token for a new access token.
func RefreshToken(ctx context.Context, hc *http.Client, loginURL, tenant, clientID, refreshToken, scope string) (*Token, error) {
	if scope == "" {
		scope = DefaultScope
	}
	form := url.Values{
		"client_id":     {clientID},
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
		"scope":         {scope},
	}
	return requestToken(ctx, hc, loginURL, tenant, form)
}

// RequestDeviceCode starts the device authorization flow.
func RequestDeviceCode(ctx context.Context, hc *http.Client, loginURL, tenant, clientID, scope string) (*DeviceCode, error) {
	if clientID == "" {
		return nil, errors.New("client ID is required")
	}
	if scope == "" {
		scope = DefaultScope
	}
	form := url.Values{
		"client_id": {clientID},
		"scope":     {scope},
	}

	body, status, err := postForm(ctx, hc, endpoint(loginURL, tenant, "devicecode"), form)
	if err != nil {
		return nil, err
	}
	if status < 200 || status > 299 {
		return nil, oauthError(body, status)
	}

	var code DeviceCode
	if err := json.Unmarshal(body, &code); err != nil {
		return nil, fmt.Errorf("parse device code response: %w", err)
	}
	if code.DeviceCode == "" || code.UserCode == "" {
		return nil, errors.New("device code response is missing a device code or user code")
	}
	if code.Interval <= 0 {
		code.Interval = 5
	}
	return &code, nil
}

// PollDeviceCode waits for the user to finish signing in and returns the
// resulting token. It honors the interval and expiry returned by Microsoft.
func PollDeviceCode(ctx context.Context, hc *http.Client, loginURL, tenant, clientID string, code *DeviceCode) (*Token, error) {
	if code == nil {
		return nil, errors.New("nil device code")
	}

	expiresIn := time.Duration(code.ExpiresIn) * time.Second
	if expiresIn <= 0 {
		expiresIn = 15 * time.Minute
	}
	pollCtx, cancel := context.WithDeadline(ctx, time.Now().Add(expiresIn))
	defer cancel()

	interval := time.Duration(code.Interval) * time.Second
	if interval <= 0 {
		interval = 5 * time.Second
	}

	for {
		select {
		case <-pollCtx.Done():
			return nil, fmt.Errorf("sign-in did not complete before the device code expired: %w", pollCtx.Err())
		case <-time.After(interval):
		}

		form := url.Values{
			"client_id":   {clientID},
			"grant_type":  {deviceCodeGrant},
			"device_code": {code.DeviceCode},
		}
		token, err := requestToken(pollCtx, hc, loginURL, tenant, form)
		if err == nil {
			return token, nil
		}

		var oauthErr *OAuthError
		if !errors.As(err, &oauthErr) {
			return nil, err
		}
		switch oauthErr.Code {
		case "authorization_pending":
			continue
		case "slow_down":
			interval += 5 * time.Second
			continue
		case "expired_token":
			return nil, errors.New("the device code expired; run login again")
		case "authorization_declined":
			return nil, errors.New("sign-in was declined")
		default:
			return nil, err
		}
	}
}

func requestToken(ctx context.Context, hc *http.Client, loginURL, tenant string, form url.Values) (*Token, error) {
	body, status, err := postForm(ctx, hc, endpoint(loginURL, tenant, "token"), form)
	if err != nil {
		return nil, err
	}
	if status < 200 || status > 299 {
		return nil, oauthError(body, status)
	}

	var response struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		TokenType    string `json:"token_type"`
		ExpiresIn    int64  `json:"expires_in"`
		Scope        string `json:"scope"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("parse token response: %w", err)
	}
	if response.AccessToken == "" {
		return nil, errors.New("token response did not contain an access token")
	}

	return &Token{
		AccessToken:  response.AccessToken,
		RefreshToken: response.RefreshToken,
		TokenType:    response.TokenType,
		ExpiresAt:    time.Now().Add(time.Duration(response.ExpiresIn) * time.Second),
		Scope:        response.Scope,
	}, nil
}

func endpoint(loginURL, tenant, path string) string {
	return strings.TrimRight(loginURL, "/") + "/" + url.PathEscape(tenant) + "/oauth2/v2.0/" + path
}

func postForm(ctx context.Context, hc *http.Client, endpoint string, form url.Values) ([]byte, int, error) {
	if hc == nil {
		hc = http.DefaultClient
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := hc.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return body, resp.StatusCode, nil
}

func oauthError(body []byte, status int) error {
	var response OAuthError
	if err := json.Unmarshal(body, &response); err == nil && response.Code != "" {
		response.StatusCode = status
		return &response
	}
	message := strings.TrimSpace(string(body))
	if message == "" {
		message = http.StatusText(status)
	}
	return fmt.Errorf("authentication failed (%d): %s", status, message)
}
