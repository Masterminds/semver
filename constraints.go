package semver

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// Constraints is one or more constraint that a semantic version can be
// checked against.
type Constraints struct {
	constraints [][]*constraint
	containsPre []bool

	// IncludePrerelease specifies if pre-releases should be included in
	// the results. Note, if a constraint range has a prerelease than
	// prereleases will be included for that AND group even if this is
	// set to false.
	IncludePrerelease bool
}

// MaxConstraintLen is the maximum allowed length of a constraint string.
const MaxConstraintLen = 512

// MaxConstraintGroups is the maximum number of OR groups allowed in a
// constraint string.
const MaxConstraintGroups = 32

// ErrConstraintTooLong is returned when a constraint string exceeds the
// maximum allowed length.
var ErrConstraintTooLong = fmt.Errorf("constraint string is too long (max %d bytes)", MaxConstraintLen)

// ErrTooManyConstraintGroups is returned when a constraint string contains
// too many OR groups.
var ErrTooManyConstraintGroups = fmt.Errorf("too many constraint groups (max %d)", MaxConstraintGroups)

// NewConstraint returns a Constraints instance that a Version instance can
// be checked against. If there is a parse error it will be returned.
func NewConstraint(c string) (*Constraints, error) {

	if len(c) > MaxConstraintLen {
		return nil, ErrConstraintTooLong
	}

	// Rewrite - ranges into a comparison operation.
	c = rewriteRange(c)

	ors := strings.Split(c, "||")
	if len(ors) > MaxConstraintGroups {
		return nil, ErrTooManyConstraintGroups
	}
	lenors := len(ors)
	or := make([][]*constraint, lenors)
	hasPre := make([]bool, lenors)
	for k, v := range ors {
		result, err := parseConstraintGroup(v)
		if err != nil {
			return nil, err
		}

		for _, c := range result {
			// If one of the constraints has a prerelease record this.
			// This information is used when checking all in an "and"
			// group to ensure they all check for prereleases.
			if c.con.pre != "" {
				hasPre[k] = true
				break
			}
		}
		or[k] = result
	}

	o := &Constraints{
		constraints: or,
		containsPre: hasPre,
	}
	return o, nil
}

// Check tests if a version satisfies the constraints.
func (cs Constraints) Check(v *Version) bool {
	// TODO(mattfarina): For v4 of this library consolidate the Check and Validate
	// functions as the underlying functions make that possible now.
	// loop over the ORs and check the inner ANDs
	for i, o := range cs.constraints {
		joy := true
		for _, c := range o {
			if ok, _ := c.meets(v, (cs.IncludePrerelease || cs.containsPre[i])); !ok {
				joy = false
				break
			}
		}

		if joy {
			return true
		}
	}

	return false
}

// Validate checks if a version satisfies a constraint. If not a slice of
// reasons for the failure are returned in addition to a bool.
func (cs Constraints) Validate(v *Version) (bool, []error) {
	// loop over the ORs and check the inner ANDs
	var e []error

	// Capture the prerelease message only once. When it happens the first time
	// this var is marked
	var prerelesase bool
	for i, o := range cs.constraints {
		joy := true
		for _, c := range o {
			// Before running the check handle the case there the version is
			// a prerelease and the check is not searching for prereleases.
			if !cs.IncludePrerelease && !cs.containsPre[i] && v.pre != "" {
				if !prerelesase {
					e = append(e, prereleaseError(v))
					prerelesase = true
				}
				joy = false

			} else {

				if _, err := c.check(v, (cs.IncludePrerelease || cs.containsPre[i])); err != nil {
					e = append(e, err)
					joy = false
				}
			}
		}

		if joy {
			return true, []error{}
		}
	}

	return false, e
}

func (cs Constraints) String() string {
	var buf strings.Builder

	for k, v := range cs.constraints {
		if k > 0 {
			buf.WriteString(" || ")
		}
		for kk, c := range v {
			// Space separate the AND conditions
			if kk > 0 {
				buf.WriteString(" ")
			}
			buf.WriteString(c.origfunc)
			buf.WriteString(c.orig)
		}
	}

	return buf.String()
}

