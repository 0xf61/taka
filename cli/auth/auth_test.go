package auth

import (
	"testing"
	"time"
)

func TestPasswordAndToken(t *testing.T) {
	hash, err := HashPassword("s3cr3t-pass")
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyPassword("s3cr3t-pass", hash) {
		t.Fatal("expected password to verify")
	}
	if VerifyPassword("wrong", hash) {
		t.Fatal("expected wrong password to fail")
	}

	tok, err := RandomSecret(24)
	if err != nil {
		t.Fatal(err)
	}
	th, err := HashToken(tok)
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyToken(tok, th) {
		t.Fatal("expected token to verify")
	}
	if VerifyToken("bad-token-1234567890", th) {
		t.Fatal("expected wrong token to fail")
	}
}

func TestCookieRoundTrip(t *testing.T) {
	secret := "test-cookie-secret-32-bytes-long!"
	val, err := IssueCookie(secret, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyCookie(secret, val) {
		t.Fatal("expected valid cookie")
	}
	if VerifyCookie("other-secret", val) {
		t.Fatal("expected tampered secret to fail")
	}
}
