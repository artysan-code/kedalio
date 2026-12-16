package update

import "testing"

func TestParseBuild(t *testing.T) {
	for _, c := range []struct {
		in   string
		kind Kind
		out  string
	}{
		{"1.8.0", Stable, "1.8.0"},
		{"v1.8.0", Stable, "1.8.0"},
		{"1.9.0-rc.1", Pre, "1.9.0-rc.1"},
		{"v1.7.0-3-gabc1234", Dev, "1.7.0-3-gabc1234"},
		{"1.7.0-3-gabc1234-dirty", Dev, "1.7.0-3-gabc1234-dirty"},
		{"1.8.0-dirty", Dev, "1.8.0-dirty"},
		{"1.9.0-rc.1-3-gabc1234", Dev, "1.9.0-rc.1-3-gabc1234"},
		{"1.9.0-rc.1-dirty", Dev, "1.9.0-rc.1-dirty"},
		{"1.9.0-rc.1-3-gabc1234-dirty", Dev, "1.9.0-rc.1-3-gabc1234-dirty"},
		{"1.9.0-dirtyish", Pre, "1.9.0-dirtyish"},
		{"dev", Dev, "0.0.0"},
		{"", Dev, "0.0.0"},
		{"(devel)", Dev, "0.0.0"},
		{"1.8", Dev, "0.0.0"},
		{"1.8.0 ; rm -rf", Dev, "0.0.0"},
	} {
		v, k := ParseBuild(c.in)
		if k != c.kind || v.String() != c.out {
			t.Errorf("%q: kind %v version %s, want %v %s", c.in, k, v, c.kind, c.out)
		}
	}
}

func TestParseTagIsStrict(t *testing.T) {
	for _, bad := range []string{"", "1.8.0", "v1.8", "v1.8.0-rc.1", "v1.8.0\n", "v1.8.0 ", "v1.8.0+x", "v1.8.x", "v1234567.0.0", "vv1.8.0", "v1.8.0/../x", "v-1.0.0"} {
		if _, ok := ParseTag(bad); ok {
			t.Errorf("%q was accepted", bad)
		}
	}
	if v, ok := ParseTag("v10.20.30"); !ok || v.Major != 10 || v.Minor != 20 || v.Patch != 30 {
		t.Errorf("v10.20.30 gave %v %v", v, ok)
	}
}

func TestCompareIsNumeric(t *testing.T) {
	less := func(a, b string) {
		t.Helper()
		x, _ := ParseBuild(a)
		y, _ := ParseBuild(b)
		if Compare(x, y) != -1 || Compare(y, x) != 1 || Compare(x, x) != 0 {
			t.Errorf("%s should be below %s", a, b)
		}
	}
	less("1.9.0", "1.10.0") // as text 1.10 < 1.9
	less("1.8.0", "1.8.1")
	less("1.8.9", "2.0.0")
	less("1.9.0-rc.1", "1.9.0")
	less("1.9.0-rc.2", "1.9.0-rc.10")
	less("1.9.0-1", "1.9.0-alpha")
	less("1.9.0-rc", "1.9.0-rc.1")
}

func TestJudge(t *testing.T) {
	latest, _ := ParseTag("v1.8.0")
	for build, want := range map[string]Verdict{
		"1.7.0": Newer, "1.8.0": Current, "1.9.0": Ahead, "1.8.0-rc.1": Newer, "1.9.0-rc.1": Ahead,
		"dev": DevBuild, "1.7.0-2-gabcdef0": DevBuild, "": DevBuild,
	} {
		if got := Judge(build, latest); got != want {
			t.Errorf("%q: %v, want %v", build, got, want)
		}
	}
}
