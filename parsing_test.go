package semver

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
	"sync"
	"testing"
)

// parseConstraint parses a string with a single constraint in it. An empty string
// is handled here as the same thing as *. That is only for the tests of the
// constraint functions, as NewConstraint does not allow an empty string.
func parseConstraint(c string) (*constraint, error) {
	if c == "" {
		return &constraint{con: New(0, 0, 0, "", ""), dirty: true}, nil
	}

	cs, err := parseConstraintGroup(c)
	if err != nil {
		return nil, err
	}
	if len(cs) != 1 {
		return nil, fmt.Errorf("expected 1 constraint in %q, found %d", c, len(cs))
	}
	return cs[0], nil
}

type cfunc func(v *Version, c *constraint, includePre bool) (bool, failReason)

// constraintOps is the function expected for each operator.
var constraintOps = map[string]cfunc{
	"":   constraintTildeOrEqual,
	"=":  constraintTildeOrEqual,
	"!=": constraintNotEqual,
	">":  constraintGreaterThan,
	"<":  constraintLessThan,
	">=": constraintGreaterThanEqual,
	"=>": constraintGreaterThanEqual,
	"<=": constraintLessThanEqual,
	"=<": constraintLessThanEqual,
	"~":  constraintTilde,
	"~>": constraintTilde,
	"^":  constraintCaret,
}

func TestConstraintOps(t *testing.T) {
	for op, f := range constraintOps {
		for _, cv := range []string{"0.2.3", "1.2.3", "1.2", "1", "1.2.3-beta"} {
			c, err := parseConstraint(op + cv)
			if err != nil {
				t.Fatalf("Unexpected error for %s%s: %s", op, cv, err)
			}
			if c.origfunc != op {
				t.Errorf("Operator for %s%s is %q", op, cv, c.origfunc)
			}
			for _, s := range []string{"0.2.2", "0.2.4", "1.2.2", "1.2.3", "1.2.4", "1.3.0", "2.0.0", "1.2.3-alpha", "1.2.3-rc"} {
				v := MustParse(s)
				for _, pre := range []bool{true, false} {
					ok, reason := c.meets(v, pre)
					wantOK, wantReason := f(v, c, pre)
					if ok != wantOK || reason != wantReason {
						t.Errorf("%s%s with %s is %t, %d instead of %t, %d", op, cv, s, ok, reason, wantOK, wantReason)
					}
				}
			}
		}
	}
}

var versionSeeds = []string{
	"", "v", "1", "v1", "1.2", "1.2.3", "v1.2.3", "V1.2.3", "vv1.2.3", "01.2.3", "1.02.3", "1.2.03", "0.0.0",
	"1.", "1.2.", ".1.2", "1..2", "1.2.3.4", "-1.2.3", "+1.2.3", " 1.2.3", "1.2.3 ", "1.2.3\n",
	"1.2.3-", "1.2.3+", "1.2.3-+", "1.2.3-alpha.1+meta.data", "1.2.3-alpha.", "1.2.3-alpha..1", "1.2.3+meta..1",
	"1.2.3-01", "1.2.3-0abc", "1.2.3-alpha.01", "1.2.3-01.b_d", "1.2.3-b_d.01", "1.2.3+01", "1.2.3+a+b", "1-2.3", "1.2+3-4",
	"18446744073709551615.0.0", "18446744073709551616.0.0", "18446744073709551616.01.0", "01.18446744073709551616.0",
	"18446744073709551616.0.0-01", "20221209-update-renovatejson-v4", "1.2.3-\xff", "1.2.3-é",
	"1.2.3-" + strings.Repeat("a", MaxVersionLen), "1.2.3-" + strings.Repeat("a", MaxVersionLen-6),
}

