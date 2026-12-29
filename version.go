package semver

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// CoerceNewVersion sets if leading 0's are allowd in the version part. Leading 0's are
// not allowed in a valid semantic version. When set to true, NewVersion will coerce
// leading 0's into a valid version.
var CoerceNewVersion = true

// DetailedNewVersionErrors specifies if detailed errors are returned from the NewVersion
// function. This is used when CoerceNewVersion is set to false. If set to false
// ErrInvalidSemVer is returned for an invalid version. This does not apply to
// StrictNewVersion. Setting this function to false returns errors more quickly.
var DetailedNewVersionErrors = true

var (
	// ErrInvalidSemVer is returned a version is found to be invalid when
	// being parsed.
	ErrInvalidSemVer = errors.New("invalid semantic version")

	// ErrEmptyString is returned when an empty string is passed in for parsing.
	ErrEmptyString = errors.New("version string empty")

	// ErrInvalidCharacters is returned when invalid characters are found as
	// part of a version
	ErrInvalidCharacters = errors.New("invalid characters in version")

	// ErrSegmentStartsZero is returned when a version segment starts with 0.
	// This is invalid in SemVer.
	ErrSegmentStartsZero = errors.New("version segment starts with 0")

	// ErrInvalidMetadata is returned when the metadata is an invalid format
	ErrInvalidMetadata = errors.New("invalid metadata string")

	// ErrInvalidPrerelease is returned when the pre-release is an invalid format
	ErrInvalidPrerelease = errors.New("invalid prerelease string")

	// ErrVersionTooLong is returned when a version string exceeds the
	// maximum allowed length.
	ErrVersionTooLong = fmt.Errorf("version string is too long (max %d bytes)", MaxVersionLen)

	// ErrIncrementOverflow is returned when incrementing a version segment
	// would exceed the maximum value of a uint64. Errors returned by
	// IncMajorE, IncMinorE, and IncPatchE wrap this value and name the segment
	// that overflowed, so they can be detected with errors.Is.
	ErrIncrementOverflow = errors.New("version increment would overflow uint64")
)

// MaxVersionLen is the maximum allowed length of a version string. This guards
// against unbounded input causing excessive memory allocations during parsing.
const MaxVersionLen = 256

// Version represents a single semantic version.
type Version struct {
	major, minor, patch uint64
	pre                 string
	metadata            string
	original            string
}

// StrictNewVersion parses a given version and returns an instance of Version or
// an error if unable to parse the version. Only parses valid semantic versions.
// Performs checking that can find errors within the version.
// If you want to coerce a version such as 1 or 1.2 and parse it as the 1.x
// releases of semver did, use the NewVersion() function.
func StrictNewVersion(v string) (*Version, error) {
	// The parsing is in a separate method to keep this function small enough to
	// be inlined. See the note in NewVersion.
	var sv Version
	if err := sv.parseStrict(v); err != nil {
		return nil, err
	}
	return &sv, nil
}

// parseStrict sets v from a string that must be a valid semantic version. On
// error v is not modified.
func (v *Version) parseStrict(s string) error {
	// Parsing here does not use RegEx in order to increase performance and reduce
	// allocations.

	if len(s) == 0 {
		return ErrEmptyString
	}

	if len(s) > MaxVersionLen {
		return ErrVersionTooLong
	}

	// Split the parts into [0]major, [1]minor, and [2]patch,prerelease,build
	var parts [3]string
	var ok bool
	if parts[0], parts[2], ok = strings.Cut(s, "."); !ok {
		return ErrInvalidSemVer
	}
	if parts[1], parts[2], ok = strings.Cut(parts[2], "."); !ok {
		return ErrInvalidSemVer
	}

	// Extract build metadata
	var pre, metadata string
	if parts[2], metadata, ok = strings.Cut(parts[2], "+"); ok {
		if err := validateMetadata(metadata); err != nil {
			return err
		}
	}

	// Extract build prerelease
	if parts[2], pre, ok = strings.Cut(parts[2], "-"); ok {
		if err := validatePrerelease(pre); err != nil {
			return err
		}
	}

	// Validate the number segments are valid. This includes only having positive
	// numbers and no leading 0's.
	for _, p := range parts {
		if !containsOnlyNum(p) {
			return ErrInvalidCharacters
		}

		if hasLeadingZero(p) {
			return ErrSegmentStartsZero
		}
	}

	// Extract major, minor, and patch
	var nums [3]uint64
	for i, p := range parts {
		var err error
		if nums[i], err = strconv.ParseUint(p, 10, 64); err != nil {
			return err
		}
	}

	*v = Version{
		major:    nums[0],
		minor:    nums[1],
		patch:    nums[2],
		pre:      pre,
		metadata: metadata,
		original: s,
	}
	return nil
}

