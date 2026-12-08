package auth

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestSaveLoadToken(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "token.json")
	token := &Token{
		AccessToken:  "access-token",
		RefreshToken: "refresh-token",
		TokenType:    "Bearer",
		ExpiresAt:    time.Now().Add(time.Hour).Round(time.Second),
		ClientID:     "client-id",
		Tenant:       "common",
	}

	if err := SaveToken(path, token); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadToken(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded == nil {
		t.Fatal("LoadToken returned nil")
	}
	if loaded.AccessToken != token.AccessToken || loaded.RefreshToken != token.RefreshToken {
		t.Fatalf("loaded token = %+v, want %+v", loaded, token)
	}
	if !loaded.ExpiresAt.Equal(token.ExpiresAt) {
		t.Fatalf("expiry = %v, want %v", loaded.ExpiresAt, token.ExpiresAt)
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != 0o600 {
			t.Fatalf("file mode = %o, want 600", got)
		}
	}
}

func TestLoadTokenMissing(t *testing.T) {
	token, err := LoadToken(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatal(err)
	}
	if token != nil {
		t.Fatalf("token = %+v, want nil", token)
	}
}

func TestRemoveToken(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token.json")
	if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RemoveToken(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("token file still exists: %v", err)
	}
	if err := RemoveToken(path); err != nil {
		t.Fatalf("removing a missing token should succeed: %v", err)
	}
}

func TestTokenValid(t *testing.T) {
	if (&Token{AccessToken: "x", ExpiresAt: time.Now().Add(-time.Minute)}).Valid() {
		t.Fatal("expired token reported valid")
	}
	if !(&Token{AccessToken: "x", ExpiresAt: time.Now().Add(time.Hour)}).Valid() {
		t.Fatal("unexpired token reported invalid")
	}
	if !(&Token{AccessToken: "x"}).Valid() {
		t.Fatal("token without an expiry should be usable")
	}
	if (&Token{}).Valid() {
		t.Fatal("empty token reported valid")
	}
}
