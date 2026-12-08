package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRefreshToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mytenant/oauth2/v2.0/token" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
			return
		}
		checks := map[string]string{
			"client_id":     "client-id",
			"grant_type":    "refresh_token",
			"refresh_token": "refresh-token",
			"scope":         "Files.ReadWrite.All offline_access",
		}
		for key, want := range checks {
			if got := r.Form.Get(key); got != want {
				t.Errorf("%s = %q, want %q", key, got, want)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"access_token":"new-access","refresh_token":"new-refresh","token_type":"Bearer","expires_in":3600}`)
	}))
	defer server.Close()

	token, err := RefreshToken(context.Background(), server.Client(), server.URL, "mytenant", "client-id", "refresh-token", "")
	if err != nil {
		t.Fatal(err)
	}
	if token.AccessToken != "new-access" || token.RefreshToken != "new-refresh" {
		t.Fatalf("unexpected token: %+v", token)
	}
	if time.Until(token.ExpiresAt) < 50*time.Minute {
		t.Fatalf("unexpected expiry: %v", token.ExpiresAt)
	}
}

func TestRefreshTokenError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"error":"invalid_grant","error_description":"The refresh token has expired."}`)
	}))
	defer server.Close()

	_, err := RefreshToken(context.Background(), server.Client(), server.URL, "common", "client-id", "refresh-token", "")
	if err == nil {
		t.Fatal("expected an error")
	}
	var oauthErr *OAuthError
	if !errors.As(err, &oauthErr) {
		t.Fatalf("error type = %T, want *OAuthError", err)
	}
	if oauthErr.Code != "invalid_grant" || !strings.Contains(oauthErr.Description, "expired") {
		t.Fatalf("unexpected error: %+v", oauthErr)
	}
}

func TestRequestDeviceCode(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/common/oauth2/v2.0/devicecode" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
			return
		}
		if got := r.Form.Get("client_id"); got != "client-id" {
			t.Errorf("client_id = %q", got)
		}
		if got := r.Form.Get("scope"); got != "Files.ReadWrite.All offline_access" {
			t.Errorf("scope = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"device_code":"device","user_code":"ABCD","verification_uri":"https://microsoft.com/devicelogin","expires_in":900,"interval":0,"message":"Use the code"}`)
	}))
	defer server.Close()

	code, err := RequestDeviceCode(context.Background(), server.Client(), server.URL, "common", "client-id", "Files.ReadWrite.All offline_access")
	if err != nil {
		t.Fatal(err)
	}
	if code.DeviceCode != "device" || code.UserCode != "ABCD" {
		t.Fatalf("unexpected code: %+v", code)
	}
	if code.Interval != 5 {
		t.Fatalf("interval = %d, want the 5 second default", code.Interval)
	}
}

func TestPollDeviceCode(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
			return
		}
		if got := r.Form.Get("grant_type"); got != deviceCodeGrant {
			t.Errorf("grant_type = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":"authorization_pending","error_description":"Waiting"}`)
			return
		}
		fmt.Fprint(w, `{"access_token":"access","token_type":"Bearer","expires_in":3600}`)
	}))
	defer server.Close()

	code := &DeviceCode{
		DeviceCode: "device",
		Interval:   1,
		ExpiresIn:  10,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	token, err := PollDeviceCode(ctx, server.Client(), server.URL, "common", "client-id", code)
	if err != nil {
		t.Fatal(err)
	}
	if token.AccessToken != "access" {
		t.Fatalf("token = %+v", token)
	}
	if calls.Load() != 2 {
		t.Fatalf("calls = %d, want 2", calls.Load())
	}
}
