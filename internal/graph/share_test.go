package graph

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestShareToken(t *testing.T) {
	shareURL := "https://1drv.ms/u/s!AbCdEfGh?e=1234"
	got, err := ShareToken(shareURL)
	if err != nil {
		t.Fatal(err)
	}

	want := "u!" + base64.RawURLEncoding.EncodeToString([]byte(shareURL))
	if got != want {
		t.Fatalf("ShareToken() = %q, want %q", got, want)
	}
	if strings.ContainsAny(got, "+/=") {
		t.Fatalf("sharing token contains non-base64url characters: %q", got)
	}
}

func TestShareTokenPassesThroughToken(t *testing.T) {
	got, err := ShareToken("u!abc123")
	if err != nil {
		t.Fatal(err)
	}
	if got != "u!abc123" {
		t.Fatalf("ShareToken() = %q, want u!abc123", got)
	}
}

func TestShareTokenRejectsInvalidURL(t *testing.T) {
	for _, value := range []string{"", "not a url", "ftp://example.com/file"} {
		if _, err := ShareToken(value); err == nil {
			t.Errorf("ShareToken(%q) unexpectedly succeeded", value)
		}
	}
}
