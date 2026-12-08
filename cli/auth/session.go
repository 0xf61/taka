package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const CookieName = "taka_session"

// IssueCookie creates a signed HttpOnly session cookie value: v1.<exp>.<nonce>.<hmac>.
func IssueCookie(secret string, ttl time.Duration) (string, error) {
	if len(secret) < 16 {
		return "", errors.New("cookie secret too short")
	}
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	nonce, err := RandomSecret(16)
	if err != nil {
		return "", err
	}
	exp := time.Now().Add(ttl).Unix()
	payload := fmt.Sprintf("v1.%d.%s", exp, nonce)
	sig := signPayload(secret, payload)
	return payload + "." + sig, nil
}

// VerifyCookie validates the signature and expiration of a session cookie value.
func VerifyCookie(secret, val string) bool {
	if len(secret) < 16 || val == "" {
		return false
	}
	parts := strings.Split(val, ".")
	if len(parts) != 4 || parts[0] != "v1" {
		return false
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return false
	}
	payload := parts[0] + "." + parts[1] + "." + parts[2]
	want := signPayload(secret, payload)
	return hmac.Equal([]byte(parts[3]), []byte(want))
}

// SetSessionCookie writes the signed cookie onto the HTTP response.
func SetSessionCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   r.TLS != nil,
	})
}

// ClearSessionCookie expires the session cookie immediately.
func ClearSessionCookie(w http.ResponseWriter, r *http.Request) {
	SetSessionCookie(w, r, "", -1)
}

func signPayload(secret, payload string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
