package updater

import (
	"strconv"
	"strings"
)

// CompareVersions compares semantic version strings such as v1.2.0 / 1.2.0.0.
// It returns -1 if a<b, 0 if equal, 1 if a>b. Build metadata is ignored;
// a release without prerelease suffix sorts above the same core with one.
func CompareVersions(a, b string) int {
	coreA, preA := splitVersion(a)
	coreB, preB := splitVersion(b)
	pa := strings.Split(coreA, ".")
	pb := strings.Split(coreB, ".")
	n := len(pa)
	if len(pb) > n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		va, vb := 0, 0
		if i < len(pa) {
			va, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			vb, _ = strconv.Atoi(pb[i])
		}
		if va < vb {
			return -1
		}
		if va > vb {
			return 1
		}
	}
	if preA == preB {
		return 0
	}
	if preA == "" {
		return 1
	}
	if preB == "" {
		return -1
	}
	sa := strings.Split(preA, ".")
	sb := strings.Split(preB, ".")
	n = len(sa)
	if len(sb) > n {
		n = len(sb)
	}
	for i := 0; i < n; i++ {
		if i >= len(sa) {
			return -1
		}
		if i >= len(sb) {
			return 1
		}
		ia, era := strconv.Atoi(sa[i])
		ib, erb := strconv.Atoi(sb[i])
		switch {
		case era == nil && erb == nil:
			if ia < ib {
				return -1
			}
			if ia > ib {
				return 1
			}
		case era == nil:
			return -1 // numeric identifiers sort below alphanumeric ones
		case erb == nil:
			return 1
		default:
			if sa[i] < sb[i] {
				return -1
			}
			if sa[i] > sb[i] {
				return 1
			}
		}
	}
	return 0
}

func splitVersion(v string) (core, prerelease string) {
	v = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(v, "v"), "V"))
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i]
	}
	if i := strings.IndexByte(v, '-'); i >= 0 {
		return v[:i], v[i+1:]
	}
	return v, ""
}