// NewVersion parses a given version and returns an instance of Version or
// an error if unable to parse the version. If the version is SemVer-ish it
// attempts to convert it to SemVer. If you want  to validate it was a strict
// semantic version at parse time see StrictNewVersion().
func NewVersion(v string) (*Version, error) {
	// The parsing is in a separate method to keep this function small enough to
	// be inlined. When it is, a caller whose Version does not escape (e.g., one
	// that parses two versions only to compare them while sorting) does not need
	// a heap allocation for it.
	var sv Version
	if err := sv.parse(v); err != nil {
		return nil, err
	}
	return &sv, nil
}

// parse sets v from a SemVer-ish version. On error v is not modified.
func (v *Version) parse(s string) error {
	if len(s) > MaxVersionLen {
		return ErrVersionTooLong
	}

	parts, ok := splitVersion(s)
	if !ok {
		return ErrInvalidSemVer
	}
	segs := parts.segs[:parts.n]

	// The characters in the prerelease were checked when splitting the version.
	// This catches numeric identifiers with a leading 0. Metadata has no rules
	// beyond the characters.
	var preErr error
	if parts.pre != "" {
		preErr = validatePrerelease(parts.pre)
	}

	// Without detailed errors, a leading 0 in a segment or in a numeric
	// prerelease identifier returns ErrInvalidSemVer, whatever else is wrong
	// with the version. A segment too large for a uint64 still returns the
	// error from parsing it.
	if !CoerceNewVersion && !DetailedNewVersionErrors {
		if preErr != nil {
			return ErrInvalidSemVer
		}
		for _, seg := range segs {
			if hasLeadingZero(seg) {
				return ErrInvalidSemVer
			}
		}
	}

	// Missing minor and patch segments are left as 0.
	var nums [3]uint64
	for i, seg := range segs {
		if !CoerceNewVersion && hasLeadingZero(seg) {
			return ErrSegmentStartsZero
		}

		var err error
		if nums[i], err = strconv.ParseUint(seg, 10, 64); err != nil {
			return fmt.Errorf("error parsing version segment: %w", err)
		}
	}

	// A segment error is returned before a prerelease error.
	if preErr != nil {
		return preErr
	}

	*v = Version{
		major:    nums[0],
		minor:    nums[1],
		patch:    nums[2],
		pre:      parts.pre,
		metadata: parts.metadata,
		original: s,
	}
	return nil
}

// versionParts holds the pieces of a version string before they are parsed.
type versionParts struct {
	segs [3]string // major, minor, and patch
	n    int       // The number of segs that are present

	pre, metadata string
}

// splitVersion splits a SemVer-ish version into its parts. A version is an
// optional v, one to three numeric segments, and an optional prerelease and
// metadata. It is false when v does not have that shape. Rules beyond the shape,
// such as those for leading 0's, are left to the caller.
//
// RegEx is not used here in order to increase performance and reduce
// allocations.
func splitVersion(v string) (versionParts, bool) {
	var p versionParts
	var found bool
	v = strings.TrimPrefix(v, "v")

	// Metadata is removed first because it can contain a -.
	if v, p.metadata, found = strings.Cut(v, "+"); found && !validIdentifiers(p.metadata) {
		return p, false
	}

	if v, p.pre, found = strings.Cut(v, "-"); found && !validIdentifiers(p.pre) {
		return p, false
	}

	for more := true; more; p.n++ {
		if p.n == len(p.segs) {
			return p, false
		}

		var seg string
		seg, v, more = strings.Cut(v, ".")
		if seg == "" || !containsOnlyNum(seg) {
			return p, false
		}
		p.segs[p.n] = seg
	}

	return p, true
}

