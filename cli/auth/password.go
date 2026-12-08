package auth

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
)

const pbkdf2Iterations = 600_000

// RandomHexURL returns n random bytes encoded as raw base64url.
func RandomSecret(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// HashPassword derives a PBKDF2-SHA256 hash using Go stdlib crypto/pbkdf2.
func HashPassword(password string) (string, error) {
	if len(password) < 4 {
		return "", errors.New("password must be at least 4 characters")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	dk, err := pbkdf2.Key(sha256.New, password, salt, pbkdf2Iterations, 32)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s",
		pbkdf2Iterations,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(dk),
	), nil
}

// VerifyPassword checks password against an encoded PBKDF2-SHA256 hash.
func VerifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return false
	}
	iters, err := strconv.Atoi(parts[1])
	if err != nil || iters < 10_000 || iters > 5_000_000 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil || len(salt) < 8 {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(want) == 0 {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, password, salt, iters, len(want))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}

// HashToken hashes a high-entropy API token with a random salt via HMAC-SHA256.
func HashToken(token string) (string, error) {
	if len(token) < 16 {
		return "", errors.New("token too short")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, salt)
	mac.Write([]byte(token))
	return fmt.Sprintf("hmac-sha256$%s$%s",
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(mac.Sum(nil)),
	), nil
}

// VerifyToken checks a token against an encoded salted HMAC-SHA256 hash.
func VerifyToken(token, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 3 || parts[0] != "hmac-sha256" {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[1])
	if err != nil || len(salt) < 8 {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil || len(want) == 0 {
		return false
	}
	mac := hmac.New(sha256.New, salt)
	mac.Write([]byte(token))
	return subtle.ConstantTimeCompare(mac.Sum(nil), want) == 1
}

// ReadSecretPrompt reads a secret from /dev/tty with echo disabled (or stdin when piped).
func ReadSecretPrompt(prompt string) (string, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		raw, rerr := io.ReadAll(os.Stdin)
		if rerr != nil {
			return "", rerr
		}
		return strings.TrimRight(string(raw), "\r\n"), nil
	}
	defer tty.Close()

	_, _ = fmt.Fprint(tty, prompt)
	_ = setEcho(tty, false)
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		select {
		case <-sigCh:
			_ = setEcho(tty, true)
			_, _ = fmt.Fprintln(tty)
			os.Exit(130)
		case <-done:
		}
	}()
	defer func() {
		close(done)
		signal.Stop(sigCh)
		_ = setEcho(tty, true)
		_, _ = fmt.Fprintln(tty)
	}()

	var buf [256]byte
	var out strings.Builder
	for {
		n, rerr := tty.Read(buf[:])
		if n > 0 {
			chunk := string(buf[:n])
			if idx := strings.IndexAny(chunk, "\r\n"); idx >= 0 {
				out.WriteString(chunk[:idx])
				return out.String(), nil
			}
			out.WriteString(chunk)
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				return out.String(), nil
			}
			return "", rerr
		}
	}
}

func setEcho(tty *os.File, on bool) error {
	arg := "-echo"
	if on {
		arg = "echo"
	}
	cmd := exec.Command("stty", arg)
	cmd.Stdin = tty
	return cmd.Run()
}
