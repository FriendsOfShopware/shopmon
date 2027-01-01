package version

import "testing"

func TestCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.0", "1.0.0", 0},
		{"2.0.0", "1.9.9", 1},
		{"1.9.9", "2.0.0", -1},
		{"10.0.0", "9.0.0", 1}, // numeric, not lexicographic
		{"1.2", "1.2.0", 0},    // missing segments treated as 0
		{"1.2.1", "1.2", 1},
		{"6.6.1.0", "6.6.0.0", 1},
	}
	for _, c := range cases {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestSatisfies(t *testing.T) {
	cases := []struct {
		version, constraint string
		want                bool
	}{
		{"6.7.5.0", ">=6.7.0.0,<6.7.10.1", true},
		{"6.7.10.1", ">=6.7.0.0,<6.7.10.1", false},
		{"6.6.10.0", "<6.6.10.18|>=6.7.0.0,<6.7.10.1", true},
		{"6.6.10.18", "<6.6.10.18|>=6.7.0.0,<6.7.10.1", false},
		{"6.5.0.0", ">=6.7.0.0,<6.7.10.1", false},
		{"8.3.0-0ubuntu0.24.04.1", ">=8.3.0,<8.3.36", true},
		{"8.2.25-1+ubuntu22.04.1+deb.sury.org+1", ">=8.2.0,<8.2.35", true},
		{"8.2.35-1+ubuntu22.04.1+deb.sury.org+1", ">=8.2.0,<8.2.35", false},
		{"10.11.8-MariaDB-0ubuntu0.24.04.1", ">=10.11.0,<10.11.10", true},
	}
	for _, c := range cases {
		got, err := Satisfies(c.version, c.constraint)
		if err != nil {
			t.Errorf("Satisfies(%q, %q) unexpected error: %v", c.version, c.constraint, err)
			continue
		}
		if got != c.want {
			t.Errorf("Satisfies(%q, %q) = %v, want %v", c.version, c.constraint, got, c.want)
		}
	}
}

func TestParseDatabaseVersion(t *testing.T) {
	cases := []struct {
		raw     string
		wantPkg string
		wantVer string
	}{
		{"MySQL 8.0.36", "mysql", "8.0.36"},
		{"MariaDB 10.11.6", "mariadb", "10.11.6"},
		{"8.0.36", "mysql", "8.0.36"},
		{"10.11.6", "mariadb", "10.11.6"},
		{"10.11.8-MariaDB-0ubuntu0.24.04.1", "mariadb", "10.11.8-MariaDB-0ubuntu0.24.04.1"},
		{"MariaDB 10.11.8-MariaDB-0ubuntu0.24.04.1", "mariadb", "10.11.8-MariaDB-0ubuntu0.24.04.1"},
		{"MySQL 8.0.36-0ubuntu0.24.04.1", "mysql", "8.0.36-0ubuntu0.24.04.1"},
		{"", "", ""},
		{"unknown", "", ""},
	}
	for _, c := range cases {
		pkg, ver := ParseDatabaseVersion(c.raw)
		if pkg != c.wantPkg || ver != c.wantVer {
			t.Errorf("ParseDatabaseVersion(%q) = (%q, %q), want (%q, %q)", c.raw, pkg, ver, c.wantPkg, c.wantVer)
		}
	}
}

func TestIsNewer(t *testing.T) {
	for _, tc := range []struct {
		installed, available string
		want                 bool
	}{
		{"1.0.0", "1.0.1", true},
		{"1.9.0", "1.10.0", true},
		{"1.0.1", "1.0.0", false},
		{"1.0.0", "1.0.0", false},
		{"1.0.0", "", false},
		{"custom-build", "unknown", false},
	} {
		if got := IsNewer(tc.installed, tc.available); got != tc.want {
			t.Errorf("IsNewer(%q, %q) = %v, want %v", tc.installed, tc.available, got, tc.want)
		}
	}
}

func TestFirstFixed(t *testing.T) {
	for _, test := range []struct {
		installed string
		affected  []string
		lineParts int
		want      string
	}{
		{"3.1.0", []string{"<3.2.6|>=4.0.0,<4.0.5"}, 1, "3.2.6"},
		{"v4.0.3", []string{"<3.2.6|>=4.0.0,<4.0.5"}, 1, "4.0.5"},
		{"dev-main", []string{"<3.2.6"}, 1, ""},
		{"1.0.0", []string{">=1.0.0,<=1.4.0"}, 1, ""},
		{"1.0.0", []string{"<1.1.0", ""}, 1, ""},
		{"1.0.0", []string{"<1.1.0", "invalid"}, 1, ""},
		// The end of one range can lie in the next one, or in another advisory.
		{"3.1.0", []string{"<3.2.0|>=3.2.0,<3.4.0"}, 1, "3.4.0"},
		{"3.1.0", []string{"<3.2.0|>=3.4.0,<3.6.0", "<3.5.0"}, 1, "3.6.0"},
		{"3.4.0", []string{"<3.2.0|>=3.5.0,<3.6.0", ">=3.3.0,<3.5.0"}, 1, "3.6.0"},
		// 3.11.2 is safe, but 3.13 is not, so "3.11.2 or later" would be wrong.
		{"3.11.0", []string{"<3.11.2|>=3.12.0,<3.14.1"}, 1, "3.14.1"},
		{"3.1.0", []string{"<3.2.0|>=3.4.0,<=3.6.0"}, 1, ""},
		{"3.1.0", []string{"<3.2.0|>3.2.0,<=3.4.0"}, 1, ""},
		{"2.8.0", []string{"<2.9.0|>=3.0.0,<3.2.0", ">=2.0.0,<=2.99.0"}, 1, ""},
		{"2.8.0", []string{"<2.9.0", "<3.0.1"}, 1, "3.0.1"},
		{"8.1.30", []string{"<8.1.34|>=8.3.0,<8.3.29"}, 2, "8.1.34"},
	} {
		if got := FirstFixed(test.installed, test.affected, test.lineParts); got != test.want {
			t.Errorf("FirstFixed(%q, %q, %d) = %q, want %q", test.installed, test.affected, test.lineParts, got, test.want)
		}
	}
}