// New creates a new instance of Version with each of the parts passed in as
// arguments instead of parsing a version string.
// Note, New does not validate prerelease or metadata. Incorrect information can
// be passed in.
func New(major, minor, patch uint64, pre, metadata string) *Version {
	v := Version{
		major:    major,
		minor:    minor,
		patch:    patch,
		pre:      pre,
		metadata: metadata,
		original: "",
	}

	v.original = v.String()

	// TODO: In the next semver major version validate the pre and metadata. Return error if there is one.
	return &v
}

// MustParse parses a given version and panics on error.
func MustParse(v string) *Version {
	sv, err := NewVersion(v)
	if err != nil {
		panic(err)
	}
	return sv
}

// String converts a Version object to a string.
// Note, if the original version contained a leading v this version will not.
// See the Original() method to retrieve the original value. Semantic Versions
// don't contain a leading v per the spec. Instead it's optional on
// implementation.
func (v Version) String() string {
	// The buffer is large enough for three of the largest segments. It is only
	// moved to the heap when there is a long prerelease or metadata.
	var b [64]byte
	buf := strconv.AppendUint(b[:0], v.major, 10)
	buf = append(buf, '.')
	buf = strconv.AppendUint(buf, v.minor, 10)
	buf = append(buf, '.')
	buf = strconv.AppendUint(buf, v.patch, 10)
	if v.pre != "" {
		buf = append(buf, '-')
		buf = append(buf, v.pre...)
	}
	if v.metadata != "" {
		buf = append(buf, '+')
		buf = append(buf, v.metadata...)
	}

	return string(buf)
}

// Original returns the original value passed in to be parsed.
func (v *Version) Original() string {
	return v.original
}

// Major returns the major version.
func (v Version) Major() uint64 {
	return v.major
}

// Minor returns the minor version.
func (v Version) Minor() uint64 {
	return v.minor
}

// Patch returns the patch version.
func (v Version) Patch() uint64 {
	return v.patch
}

// Prerelease returns the pre-release version.
func (v Version) Prerelease() string {
	return v.pre
}

// Metadata returns the metadata on the version.
func (v Version) Metadata() string {
	return v.metadata
}

// originalVPrefix returns the original 'v' prefix if any.
func (v Version) originalVPrefix() string {
	// Note, only lowercase v is supported as a prefix by the parser.
	if v.original != "" && v.original[:1] == "v" {
		return v.original[:1]
	}
	return ""
}

// IncPatch produces the next patch version.
// If the current version does not have prerelease/metadata information,
// it unsets metadata and prerelease values, increments patch number.
// If the current version has any of prerelease or metadata information,
// it unsets both values and keeps current patch value
//
// Note, this panics if the patch segment is math.MaxUint64 and would overflow.
// A version parsed from untrusted input can reach that value, so callers
// handling input they do not control should use IncPatchE instead.
func (v Version) IncPatch() Version {
	vNext, err := v.IncPatchE()
	if err != nil {
		panic(err)
	}
	return vNext
}

// IncPatchE produces the next patch version. It behaves the same as IncPatch
// but returns an error wrapping ErrIncrementOverflow instead of panicking when
// the patch segment is math.MaxUint64. On error the version is returned
// unchanged.
func (v Version) IncPatchE() (Version, error) {
	vNext := v
	// according to http://semver.org/#spec-item-9
	// Pre-release versions have a lower precedence than the associated normal version.
	// according to http://semver.org/#spec-item-10
	// Build metadata SHOULD be ignored when determining version precedence.
	if v.pre != "" {
		vNext.metadata = ""
		vNext.pre = ""
	} else {
		vNext.metadata = ""
		vNext.pre = ""
		if v.patch == math.MaxUint64 {
			return v, fmt.Errorf("patch %w", ErrIncrementOverflow)
		}
		vNext.patch = v.patch + 1
	}
	vNext.original = v.originalVPrefix() + "" + vNext.String()
	return vNext, nil
}

