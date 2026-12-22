package updater

import (
	"strconv"
	"strings"
)

type parsedSemVer struct {
	major int
	minor int
	patch int
	pre   string
	valid bool
}

// NormalizeVersion strips a leading "v"/"V" and surrounding whitespace.
func NormalizeVersion(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) > 0 && (trimmed[0] == 'v' || trimmed[0] == 'V') {
		trimmed = trimmed[1:]
	}
	return strings.TrimSpace(trimmed)
}

func parseSemVer(raw string) parsedSemVer {
	norm := NormalizeVersion(raw)
	if norm == "" {
		return parsedSemVer{}
	}
	// Strip build metadata (+...) if present.
	if plusIdx := strings.IndexByte(norm, '+'); plusIdx >= 0 {
		norm = norm[:plusIdx]
	}
	pre := ""
	if dashIdx := strings.IndexByte(norm, '-'); dashIdx >= 0 {
		pre = strings.TrimSpace(norm[dashIdx+1:])
		norm = norm[:dashIdx]
	}
	parts := strings.Split(norm, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return parsedSemVer{}
	}
	major, err := strconv.Atoi(parts[0])
	if err != nil || major < 0 {
		return parsedSemVer{}
	}
	minor, err := strconv.Atoi(parts[1])
	if err != nil || minor < 0 {
		return parsedSemVer{}
	}
	patch := 0
	if len(parts) == 3 {
		patch, err = strconv.Atoi(parts[2])
		if err != nil || patch < 0 {
			return parsedSemVer{}
		}
	}
	return parsedSemVer{
		major: major,
		minor: minor,
		patch: patch,
		pre:   pre,
		valid: true,
	}
}

// IsValidVersion reports whether raw parses as a major.minor[.patch][-prerelease] version.
func IsValidVersion(raw string) bool {
	return parseSemVer(raw).valid
}

// CompareVersions compares two SemVer strings: returns -1 if a < b, 0 if equal, 1 if a > b.
func CompareVersions(a, b string) int {
	pa := parseSemVer(a)
	pb := parseSemVer(b)
	if !pa.valid || !pb.valid {
		na := strings.ToLower(NormalizeVersion(a))
		nb := strings.ToLower(NormalizeVersion(b))
		switch {
		case na < nb:
			return -1
		case na > nb:
			return 1
		default:
			return 0
		}
	}
	if pa.major != pb.major {
		if pa.major < pb.major {
			return -1
		}
		return 1
	}
	if pa.minor != pb.minor {
		if pa.minor < pb.minor {
			return -1
		}
		return 1
	}
	if pa.patch != pb.patch {
		if pa.patch < pb.patch {
			return -1
		}
		return 1
	}
	// Stable release (empty prerelease) is newer than any prerelease of the same core version.
	if pa.pre == pb.pre {
		return 0
	}
	if pa.pre == "" {
		return 1
	}
	if pb.pre == "" {
		return -1
	}
	return comparePreRelease(pa.pre, pb.pre)
}

func comparePreRelease(a, b string) int {
	sa := strings.Split(a, ".")
	sb := strings.Split(b, ".")
	limit := len(sa)
	if len(sb) < limit {
		limit = len(sb)
	}
	for i := 0; i < limit; i++ {
		if sa[i] == sb[i] {
			continue
		}
		na, errA := strconv.Atoi(sa[i])
		nb, errB := strconv.Atoi(sb[i])
		switch {
		case errA == nil && errB == nil:
			if na < nb {
				return -1
			}
			return 1
		case errA == nil:
			return -1
		case errB == nil:
			return 1
		default:
			la := strings.ToLower(sa[i])
			lb := strings.ToLower(sb[i])
			if la < lb {
				return -1
			}
			return 1
		}
	}
	if len(sa) < len(sb) {
		return -1
	}
	if len(sa) > len(sb) {
		return 1
	}
	return 0
}