// UnmarshalText implements the encoding.TextUnmarshaler interface.
func (cs *Constraints) UnmarshalText(text []byte) error {
	temp, err := NewConstraint(string(text))
	if err != nil {
		return err
	}

	*cs = *temp

	return nil
}

// MarshalText implements the encoding.TextMarshaler interface.
func (cs Constraints) MarshalText() ([]byte, error) {
	return []byte(cs.String()), nil
}

const cvRegex string = `v?([0-9|x|X|\*]+)(\.[0-9|x|X|\*]+)?(\.[0-9|x|X|\*]+)?` +
	`(-([0-9A-Za-z\-]+(\.[0-9A-Za-z\-]+)*))?` +
	`(\+([0-9A-Za-z\-]+(\.[0-9A-Za-z\-]+)*))?`

// The regex for a hyphen range (e.g., 1.2 - 3) is compiled the first time a
// range is used so that programs that never use one do not pay for it on startup.
var (
	constraintRangeOnce  sync.Once
	constraintRangeRegex *regexp.Regexp
)

// An individual constraint
type constraint struct {
	// The version used in the constraint check. For example, if a constraint
	// is '<= 2.0.0' the con a version instance representing 2.0.0.
	con *Version

	// The original parsed version (e.g., 4.x from != 4.x)
	orig string

	// The original operator for the constraint
	origfunc string

	// When an x is used as part of the version (e.g., 1.x)
	minorDirty bool
	dirty      bool
	patchDirty bool
}

// Check if a version meets the constraint. If not, the error is the reason. When
// the reason is not needed use meets, as creating the error is far slower than the
// check.
func (c *constraint) check(v *Version, includePre bool) (bool, error) {
	ok, reason := c.meets(v, includePre)
	if ok {
		return true, nil
	}
	if reason == failPrerelease {
		return false, prereleaseError(v)
	}
	return false, fmt.Errorf(failFormats[reason], v, c.orig)
}

// meets reports if a version meets the constraint and, if it does not, why.
//
// The functions are called directly, rather than looked up in a map, so that the
// compiler can tell they do not hold on to v. That lets a caller parse a version
// and check it without the version being allocated on the heap.
func (c *constraint) meets(v *Version, includePre bool) (bool, failReason) {
	switch c.origfunc {
	case "!=":
		return constraintNotEqual(v, c, includePre)
	case ">":
		return constraintGreaterThan(v, c, includePre)
	case "<":
		return constraintLessThan(v, c, includePre)
	case ">=", "=>":
		return constraintGreaterThanEqual(v, c, includePre)
	case "<=", "=<":
		return constraintLessThanEqual(v, c, includePre)
	case "~", "~>":
		return constraintTilde(v, c, includePre)
	case "^":
		return constraintCaret(v, c, includePre)
	default: // An empty string or =
		return constraintTildeOrEqual(v, c, includePre)
	}
}

func prereleaseError(v *Version) error {
	return fmt.Errorf("%q is a prerelease version and the constraint is only looking for release versions", v)
}

// failReason is why a version does not meet a constraint.
type failReason uint8

const (
	failNone failReason = iota
	failPrerelease
	failEqual
	failNotEqual
	failLess
	failLessOrEqual
	failGreater
	failGreaterOrEqual
	failMajor
	failMajorMinor
	failMinor
	failCaretMinor // ^0.y.z needs the same minor version
	failCaretPatch // ^0.0.z needs the same patch version
)