// IncMinor produces the next minor version.
// Sets patch to 0.
// Increments minor number.
// Unsets metadata.
// Unsets prerelease status.
//
// Note, this panics if the minor segment is math.MaxUint64 and would overflow.
// A version parsed from untrusted input can reach that value, so callers
// handling input they do not control should use IncMinorE instead.
func (v Version) IncMinor() Version {
	vNext, err := v.IncMinorE()
	if err != nil {
		panic(err)
	}
	return vNext
}

// IncMinorE produces the next minor version. It behaves the same as IncMinor
// but returns an error wrapping ErrIncrementOverflow instead of panicking when
// the minor segment is math.MaxUint64. On error the version is returned
// unchanged.
func (v Version) IncMinorE() (Version, error) {
	vNext := v
	vNext.metadata = ""
	vNext.pre = ""
	vNext.patch = 0
	if v.minor == math.MaxUint64 {
		return v, fmt.Errorf("minor %w", ErrIncrementOverflow)
	}
	vNext.minor = v.minor + 1
	vNext.original = v.originalVPrefix() + "" + vNext.String()
	return vNext, nil
}

// IncMajor produces the next major version.
// Sets patch to 0.
// Sets minor to 0.
// Increments major number.
// Unsets metadata.
// Unsets prerelease status.
//
// Note, this panics if the major segment is math.MaxUint64 and would overflow.
// A version parsed from untrusted input can reach that value, so callers
// handling input they do not control should use IncMajorE instead.
func (v Version) IncMajor() Version {
	vNext, err := v.IncMajorE()
	if err != nil {
		panic(err)
	}
	return vNext
}

// IncMajorE produces the next major version. It behaves the same as IncMajor
// but returns an error wrapping ErrIncrementOverflow instead of panicking when
// the major segment is math.MaxUint64. On error the version is returned
// unchanged.
func (v Version) IncMajorE() (Version, error) {
	vNext := v
	vNext.metadata = ""
	vNext.pre = ""
	vNext.patch = 0
	vNext.minor = 0
	if v.major == math.MaxUint64 {
		return v, fmt.Errorf("major %w", ErrIncrementOverflow)
	}
	vNext.major = v.major + 1
	vNext.original = v.originalVPrefix() + "" + vNext.String()
	return vNext, nil
}

// SetPrerelease defines the prerelease value.
// Value must not include the required 'hyphen' prefix.
func (v Version) SetPrerelease(prerelease string) (Version, error) {
	vNext := v
	if len(prerelease) > 0 {
		if err := validatePrerelease(prerelease); err != nil {
			return vNext, err
		}
	}
	vNext.pre = prerelease
	vNext.original = v.originalVPrefix() + "" + vNext.String()
	return vNext, nil
}

// SetMetadata defines metadata value.
// Value must not include the required 'plus' prefix.
func (v Version) SetMetadata(metadata string) (Version, error) {
	vNext := v
	if len(metadata) > 0 {
		if err := validateMetadata(metadata); err != nil {
			return vNext, err
		}
	}
	vNext.metadata = metadata
	vNext.original = v.originalVPrefix() + "" + vNext.String()
	return vNext, nil
}

// LessThan tests if one version is less than another one.
func (v *Version) LessThan(o *Version) bool {
	return v.Compare(o) < 0
}

// LessThanEqual tests if one version is less or equal than another one.
func (v *Version) LessThanEqual(o *Version) bool {
	return v.Compare(o) <= 0
}

// GreaterThan tests if one version is greater than another one.
func (v *Version) GreaterThan(o *Version) bool {
	return v.Compare(o) > 0
}

// GreaterThanEqual tests if one version is greater or equal than another one.
func (v *Version) GreaterThanEqual(o *Version) bool {
	return v.Compare(o) >= 0
}

// Equal tests if two versions are equal to each other.
// Note, versions can be equal with different metadata since metadata
// is not considered part of the comparable version.
func (v *Version) Equal(o *Version) bool {
	if v == o {
		return true
	}
	if v == nil || o == nil {
		return false
	}
	return v.Compare(o) == 0
}

