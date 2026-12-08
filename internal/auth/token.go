// Package auth handles Microsoft identity OAuth tokens and their local
// credential cache.
package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Token is the subset of an OAuth token response that odcli needs.
type Token struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	TokenType    string    `json:"token_type,omitempty"`
	ExpiresAt    time.Time `json:"expires_at"`
	ClientID     string    `json:"client_id,omitempty"`
	Tenant       string    `json:"tenant,omitempty"`
	Scope        string    `json:"scope,omitempty"`
}

// Valid reports whether the access token can still be used. A short safety
// margin avoids using a token that expires while the request is in flight.
func (t *Token) Valid() bool {
	if t == nil || t.AccessToken == "" {
		return false
	}
	if t.ExpiresAt.IsZero() {
		return true
	}
	return time.Now().Before(t.ExpiresAt.Add(-2 * time.Minute))
}

// DefaultTokenPath returns the per-user location of the credentials file.
func DefaultTokenPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("locate user config directory: %w", err)
	}
	return filepath.Join(dir, "odcli", "token.json"), nil
}

// LoadToken reads a token from path. A missing file is not an error; it
// returns (nil, nil) so callers can tell "not signed in" apart from a
// malformed credentials file.
func LoadToken(path string) (*Token, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var token Token
	if err := json.Unmarshal(data, &token); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if token.AccessToken == "" && token.RefreshToken == "" {
		return nil, fmt.Errorf("parse %s: credentials file contains no token", path)
	}
	return &token, nil
}

// SaveToken writes token to path with permissions that keep it private.
func SaveToken(path string, token *Token) error {
	if token == nil {
		return errors.New("cannot save a nil token")
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}

	data, err := json.MarshalIndent(token, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	// Write to a temporary file in the same directory and rename it so an
	// interrupted write cannot leave a partially written credentials file.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".token-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		// Some platforms cannot replace an existing file with rename.
		if removeErr := os.Remove(path); removeErr != nil {
			return err
		}
		return os.Rename(tmpName, path)
	}
	return nil
}

// RemoveToken deletes the cached credentials file, if it exists.
func RemoveToken(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
