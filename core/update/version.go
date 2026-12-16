// Package update is how a Kedalio install learns that a newer release exists and replaces itself with it: the version
// rules, the download from the project's GitHub releases, the checks before anything is replaced, and the daily notice.
// It only uses the standard library and never opens the database except for the notice's two small keys.
package update

import (
	"regexp"
	"strconv"
	"strings"
)

// Kind is what a build calls itself.
type Kind int

const (
	// Dev is a build that is not a release: no version, `dev`, or a `git describe` string such as v1.8.0-3-gabc1234.
	Dev Kind = iota
	// Pre is a prerelease of a version (1.9.0-rc.1).
	Pre
	// Stable is X.Y.Z.
	Stable
)

// Version is a parsed X.Y.Z[-pre].
type Version struct {
	Major, Minor, Patch uint64
	Pre                 string
}

func (v Version) String() string {
	s := strconv.FormatUint(v.Major, 10) + "." + strconv.FormatUint(v.Minor, 10) + "." + strconv.FormatUint(v.Patch, 10)
	if v.Pre != "" {
		s += "-" + v.Pre
	}
	return s
}

// the numbers are at most six digits, so none can overflow and a hostile tag cannot be long
var (
	buildRe = regexp.MustCompile(`^v?([0-9]{1,6})\.([0-9]{1,6})\.([0-9]{1,6})(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$`)
	tagRe   = regexp.MustCompile(`^v([0-9]{1,6})\.([0-9]{1,6})\.([0-9]{1,6})$`)
	// what `git describe --tags --always --dirty` appends to a tag: -<commits>-g<hash> and/or -dirty, after a plain version or
	// after a prerelease (1.9.0-rc.1-3-gabc1234), so it is looked for at the end of the prerelease part
	describeRe = regexp.MustCompile(`(^|-)([0-9]+-g[0-9a-f]+(-dirty)?|dirty)$`)
)

func fromMatch(m []string) Version {
	n := func(s string) uint64 { v, _ := strconv.ParseUint(s, 10, 64); return v }
	v := Version{Major: n(m[1]), Minor: n(m[2]), Patch: n(m[3])}
	if len(m) > 4 {
		v.Pre = m[4]
	}
	return v
}

// ParseTag reads a release tag from outside: exactly vX.Y.Z, nothing else (no prerelease, no suffix, no spaces).
func ParseTag(tag string) (Version, bool) {
	m := tagRe.FindStringSubmatch(tag)
	if m == nil {
		return Version{}, false
	}
	return fromMatch(m), true
}

// ParseBuild reads the version a running build was stamped with (-X main.version, without the v the tag has).
func ParseBuild(s string) (Version, Kind) {
	m := buildRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return Version{}, Dev
	}
	v := fromMatch(m)
	switch {
	case v.Pre == "":
		return v, Stable
	case describeRe.MatchString(v.Pre):
		return v, Dev
	}
	return v, Pre
}

// Compare is -1, 0 or 1 by SemVer precedence: the numbers first, then a version with a prerelease is below the same
// one without, and prerelease identifiers go one by one (numbers by value and below words, words by bytes).
func Compare(a, b Version) int {
	for _, p := range [][2]uint64{{a.Major, b.Major}, {a.Minor, b.Minor}, {a.Patch, b.Patch}} {
		if p[0] != p[1] {
			if p[0] < p[1] {
				return -1
			}
			return 1
		}
	}
	switch {
	case a.Pre == b.Pre:
		return 0
	case a.Pre == "":
		return 1
	case b.Pre == "":
		return -1
	}
	x, y := strings.Split(a.Pre, "."), strings.Split(b.Pre, ".")
	for i := 0; i < len(x) && i < len(y); i++ {
		if c := compareIdent(x[i], y[i]); c != 0 {
			return c
		}
	}
	switch {
	case len(x) < len(y):
		return -1
	case len(x) > len(y):
		return 1
	}
	return 0
}

func compareIdent(a, b string) int {
	an, aerr := strconv.ParseUint(a, 10, 64)
	bn, berr := strconv.ParseUint(b, 10, 64)
	switch {
	case aerr == nil && berr == nil:
		if an < bn {
			return -1
		} else if an > bn {
			return 1
		}
		return 0
	case aerr == nil:
		return -1
	case berr == nil:
		return 1
	}
	return strings.Compare(a, b)
}

// Verdict is what comparing the running build with the latest release says.
type Verdict int

const (
	// Newer: the latest release is above this build.
	Newer Verdict = iota
	// Current: the same version.
	Current
	// Ahead: this build is above the latest release (a prerelease of the next one, or one cut after it); never replaced.
	Ahead
	// DevBuild: the build has no release version to compare.
	DevBuild
)

// Judge compares the build's version string with the latest tag, which must already be a valid vX.Y.Z.
func Judge(build string, latest Version) Verdict {
	v, kind := ParseBuild(build)
	if kind == Dev {
		return DevBuild
	}
	switch Compare(v, latest) {
	case 0:
		return Current
	case 1:
		return Ahead
	}
	return Newer
}