// Compare compares this version to another one. It returns -1, 0, or 1 if
// the version smaller, equal, or larger than the other version.
//
// Versions are compared by X.Y.Z. Build metadata is ignored. Prerelease is
// lower than the version without a prerelease. Compare always takes into account
// prereleases. If you want to work with ranges using typical range syntaxes that
// skip prereleases if the range is not looking for them use constraints.
func (v *Version) Compare(o *Version) int {
	// Compare the major, minor, and patch version for differences. If a
	// difference is found return the comparison.
	if d := compareSegment(v.Major(), o.Major()); d != 0 {
		return d
	}
	if d := compareSegment(v.Minor(), o.Minor()); d != 0 {
		return d
	}
	if d := compareSegment(v.Patch(), o.Patch()); d != 0 {
		return d
	}

	// At this point the major, minor, and patch versions are the same.
	ps := v.pre
	po := o.Prerelease()

	if ps == "" && po == "" {
		return 0
	}
	if ps == "" {
		return 1
	}
	if po == "" {
		return -1
	}

	return comparePrerelease(ps, po)
}

// UnmarshalJSON implements JSON.Unmarshaler interface.
func (v *Version) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	temp, err := NewVersion(s)
	if err != nil {
		return err
	}
	v.major = temp.major
	v.minor = temp.minor
	v.patch = temp.patch
	v.pre = temp.pre
	v.metadata = temp.metadata
	v.original = temp.original
	return nil
}

// MarshalJSON implements JSON.Marshaler interface.
func (v Version) MarshalJSON() ([]byte, error) {
	return json.Marshal(v.String())
}

// UnmarshalText implements the encoding.TextUnmarshaler interface.
func (v *Version) UnmarshalText(text []byte) error {
	temp, err := NewVersion(string(text))
	if err != nil {
		return err
	}

	*v = *temp

	return nil
}

// MarshalText implements the encoding.TextMarshaler interface.
func (v Version) MarshalText() ([]byte, error) {
	return []byte(v.String()), nil
}

// Scan implements the SQL.Scanner interface.
func (v *Version) Scan(value interface{}) error {
	var s string
	switch t := value.(type) {
	case string:
		s = t
	case []byte:
		s = string(t)
	case nil:
		return fmt.Errorf("cannot scan nil into Version")
	default:
		return fmt.Errorf("unsupported Scan type %T", value)
	}
	temp, err := NewVersion(s)
	if err != nil {
		return err
	}
	v.major = temp.major
	v.minor = temp.minor
	v.patch = temp.patch
	v.pre = temp.pre
	v.metadata = temp.metadata
	v.original = temp.original
	return nil
}

// Value implements the Driver.Valuer interface.
func (v Version) Value() (driver.Value, error) {
	return v.String(), nil
}

func compareSegment(v, o uint64) int {
	if v < o {
		return -1
	}
	if v > o {
		return 1
	}

	return 0
}

func comparePrerelease(v, o string) int {
	// Iterate over each part of the prereleases to compare the differences. The
	// separator, per the spec, is a . When one has fewer parts than the other the
	// missing parts are compared as empty strings.
	for v != "" || o != "" {
		var vpart, opart string
		vpart, v, _ = strings.Cut(v, ".")
		opart, o, _ = strings.Cut(o, ".")

		if d := comparePrePart(vpart, opart); d != 0 {
			return d
		}
	}

	// Reaching here means two versions are of equal value but have different
	// metadata (the part following a +). They are not identical in string form
	// but the version comparison finds them to be equal.
	return 0
}

