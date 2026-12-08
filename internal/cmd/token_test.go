package cmd

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"go.beppler.dev.br/odcli/internal/auth"
)

func TestAccessTokenRefreshesAndPreservesRefreshToken(t *testing.T) {
	t.Setenv("ONEDRIVE_TOKEN", "")
	tokenPath := filepath.Join(t.TempDir(), "token.json")
	old := &auth.Token{
		AccessToken:  "expired",
		RefreshToken: "refresh-token",
		ExpiresAt:    time.Now().Add(-time.Hour),
		ClientID:     "client-id",
		Tenant:       "tenant-id",
		Scope:        auth.DefaultScope,
	}
	if err := auth.SaveToken(tokenPath, old); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tenant-id/oauth2/v2.0/token" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
			return
		}
		if got := r.Form.Get("refresh_token"); got != "refresh-token" {
			t.Errorf("refresh_token = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		// Deliberately omit refresh_token; the old one must be retained.
		fmt.Fprint(w, `{"access_token":"fresh","expires_in":3600}`)
	}))
	defer server.Close()

	opts := &options{
		tokenFile: tokenPath,
		loginURL:  server.URL,
		tenant:    "common",
		scope:     auth.DefaultScope,
	}
	got, err := opts.accessToken(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got != "fresh" {
		t.Fatalf("token = %q, want fresh", got)
	}

	saved, err := auth.LoadToken(tokenPath)
	if err != nil {
		t.Fatal(err)
	}
	if saved.RefreshToken != "refresh-token" {
		t.Fatalf("refresh token = %q, want the original", saved.RefreshToken)
	}
	if saved.ClientID != "client-id" || saved.Tenant != "tenant-id" {
		t.Fatalf("saved token lost client/tenant: %+v", saved)
	}
}