// failFormats has the message for each failReason. They are formatted with the
// version and the constraint. For failPrerelease see prereleaseError.
var failFormats = [...]string{
	failEqual:          "%q is equal to %q",
	failNotEqual:       "%q is not equal to %q",
	failLess:           "%q is less than %q",
	failLessOrEqual:    "%q is less than or equal to %q",
	failGreater:        "%q is greater than %q",
	failGreaterOrEqual: "%q is greater than or equal to %q",
	failMajor:          "%q does not have same major version as %q",
	failMajorMinor:     "%q does not have same major and minor version as %q",
	failMinor:          "%q does not have same minor version as %q",
	failCaretMinor:     "%q does not have same minor version as %q. Expected minor versions to match when constraint major version is 0",
	failCaretPatch:     "%q does not equal %q. Expect version and constraint to equal when major and minor versions are 0",
}

var errConstraintParser = errors.New("constraint parser error")

// parseConstraintGroup parses the constraints that are ANDed together, such as
// ">= 2.1, < 3". They are separated by whitespace, a comma, or both.
func parseConstraintGroup(g string) ([]*constraint, error) {
	// Most groups have one or two constraints.
	cs := make([]*constraint, 0, 2)

	// Something that does not look like a constraint anywhere in the group is
	// reported ahead of a constraint with an invalid version. The latter is held
	// here until the whole group has been read.
	var verErr error

	rest := trimSpaceLeft(g)
	for {
		var op string
		op, rest = cutConstraintOp(rest)

		cv, after, ok := cutConstraintVersion(trimSpaceLeft(rest))
		if !ok {
			return nil, fmt.Errorf("improper constraint: %q", g)
		}

		if verErr == nil {
			var c *constraint
			c, verErr = newConstraint(op, cv)
			cs = append(cs, c)
		}

		rest = trimSpaceLeft(after)
		if rest == "" {
			if verErr != nil {
				return nil, verErr
			}
			return cs, nil
		}

		if rest[0] == ',' {
			rest = trimSpaceLeft(rest[1:])
		} else if len(rest) == len(after) {
			// There was nothing to separate the constraint from what follows.
			return nil, fmt.Errorf("improper constraint: %q", g)
		}
	}
}

// constraintVersion holds the pieces of the version in a constraint.
type constraintVersion struct {
	orig string
	versionParts
}

// cutConstraintOp cuts the operator from the start of s. It is an empty string
// when there is not one.
func cutConstraintOp(s string) (op, rest string) {
	// The operators are at most 2 characters. Try the longest first.
	for n := 2; n > 0; n-- {
		if len(s) >= n {
			switch s[:n] {
			case "!=", ">=", "=>", "<=", "=<", "~>", "=", ">", "<", "~", "^":
				return s[:n], s[n:]
			}
		}
	}
	return "", s
}

// cutConstraintVersion cuts the version from the start of s. It takes the
// longest version it can and leaves anything else, such as a trailing dot, in
// rest. It is false if s does not start with a version.
func cutConstraintVersion(s string) (cv constraintVersion, rest string, ok bool) {
	i := 0
	if strings.HasPrefix(s, "v") {
		i++
	}

	for {
		start := i
		for i < len(s) && isConstraintSeg(s[i]) {
			i++
		}
		if i == start {
			return cv, s, false
		}
		cv.segs[cv.n] = s[start:i]
		cv.n++

		// A dot is only part of the version if a segment follows it.
		if cv.n == len(cv.segs) || i+1 >= len(s) || s[i] != '.' || !isConstraintSeg(s[i+1]) {
			break
		}
		i++
	}

	if i < len(s) && s[i] == '-' {
		if n := identifiersLen(s[i+1:]); n > 0 {
			cv.pre = s[i+1 : i+1+n]
			i += 1 + n
		}
	}
	if i < len(s) && s[i] == '+' {
		if n := identifiersLen(s[i+1:]); n > 0 {
			cv.metadata = s[i+1 : i+1+n]
			i += 1 + n
		}
	}

	cv.orig = s[:i]
	return cv, s[i:], true
}

// identifiersLen returns the length of the dot separated identifiers, as found
// in a prerelease or metadata, at the start of s.
func identifiersLen(s string) int {
	n := 0
	for n < len(s) {
		if !isAllowed(s[n]) && (s[n] != '.' || n == 0 || n+1 == len(s) || !isAllowed(s[n-1]) || !isAllowed(s[n+1])) {
			break
		}
		n++
	}
	return n
}

