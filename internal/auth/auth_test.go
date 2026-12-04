package auth

import (
	"testing"
	"time"
)

func TestPasswordHashRoundTrip(t *testing.T) {
	hash, err := HashPassword("s3cret-pass")
	if err != nil {
		t.Fatal(err)
	}
	if !CheckPassword(hash, "s3cret-pass") {
		t.Fatal("expected password to match")
	}
	if CheckPassword(hash, "wrong-passw") {
		t.Fatal("expected mismatch")
	}
}

func TestPasswordLength(t *testing.T) {
	if _, err := HashPassword("short"); err == nil {
		t.Fatal("expected error for short password")
	}
}

func TestJWTRoundTrip(t *testing.T) {
	secret, err := GenerateSecret()
	if err != nil {
		t.Fatal(err)
	}
	tok, err := SignAccessToken(secret, "admin", 7, true)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := ParseAccessToken(secret, tok)
	if err != nil {
		t.Fatal(err)
	}
	if claims.UserID != 7 || claims.Subject != "admin" || !claims.IsDefaultPassword {
		t.Fatalf("unexpected claims: %+v", claims)
	}
	if claims.Issuer != Issuer || claims.Scope != AccessScope {
		t.Fatalf("issuer/scope: %+v", claims)
	}
	if time.Until(claims.ExpiresAt.Time) > AccessTokenTTL+time.Minute {
		t.Fatal("expiry too far")
	}
}

func TestJWTRejectsBadSecret(t *testing.T) {
	secret, _ := GenerateSecret()
	tok, _ := SignAccessToken(secret, "a", 1, false)
	other, _ := GenerateSecret()
	if _, err := ParseAccessToken(other, tok); err == nil {
		t.Fatal("expected signature failure")
	}
}

func TestMD5Hex(t *testing.T) {
	// echo -n hello | md5sum
	if got := MD5Hex("hello"); got != "5d41402abc4b2a76b9719d911017c592" {
		t.Fatalf("got %s", got)
	}
}
