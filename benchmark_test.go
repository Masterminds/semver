package semver

import (
	"fmt"
	"sort"
	"testing"
)

/* Constraint creation benchmarks */

func benchNewConstraint(c string, b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = NewConstraint(c)
	}
}

func BenchmarkNewConstraintUnary(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchNewConstraint("=2.0", b)
}

func BenchmarkNewConstraintTilde(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchNewConstraint("~2.0.0", b)
}

func BenchmarkNewConstraintCaret(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchNewConstraint("^2.0.0", b)
}

func BenchmarkNewConstraintWildcard(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchNewConstraint("1.x", b)
}

func BenchmarkNewConstraintRange(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchNewConstraint(">=2.1.x, <3.1.0", b)
}

func BenchmarkNewConstraintUnion(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchNewConstraint("~2.0.0 || =3.1.0", b)
}

/* Check benchmarks */

func benchCheckVersion(c, v string, b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	version, _ := NewVersion(v)
	constraint, _ := NewConstraint(c)

	for i := 0; i < b.N; i++ {
		constraint.Check(version)
	}
}

func BenchmarkCheckVersionUnary(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchCheckVersion("=2.0", "2.0.0", b)
}

func BenchmarkCheckVersionTilde(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchCheckVersion("~2.0.0", "2.0.5", b)
}

func BenchmarkCheckVersionCaret(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchCheckVersion("^2.0.0", "2.1.0", b)
}

func BenchmarkCheckVersionWildcard(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchCheckVersion("1.x", "1.4.0", b)
}

func BenchmarkCheckVersionRange(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchCheckVersion(">=2.1.x, <3.1.0", "2.4.5", b)
}

func BenchmarkCheckVersionUnion(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchCheckVersion("~2.0.0 || =3.1.0", "3.1.0", b)
}

func benchValidateVersion(c, v string, b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	version, _ := NewVersion(v)
	constraint, _ := NewConstraint(c)

	for i := 0; i < b.N; i++ {
		constraint.Validate(version)
	}
}

/* Validate benchmarks, including fails */

func BenchmarkValidateVersionUnary(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchValidateVersion("=2.0", "2.0.0", b)
}

func BenchmarkValidateVersionUnaryFail(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchValidateVersion("=2.0", "2.0.1", b)
}

func BenchmarkValidateVersionTilde(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchValidateVersion("~2.0.0", "2.0.5", b)
}

func BenchmarkValidateVersionTildeFail(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchValidateVersion("~2.0.0", "1.0.5", b)
}

func BenchmarkValidateVersionCaret(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchValidateVersion("^2.0.0", "2.1.0", b)
}

func BenchmarkValidateVersionCaretFail(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchValidateVersion("^2.0.0", "4.1.0", b)
}

func BenchmarkValidateVersionWildcard(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchValidateVersion("1.x", "1.4.0", b)
}

func BenchmarkValidateVersionWildcardFail(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchValidateVersion("1.x", "2.4.0", b)
}

func BenchmarkValidateVersionRange(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchValidateVersion(">=2.1.x, <3.1.0", "2.4.5", b)
}

func BenchmarkValidateVersionRangeFail(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchValidateVersion(">=2.1.x, <3.1.0", "1.4.5", b)
}

func BenchmarkValidateVersionUnion(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchValidateVersion("~2.0.0 || =3.1.0", "3.1.0", b)
}

func BenchmarkValidateVersionUnionFail(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchValidateVersion("~2.0.0 || =3.1.0", "3.1.1", b)
}

/* Version creation benchmarks */

func benchNewVersion(v string, b *testing.B) {
	for i := 0; i < b.N; i++ {
		_, _ = NewVersion(v)
	}
}

func benchStrictNewVersion(v string, b *testing.B) {
	for i := 0; i < b.N; i++ {
		_, _ = StrictNewVersion(v)
	}
}

func BenchmarkNewVersionSimple(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchNewVersion("1.0.0", b)
}

func BenchmarkCoerceNewVersionSimple(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchNewVersion("01.2", b)
}

func BenchmarkStrictNewVersionSimple(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchStrictNewVersion("1.0.0", b)
}

func BenchmarkNewVersionPre(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchNewVersion("1.0.0-alpha", b)
}

func BenchmarkStrictNewVersionPre(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchStrictNewVersion("1.0.0-alpha", b)
}

func BenchmarkNewVersionMeta(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchNewVersion("1.0.0+metadata", b)
}

func BenchmarkStrictNewVersionMeta(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchStrictNewVersion("1.0.0+metadata", b)
}

func BenchmarkNewVersionMetaDash(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchNewVersion("1.0.0-alpha.1+meta.data", b)
}

func BenchmarkStrictNewVersionMetaDash(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchStrictNewVersion("1.0.0-alpha.1+meta.data", b)
}

/* Constraints that have a prerelease or are a range */

func BenchmarkNewConstraintPrerelease(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchNewConstraint(">=1.21.0-0", b)
}

func BenchmarkNewConstraintHyphenRange(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	benchNewConstraint("1.2 - 1.4.5", b)
}

/* Comparison and string benchmarks */

func BenchmarkComparePrerelease(b *testing.B) {
	v1, v2 := MustParse("1.2.3-alpha.beta.1"), MustParse("1.2.3-alpha.rc.2")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		v1.Compare(v2)
	}
}

func BenchmarkString(b *testing.B) {
	v := MustParse("1.2.3-alpha.10+build.2")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = v.String()
	}
}

/* Benchmarks for how package managers, such as Helm, use versions */

func benchVersionList() []string {
	var vs []string
	for i := 0; i < 500; i++ {
		// 7 has no common factors with 500 so this is every number, out of order.
		n := i * 7 % 500
		vs = append(vs, fmt.Sprintf("%d.%d.%d", n/100, n/10%10, n%10))
	}
	return vs
}

// Sorting strings where each comparison parses both versions.
func BenchmarkSortParsing(b *testing.B) {
	vs := benchVersionList()
	work := make([]string, len(vs))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		copy(work, vs)
		sort.Slice(work, func(i, j int) bool {
			v1, err := NewVersion(work[i])
			if err != nil {
				return true
			}
			v2, err := NewVersion(work[j])
			if err != nil {
				return false
			}
			return v1.LessThan(v2)
		})
	}
}

// Looking through a list for a version that is not there.
func BenchmarkFindVersion(b *testing.B) {
	vs := benchVersionList()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c, _ := NewConstraint("^9.0.0")
		for _, s := range vs {
			if v, err := NewVersion(s); err == nil && c.Check(v) {
				b.Fatalf("%s should not be found", s)
			}
		}
	}
}

func BenchmarkVersionMarshalJSON(b *testing.B) {
	for _, input := range []string{"1.27.3", "2.0.0-rc.1+build.42"} {
		b.Run(input, func(b *testing.B) {
			v := MustParse(input)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := v.MarshalJSON(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