// isConstraintSeg reports if c can be in a numeric segment of a constraint. A |
// is included so that a constraint such as 1|2 continues to be a constraint with
// an invalid version.
func isConstraintSeg(c byte) bool {
	return isNum(c) || c == 'x' || c == 'X' || c == '*' || c == '|'
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\f' || c == '\r'
}

func trimSpaceLeft(s string) string {
	for s != "" && isSpace(s[0]) {
		s = s[1:]
	}
	return s
}

func newConstraint(op string, cv constraintVersion) (*constraint, error) {
	c := &constraint{
		orig:     cv.orig,
		origfunc: op,
	}
	con := &Version{
		pre:      cv.pre,
		original: cv.orig,
	}

	// A wildcard, or a missing segment, is a 0 in the version. So is everything
	// after it.
	n := cv.n
	for i, s := range cv.segs[:cv.n] {
		if isX(s) {
			n = i
			break
		}
	}
	c.dirty = n < 3
	c.minorDirty = n == 1
	c.patchDirty = n == 2

	// The limit on the length of a version is for the version with the 0's
	// filled in.
	verLen := len(cv.orig)
	if n == 3 {
		con.metadata = cv.metadata
	} else {
		verLen = len("..") + (3 - n)
		for _, s := range cv.segs[:n] {
			verLen += len(s)
		}
		if cv.pre != "" {
			verLen += len("-") + len(cv.pre)
		}
	}
	if verLen > MaxVersionLen {
		return nil, errConstraintParser
	}

	var nums [3]uint64
	for i, s := range cv.segs[:n] {
		if !CoerceNewVersion && hasLeadingZero(s) {
			return nil, errConstraintParser
		}

		var err error
		if nums[i], err = strconv.ParseUint(s, 10, 64); err != nil {
			return nil, errConstraintParser
		}
	}
	con.major, con.minor, con.patch = nums[0], nums[1], nums[2]

	if con.pre != "" && validatePrerelease(con.pre) != nil {
		return nil, errConstraintParser
	}

	c.con = con
	return c, nil
}

// Constraint functions
func constraintNotEqual(v *Version, c *constraint, includePre bool) (bool, failReason) {
	// The existence of prereleases is checked at the group level and passed in.
	// Exit early if the version has a prerelease but those are to be ignored.
	if v.Prerelease() != "" && !includePre {
		return false, failPrerelease
	}

	if c.dirty {
		if c.con.Major() != v.Major() {
			return true, failNone
		}
		if c.con.Minor() != v.Minor() && !c.minorDirty {
			return true, failNone
		} else if c.minorDirty {
			return false, failEqual
		} else if c.con.Patch() != v.Patch() && !c.patchDirty {
			return true, failNone
		} else if c.patchDirty {
			// An unqualified patch range excludes every prerelease in that range.
			// Comparing against an empty constraint prerelease would incorrectly
			// treat every candidate prerelease as unequal.
			if c.con.Prerelease() == "" {
				return false, failEqual
			}

			// Need to handle prereleases if present
			if v.Prerelease() != "" || c.con.Prerelease() != "" {
				eq := comparePrerelease(v.Prerelease(), c.con.Prerelease()) != 0
				if eq {
					return true, failNone
				}
				return false, failEqual
			}
			return false, failEqual
		}
	}

	eq := v.Equal(c.con)
	if eq {
		return false, failEqual
	}

	return true, failNone
}

