package versionutil

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	leadingPrefixRe = regexp.MustCompile(`^(?i:[a-z0-9_-]*?[-_v])?(\d+(?:\.\d+)+.*)$`)
	numTokenRe      = regexp.MustCompile(`\d+`)
)

// Clean extracts a canonical version string from an upstream tag or release label
// (e.g., "v2.56.1.windows.1" -> "2.56.1", "Audacity-4.0.2" -> "4.0.2",
// "Greenshot-RELEASE-1.3.328" -> "1.3.328", "153.8.0esr" -> "153.8.0").
func Clean(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	// Strip common Windows packaging suffixes like ".windows.1" or "esr".
	lower := strings.ToLower(s)
	if idx := strings.Index(lower, ".windows."); idx > 0 {
		s = s[:idx]
	}
	s = strings.TrimSuffix(s, "esr")
	s = strings.TrimSuffix(s, "ESR")
	s = strings.TrimSuffix(s, "-RELEASE")
	s = strings.TrimSuffix(s, "-release")

	// Strip tag prefixes such as "v", "Audacity-", "Greenshot-RELEASE-".
	if m := leadingPrefixRe.FindStringSubmatch(s); len(m) == 2 {
		s = m[1]
	} else {
		s = strings.TrimLeft(s, "vV")
	}
	return strings.TrimSpace(s)
}

// Segments extracts integer version components from a version string.
func Segments(v string) []int {
	cleaned := Clean(v)
	if cleaned == "" {
		return nil
	}
	// Stop before pre-release hyphen suffixes like "-rc.1" or "-beta1" when parsing main numeric parts.
	mainPart := cleaned
	if idx := strings.IndexAny(mainPart, "-+"); idx > 0 {
		mainPart = mainPart[:idx]
	}
	tokens := numTokenRe.FindAllString(mainPart, -1)
	if len(tokens) == 0 {
		return nil
	}
	out := make([]int, 0, len(tokens))
	for _, tok := range tokens {
		n, err := strconv.Atoi(tok)
		if err != nil {
			continue
		}
		out = append(out, n)
	}
	return out
}

// IsPreRelease reports whether a tag/version string looks like an alpha/beta/rc/preview build.
func IsPreRelease(raw string) bool {
	l := strings.ToLower(strings.TrimSpace(raw))
	for _, marker := range []string{"-alpha", ".alpha", "-beta", ".beta", "-rc", ".rc", "-preview", "-dev", "-nightly"} {
		if strings.Contains(l, marker) {
			return true
		}
	}
	return false
}

// Compare compares two semantic/dotted numeric version strings:
//   - returns -1 if a < b
//   - returns  0 if a == b (ignoring trailing .0 padding, e.g., "24.09.00.0" == "24.09")
//   - returns +1 if a > b
func Compare(a, b string) int {
	sa := Segments(a)
	sb := Segments(b)
	if len(sa) == 0 && len(sb) == 0 {
		ca, cb := strings.ToLower(strings.TrimSpace(a)), strings.ToLower(strings.TrimSpace(b))
		switch {
		case ca < cb:
			return -1
		case ca > cb:
			return 1
		default:
			return 0
		}
	}
	maxLen := len(sa)
	if len(sb) > maxLen {
		maxLen = len(sb)
	}
	for i := 0; i < maxLen; i++ {
		va := 0
		if i < len(sa) {
			va = sa[i]
		}
		vb := 0
		if i < len(sb) {
			vb = sb[i]
		}
		if va < vb {
			return -1
		}
		if va > vb {
			return 1
		}
	}
	// Stable release beats pre-release of the same numeric segments (e.g., 7.7.0 > 7.7.0-rc.1).
	pa, pb := IsPreRelease(a), IsPreRelease(b)
	if pa && !pb {
		return -1
	}
	if !pa && pb {
		return 1
	}
	return 0
}

// SatisfiesTarget checks whether an endpoint's installed DisplayVersion satisfies a target package version:
//   - If target is empty or "latest", any installed version satisfies it.
//   - If pinned == true, all segments specified in target must match installed (allowing extra vendor MSI build
//     segments on installed, e.g. installed "7.0.32.2400" matches pinned "7.0.32", and "24.09.00.0" matches "24.09",
//     whereas installed "7.0.31.2400" or "7.0.33.0" does NOT match pinned "7.0.32").
//   - If pinned == false (tracking upstream / upgrade), installed >= target satisfies it.
func SatisfiesTarget(installed, target string, pinned bool) bool {
	target = strings.TrimSpace(target)
	if target == "" || strings.EqualFold(target, "latest") {
		return true
	}
	installed = strings.TrimSpace(installed)
	if installed == "" {
		// Some legacy installers register DisplayName without DisplayVersion; only reject if pinned explicitly.
		return !pinned
	}

	si := Segments(installed)
	st := Segments(target)
	if len(si) == 0 || len(st) == 0 {
		return strings.EqualFold(Clean(installed), Clean(target))
	}

	if pinned {
		for i := 0; i < len(st); i++ {
			vi := 0
			if i < len(si) {
				vi = si[i]
			}
			if vi != st[i] {
				return false
			}
		}
		// If installed has more segments than target, allow single vendor build suffix on 3-part versions
		// (e.g., 7.0.32.2400 for 7.0.32) or all-zero padding (e.g., 24.09.00.0 for 24.09),
		// but reject e.g. 1.2.1 when pinned to 1.2!
		if len(si) > len(st) {
			allZero := true
			for _, extra := range si[len(st):] {
				if extra != 0 {
					allZero = false
					break
				}
			}
			if !allZero && len(st) < 3 {
				return false
			}
		}
		return true
	}

	return Compare(installed, target) >= 0
}
