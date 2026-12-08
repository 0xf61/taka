package docker

import (
	"errors"
	"net"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	reName    = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$`)
	reContext = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)
	reImage   = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/@-]{0,254}$`)
	reShell   = regexp.MustCompile(`^/[a-zA-Z0-9/_.-]{1,127}$`)
	reDriver  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,31}$`)
	reEnvName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)
)

// ValidateName ensures container/network names cannot trigger flag injection.
func ValidateName(s string) error {
	if !reName.MatchString(s) {
		return errors.New("invalid container or network name")
	}
	return nil
}

// ValidateContextName validates a Docker context identifier.
func ValidateContextName(s string) error {
	if !reContext.MatchString(s) {
		return errors.New("invalid context name")
	}
	return nil
}

// ValidateImage validates an OCI image reference.
func ValidateImage(s string) error {
	if !reImage.MatchString(s) || strings.Contains(s, "..") {
		return errors.New("invalid image reference")
	}
	return nil
}

// ValidateShell validates an absolute shell binary path.
func ValidateShell(s string) error {
	if !reShell.MatchString(s) || strings.Contains(s, "..") {
		return errors.New("invalid shell path")
	}
	return nil
}

// ValidateDriver validates a Docker network driver name.
func ValidateDriver(s string) error {
	if !reDriver.MatchString(s) {
		return errors.New("invalid network driver")
	}
	return nil
}

// ValidateEnvName validates a shell environment variable name (no values allowed).
func ValidateEnvName(s string) error {
	if !reEnvName.MatchString(s) {
		return errors.New("invalid environment variable name")
	}
	return nil
}

// ValidateCIDR validates an optional IPv4/IPv6 CIDR subnet string.
func ValidateCIDR(s string) error {
	if s == "" {
		return nil
	}
	if strings.HasPrefix(s, "-") {
		return errors.New("invalid subnet")
	}
	_, _, err := net.ParseCIDR(s)
	return err
}

// ValidateHostPath validates a clean host filesystem path for bind mounts.
func ValidateHostPath(s string) (string, error) {
	if s == "" || strings.HasPrefix(s, "-") || strings.ContainsAny(s, "\x00\n\r:") {
		return "", errors.New("invalid host path")
	}
	abs, err := filepath.Abs(s)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}