func comparePrePart(s, o string) int {
	// Fastpath if they are equal
	if s == o {
		return 0
	}

	// When s or o are empty we can use the other in an attempt to determine
	// the response.
	if s == "" {
		if o != "" {
			return -1
		}
		return 1
	}

	if o == "" {
		if s != "" {
			return 1
		}
		return -1
	}

	// When comparing strings "99" is greater than "103". To handle
	// cases like this we need to detect numbers and compare them. According
	// to the semver spec, numbers are always positive. If there is a - at the
	// start like -99 this is to be evaluated as an alphanum. numbers always
	// have precedence over alphanum. Parsing as Uints because negative numbers
	// are ignored.

	oi, onum := parsePreNum(o)
	si, snum := parsePreNum(s)

	// Both parses failed. A digit-only identifier can overflow uint64
	// only at 20 digits or more, and is still numeric (SemVer 11).
	// When exactly one parse succeeds, the existing ordering already
	// puts the in-range number below an overflowing number or a string.
	if !onum && !snum {
		if len(s) >= 20 || len(o) >= 20 {
			soverflow := len(s) >= 20 && containsOnlyNum(s)
			ooverflow := len(o) >= 20 && containsOnlyNum(o)
			switch {
			case soverflow && ooverflow:
				return compareNumericIdentifiers(s, o)
			case soverflow:
				return -1
			case ooverflow:
				return 1
			}
		}
		if s > o {
			return 1
		}
		return -1
	} else if !onum {
		// o is a string and s is a number
		return -1
	} else if !snum {
		// s is a string and o is a number
		return 1
	}
	// Both are numbers
	if si > oi {
		return 1
	}
	return -1
}

// compareNumericIdentifiers compares two overflowing numeric identifiers
// by digit count and then digits. Trim leading zeros for direct callers
// that bypass validation.
func compareNumericIdentifiers(s, o string) int {
	s = strings.TrimLeft(s, "0")
	o = strings.TrimLeft(o, "0")
	if len(s) != len(o) {
		if len(s) < len(o) {
			return -1
		}
		return 1
	}
	return strings.Compare(s, o)
}

// parsePreNum parses a part of a prerelease as a number. It is false if the part
// is not a number or is too large for a uint64. This is used instead of strconv
// because parts are often not numbers and strconv allocates an error for those.
func parsePreNum(s string) (uint64, bool) {
	if s == "" {
		return 0, false
	}

	var n uint64
	for i := 0; i < len(s); i++ {
		if !isNum(s[i]) {
			return 0, false
		}
		d := uint64(s[i] - '0')
		if n > (math.MaxUint64-d)/10 {
			return 0, false
		}
		n = n*10 + d
	}
	return n, true
}

func isNum(c byte) bool {
	return c >= '0' && c <= '9'
}

// isAllowed reports if c can be used in a prerelease or metadata.
func isAllowed(c byte) bool {
	return isNum(c) || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '-'
}

func containsOnlyNum(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isNum(s[i]) {
			return false
		}
	}
	return true
}

func containsOnlyAllowed(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isAllowed(s[i]) {
			return false
		}
	}
	return true
}

// hasLeadingZero reports if a number has a leading 0. The number 0 does not.
func hasLeadingZero(s string) bool {
	return len(s) > 1 && s[0] == '0'
}

// From the spec, "Identifiers MUST comprise only
// ASCII alphanumerics and hyphen [0-9A-Za-z-]. Identifiers MUST NOT be empty.
// Numeric identifiers MUST NOT include leading zeroes.". These segments can
// be dot separated.
func validatePrerelease(p string) error {
	for more := true; more; {
		var part string
		part, p, more = strings.Cut(p, ".")
		if part == "" || !containsOnlyAllowed(part) {
			return ErrInvalidPrerelease
		}
		if hasLeadingZero(part) && containsOnlyNum(part) {
			return ErrSegmentStartsZero
		}
	}

	return nil
}

// From the spec, "Build metadata MAY be denoted by
// appending a plus sign and a series of dot separated identifiers immediately
// following the patch or pre-release version. Identifiers MUST comprise only
// ASCII alphanumerics and hyphen [0-9A-Za-z-]. Identifiers MUST NOT be empty."
func validateMetadata(m string) error {
	if !validIdentifiers(m) {
		return ErrInvalidMetadata
	}
	return nil
}

// validIdentifiers reports whether s is one or more dot separated identifiers,
// each made up of only ASCII alphanumerics and hyphens. Prereleases and metadata
// are made of these identifiers. Prereleases also have a rule for leading 0's
// that is not checked here.
func validIdentifiers(s string) bool {
	for more := true; more; {
		var id string
		id, s, more = strings.Cut(s, ".")
		if id == "" || !containsOnlyAllowed(id) {
			return false
		}
	}
	return true
}