func constraintGreaterThan(v *Version, c *constraint, includePre bool) (bool, failReason) {

	// The existence of prereleases is checked at the group level and passed in.
	// Exit early if the version has a prerelease but those are to be ignored.
	if v.Prerelease() != "" && !includePre {
		return false, failPrerelease
	}

	var eq bool

	if !c.dirty {
		eq = v.Compare(c.con) == 1
		if eq {
			return true, failNone
		}
		return false, failLessOrEqual
	}

	if v.Major() > c.con.Major() {
		return true, failNone
	} else if v.Major() < c.con.Major() {
		return false, failLessOrEqual
	} else if c.minorDirty {
		// This is a range case such as >11. When the version is something like
		// 11.1.0 is it not > 11. For that we would need 12 or higher
		return false, failLessOrEqual
	} else if c.patchDirty {
		// This is for ranges such as >11.1. A version of 11.1.1 is not greater
		// which one of 11.2.1 is greater
		eq = v.Minor() > c.con.Minor()
		if eq {
			return true, failNone
		}
		return false, failLessOrEqual
	}

	// If we have gotten here we are not comparing pre-preleases and can use the
	// Compare function to accomplish that.
	eq = v.Compare(c.con) == 1
	if eq {
		return true, failNone
	}
	return false, failLessOrEqual
}

func constraintLessThan(v *Version, c *constraint, includePre bool) (bool, failReason) {
	// The existence of prereleases is checked at the group level and passed in.
	// Exit early if the version has a prerelease but those are to be ignored.
	if v.Prerelease() != "" && !includePre {
		return false, failPrerelease
	}

	eq := v.Compare(c.con) < 0
	if eq {
		return true, failNone
	}
	return false, failGreaterOrEqual
}

func constraintGreaterThanEqual(v *Version, c *constraint, includePre bool) (bool, failReason) {

	// The existence of prereleases is checked at the group level and passed in.
	// Exit early if the version has a prerelease but those are to be ignored.
	if v.Prerelease() != "" && !includePre {
		return false, failPrerelease
	}

	eq := v.Compare(c.con) >= 0
	if eq {
		return true, failNone
	}
	return false, failLess
}

func constraintLessThanEqual(v *Version, c *constraint, includePre bool) (bool, failReason) {
	// The existence of prereleases is checked at the group level and passed in.
	// Exit early if the version has a prerelease but those are to be ignored.
	if v.Prerelease() != "" && !includePre {
		return false, failPrerelease
	}

	var eq bool

	if !c.dirty {
		eq = v.Compare(c.con) <= 0
		if eq {
			return true, failNone
		}
		return false, failGreater
	}

	if v.Major() > c.con.Major() {
		return false, failGreater
	} else if v.Major() == c.con.Major() && v.Minor() > c.con.Minor() && !c.minorDirty {
		return false, failGreater
	}

	return true, failNone
}

// ~*, ~>* --> >= 0.0.0 (any)
// ~2, ~2.x, ~2.x.x, ~>2, ~>2.x ~>2.x.x --> >=2.0.0, <3.0.0
// ~2.0, ~2.0.x, ~>2.0, ~>2.0.x --> >=2.0.0, <2.1.0
// ~1.2, ~1.2.x, ~>1.2, ~>1.2.x --> >=1.2.0, <1.3.0
// ~1.2.3, ~>1.2.3 --> >=1.2.3, <1.3.0
// ~1.2.0, ~>1.2.0 --> >=1.2.0, <1.3.0
func constraintTilde(v *Version, c *constraint, includePre bool) (bool, failReason) {
	// The existence of prereleases is checked at the group level and passed in.
	// Exit early if the version has a prerelease but those are to be ignored.
	if v.Prerelease() != "" && !includePre {
		return false, failPrerelease
	}

	if v.LessThan(c.con) {
		return false, failLess
	}

	// ~0.0.0 is a special case where all constraints are accepted. It's
	// equivalent to >= 0.0.0.
	if c.con.Major() == 0 && c.con.Minor() == 0 && c.con.Patch() == 0 &&
		!c.minorDirty && !c.patchDirty {
		return true, failNone
	}

	if v.Major() != c.con.Major() {
		return false, failMajor
	}

	if v.Minor() != c.con.Minor() && !c.minorDirty {
		return false, failMajorMinor
	}

	return true, failNone
}