var constraintSeeds = []string{
	"", " ", "*", "x", "X", "1.x", "1.2.x", "x.2.3", "1.x.3", "1.x.01", "xx", "1|2", "1.2|3 foo", "01.2", "1.2.3-01",
	"=1.2.3", "==1.2.3", "!=1.2", ">1.2.3", "<1.2.3", ">=1.2.3", "=>1.2.3", "<=1.2.3", "=<1.2.3", "~1.2.3", "~>1.2.3",
	"^1.2.3", "^0.0.3", "^0.2", "^0.0", "^0", "~0.0.0", "> = 1.2", "\t>= \n1.2.3", ">=1.21.0-0", "^1.x-0", ">0.0.0-0",
	">=2.1.x, <3.1.0", ">= 2.1.x , < 3.1.0", ">=2.1.x <3.1.0", "1,2", "1,,2", ",1", "1,", "1<2", "1.2.3.4", "1.2.", "1.2.3-",
	"~2.0.0 || =3.1.0", "|| 1", "1 ||", "1||2", "foo", ">= 1.2 foo", "1.2 || foo 2", "1|2, foo", "1|2 || foo",
	"1.2 - 1.4.5", "1.2 -1.4.5", "1 - 2, 3 - 4", "1.x-0 - 2+m", "1 - 2 - 3", ">1 - 2", " - ",
	"1-" + strings.Repeat("a", 250), "1-" + strings.Repeat("a", 251), "x-" + strings.Repeat("a", 251),
	"1.2-" + strings.Repeat("a", 250), "1.2.x+" + strings.Repeat("a", 300), "1.2.3+" + strings.Repeat("a", 300),
	strings.Repeat("1||", MaxConstraintGroups), strings.Repeat("1", MaxConstraintLen+1),
}

// pieces are combined at random for input that is close to being valid.
var pieces = []string{
	"0", "1", "2", "01", "10", "18446744073709551616", "x", "X", "*", "v", ".", ".", ".", ".", "-", "+", "|", "||", " ", " ",
	"\t", "\v", ",", "=", "!=", ">", "<", ">=", "=>", "<=", "=<", "~", "~>", "^", "alpha", "rc", "0a", "_", "é", "\xff",
	"1.2.3", "1.2", "1.x", "1.2.3-alpha.1", " - ", " || ", ", ",
}

// newRand is seeded so that failures can be reproduced.
func newRand() *rand.Rand {
	return rand.New(rand.NewSource(1)) // #nosec G404
}

func randomInput(r *rand.Rand) string {
	var b strings.Builder
	for n := r.Intn(9); n > 0; n-- {
		b.WriteString(pieces[r.Intn(len(pieces))])
	}
	return b.String()
}

func errString(err error) string {
	if err == nil {
		return "<nil>"
	}
	return fmt.Sprintf("%T: %s", err, err)
}

func compareVersionToReference(t *testing.T, in string) {
	t.Helper()

	check := func(name string, got *Version, gotErr error, want *Version, wantErr error) {
		t.Helper()
		if errString(gotErr) != errString(wantErr) {
			t.Fatalf("%s(%q) error is %s instead of %s", name, in, errString(gotErr), errString(wantErr))
		}
		if (got == nil) != (want == nil) || (got != nil && *got != *want) {
			t.Fatalf("%s(%q) is %#v instead of %#v", name, in, got, want)
		}
	}

	got, gotErr := StrictNewVersion(in)
	want, wantErr := refStrictNewVersion(in)
	check("StrictNewVersion", got, gotErr, want, wantErr)

	oldCoerce, oldDetailed := CoerceNewVersion, DetailedNewVersionErrors
	defer func() { CoerceNewVersion, DetailedNewVersionErrors = oldCoerce, oldDetailed }()
	for _, coerce := range []bool{true, false} {
		for _, detailed := range []bool{true, false} {
			CoerceNewVersion, DetailedNewVersionErrors = coerce, detailed
			got, gotErr = NewVersion(in)
			want, wantErr = refNewVersion(in)
			check(fmt.Sprintf("coerce=%t detailed=%t NewVersion", coerce, detailed), got, gotErr, want, wantErr)
		}
	}
}

func compareConstraintToReference(t *testing.T, in string) {
	t.Helper()

	oldCoerce := CoerceNewVersion
	defer func() { CoerceNewVersion = oldCoerce }()
	for _, coerce := range []bool{true, false} {
		CoerceNewVersion = coerce

		got, gotErr := NewConstraint(in)
		want, wantErr := refNewConstraint(in)
		if errString(gotErr) != errString(wantErr) {
			t.Fatalf("NewConstraint(%q) error is %s instead of %s", in, errString(gotErr), errString(wantErr))
		}
		if wantErr != nil {
			continue
		}

		if g, w := describeConstraints(got), describeConstraints(want); g != w {
			t.Fatalf("NewConstraint(%q) is\n%s\ninstead of\n%s", in, g, w)
		}
	}
}

