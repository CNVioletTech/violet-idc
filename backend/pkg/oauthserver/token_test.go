package oauthserver

import (
	"testing"
	"time"
)

func TestGenerateAndValidateAccessToken(t *testing.T) {
	ConfigureToken(TokenConfig{
		Secret:         "test-secret",
		Issuer:         "test-issuer",
		AccessTokenTTL: time.Minute,
	})
	t.Cleanup(func() {
		ConfigureToken(TokenConfig{})
	})

	token, expiresIn, err := GenerateAccessToken(42, "client-1", "profile")
	if err != nil {
		t.Fatalf("GenerateAccessToken() error = %v", err)
	}
	if expiresIn != 60 {
		t.Fatalf("expiresIn = %d, want 60", expiresIn)
	}

	claims, err := ValidateAccessToken(token)
	if err != nil {
		t.Fatalf("ValidateAccessToken() error = %v", err)
	}
	if claims.UserID != 42 {
		t.Fatalf("claims.UserID = %d, want 42", claims.UserID)
	}
	if claims.ClientID != "client-1" {
		t.Fatalf("claims.ClientID = %q, want client-1", claims.ClientID)
	}
	if claims.Scope != "profile" {
		t.Fatalf("claims.Scope = %q, want profile", claims.Scope)
	}
	if claims.Issuer != "test-issuer" {
		t.Fatalf("claims.Issuer = %q, want test-issuer", claims.Issuer)
	}
}

func TestGenerateAccessTokenRequiresConfig(t *testing.T) {
	ConfigureToken(TokenConfig{})
	t.Cleanup(func() {
		ConfigureToken(TokenConfig{})
	})

	if _, _, err := GenerateAccessToken(1, "client", "profile"); err == nil {
		t.Fatal("GenerateAccessToken() expected error when token config is missing")
	}
}