// When there is a .x (dirty) status it automatically opts in to ~. Otherwise
// it's a straight =
func constraintTildeOrEqual(v *Version, c *constraint, includePre bool) (bool, failReason) {
	// The existence of prereleases is checked at the group level and passed in.
	// Exit early if the version has a prerelease but those are to be ignored.
	if v.Prerelease() != "" && !includePre {
		return false, failPrerelease
	}

	if c.dirty {
		return constraintTilde(v, c, includePre)
	}

	eq := v.Equal(c.con)
	if eq {
		return true, failNone
	}

	return false, failNotEqual
}

// ^*      -->  (any)
// ^1.2.3  -->  >=1.2.3 <2.0.0
// ^1.2    -->  >=1.2.0 <2.0.0
// ^1      -->  >=1.0.0 <2.0.0
// ^0.2.3  -->  >=0.2.3 <0.3.0
// ^0.2    -->  >=0.2.0 <0.3.0
// ^0.0.3  -->  >=0.0.3 <0.0.4
// ^0.0    -->  >=0.0.0 <0.1.0
// ^0      -->  >=0.0.0 <1.0.0
func constraintCaret(v *Version, c *constraint, includePre bool) (bool, failReason) {
	// The existence of prereleases is checked at the group level and passed in.
	// Exit early if the version has a prerelease but those are to be ignored.
	if v.Prerelease() != "" && !includePre {
		return false, failPrerelease
	}

	// This less than handles prereleases
	if v.LessThan(c.con) {
		return false, failLess
	}

	var eq bool

	// ^ when the major > 0 is >=x.y.z < x+1
	if c.con.Major() > 0 || c.minorDirty {

		// ^ has to be within a major range for > 0. Everything less than was
		// filtered out with the LessThan call above. This filters out those
		// that greater but not within the same major range.
		eq = v.Major() == c.con.Major()
		if eq {
			return true, failNone
		}
		return false, failMajor
	}

	// ^ when the major is 0 and minor > 0 is >=0.y.z < 0.y+1
	if c.con.Major() == 0 && v.Major() > 0 {
		return false, failMajor
	}
	// If the con Minor is > 0 it is not dirty
	if c.con.Minor() > 0 || c.patchDirty {
		eq = v.Minor() == c.con.Minor()
		if eq {
			return true, failNone
		}
		return false, failCaretMinor
	}
	// ^ when the minor is 0 and minor > 0 is =0.0.z
	if c.con.Minor() == 0 && v.Minor() > 0 {
		return false, failMinor
	}

	// At this point the major is 0 and the minor is 0 and not dirty. The patch
	// is not dirty so we need to check if they are equal. If they are not equal
	eq = c.con.Patch() == v.Patch()
	if eq {
		return true, failNone
	}
	return false, failCaretPatch
}

func isX(x string) bool {
	switch x {
	case "x", "*", "X":
		return true
	default:
		return false
	}
}

func rewriteRange(i string) string {
	if !hasSpacedHyphen(i) {
		return i
	}

	constraintRangeOnce.Do(func() {
		constraintRangeRegex = regexp.MustCompile(fmt.Sprintf(
			`\s*(%s)\s+-\s+(%s)\s*`,
			cvRegex, cvRegex))
	})

	m := constraintRangeRegex.FindAllStringSubmatch(i, -1)
	if m == nil {
		return i
	}
	o := i
	for _, v := range m {
		t := fmt.Sprintf(">= %s, <= %s ", v[1], v[11])
		o = strings.Replace(o, v[0], t, 1)
	}

	return o
}

// hasSpacedHyphen reports if s has a hyphen with whitespace on both sides, which
// is required for a range. A hyphen in a prerelease, such as >=1.2-0, does not.
func hasSpacedHyphen(s string) bool {
	for i := 1; i < len(s)-1; i++ {
		if s[i] == '-' && isSpace(s[i-1]) && isSpace(s[i+1]) {
			return true
		}
	}
	return false
}