func describeConstraints(cs *Constraints) string {
	var b strings.Builder
	for i, group := range cs.constraints {
		fmt.Fprintf(&b, "group %d pre=%t\n", i, cs.containsPre[i])
		for _, c := range group {
			fmt.Fprintf(&b, "  %q %q %s dirty=%t,%t,%t\n", c.origfunc, c.orig, c.con, c.dirty, c.minorDirty, c.patchDirty)
		}
	}
	return b.String()
}

func TestVersionMatchesReference(t *testing.T) {
	for _, s := range versionSeeds {
		compareVersionToReference(t, s)
	}
	r := newRand()
	for i := 0; i < 20000; i++ {
		compareVersionToReference(t, randomInput(r))
	}
}

func TestConstraintMatchesReference(t *testing.T) {
	for _, s := range append(constraintSeeds, versionSeeds...) {
		compareConstraintToReference(t, s)
	}
	r := newRand()
	for i := 0; i < 20000; i++ {
		compareConstraintToReference(t, randomInput(r))
	}
}

func TestComparePrereleaseMatchesReference(t *testing.T) {
	parts := []string{"", ".", ".", "0", "1", "10", "9", "01", "alpha", "beta", "-1", "18446744073709551615", "18446744073709551616", "99999999999999999999", "+1", "1_0"}
	r := newRand()
	random := func() string {
		s := ""
		for n := r.Intn(5); n > 0; n-- {
			s += parts[r.Intn(len(parts))]
		}
		return s
	}
	for i := 0; i < 50000; i++ {
		a, b := random(), random()
		if got, want := comparePrerelease(a, b), refComparePrerelease(a, b); got != want {
			t.Fatalf("comparePrerelease(%q, %q) is %d instead of %d", a, b, got, want)
		}
	}
}

// The text of these errors is displayed to users by applications.
func TestConstraintErrorMessages(t *testing.T) {
	tests := []struct {
		constraint, msg string
	}{
		{">= 1.2 foo", "improper constraint: \">= 1.2 foo\""},
		{"1.2 || >= 1.2, foo", "improper constraint: \" >= 1.2, foo\""},
		{"\tfoo", "improper constraint: \"\\tfoo\""},
		{"1|2 foo", "improper constraint: \"1|2 foo\""},
		{"1|2", "constraint parser error"},
		{"1.2.3-01", "constraint parser error"},
	}

	for _, tc := range tests {
		_, err := NewConstraint(tc.constraint)
		if err == nil || err.Error() != tc.msg {
			t.Errorf("NewConstraint(%q) error is %v instead of %s", tc.constraint, err, tc.msg)
		}
	}
}

func TestStringLargest(t *testing.T) {
	const n = "18446744073709551615"
	pre, metadata := strings.Repeat("a", 100), strings.Repeat("b", 100)
	want := n + "." + n + "." + n + "-" + pre + "+" + metadata
	if got := New(math.MaxUint64, math.MaxUint64, math.MaxUint64, pre, metadata).String(); got != want {
		t.Errorf("String is %q instead of %q", got, want)
	}
}

// The regular expression for ranges is compiled on first use.
func TestRangeConcurrent(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := NewConstraint("1.2 - 1.4.5")
			if err != nil {
				t.Errorf("Unexpected error: %s", err)
				return
			}
			if !c.Check(MustParse("1.4.5")) || c.Check(MustParse("1.4.6")) {
				t.Error("Range did not check correctly")
			}
		}()
	}
	wg.Wait()
}

func FuzzVersionMatchesReference(f *testing.F) {
	for _, s := range versionSeeds {
		f.Add(s)
	}
	f.Fuzz(compareVersionToReference)
}

func FuzzConstraintMatchesReference(f *testing.F) {
	for _, s := range constraintSeeds {
		f.Add(s)
	}
	f.Fuzz(compareConstraintToReference)
}
