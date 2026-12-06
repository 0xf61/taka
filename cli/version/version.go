package version

import (
	"fmt"
	"strconv"
	"strings"
)

// Version and Commit are injected at build time via -ldflags.
var (
	Version = "20261207-dev"
	Commit  = "local"
)

// String returns a human-readable version string.
func String() string {
	return fmt.Sprintf("taka %s (%s)", Version, Commit)
}

// ParseDateVer splits a DateVer string ("20261207" or "v20261207.1") into
// (YYYYMMDD, patch, isDev, ok).
func ParseDateVer(raw string) (int, int, bool, bool) {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "v")
	isDev := false
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		isDev = true
		s = s[:idx]
	}
	base, patchStr, hasPatch := strings.Cut(s, ".")
	if len(base) != 8 {
		return 0, 0, false, false
	}
	day, err := strconv.Atoi(base)
	if err != nil || day < 20000101 {
		return 0, 0, false, false
	}
	if !hasPatch {
		return day, 0, isDev, true
	}
	patch, err := strconv.Atoi(patchStr)
	if err != nil || patch < 0 {
		return 0, 0, false, false
	}
	return day, patch, isDev, true
}

// IsNewer returns true when candidate is strictly newer than current.
func IsNewer(current, candidate string) bool {
	cDay, cPatch, cDev, ok1 := ParseDateVer(current)
	nDay, nPatch, nDev, ok2 := ParseDateVer(candidate)
	if !ok2 {
		return false
	}
	if !ok1 {
		return true
	}
	if nDay != cDay {
		return nDay > cDay
	}
	if nPatch != cPatch {
		return nPatch > cPatch
	}
	return cDev && !nDev
}
