package diagnostics

import "testing"

func TestParseNodeRequirement(t *testing.T) {
	supported := []string{
		"20",
		"20.11",
		"20.11.0",
		">=20",
		">=20 <23",
		"^20.0.0",
		"~20.11.0",
		"~20",
	}
	for _, s := range supported {
		t.Run("supported "+s, func(t *testing.T) {
			if _, err := parseNodeRequirement(s); err != nil {
				t.Errorf("parseNodeRequirement(%q) error: %v, want supported", s, err)
			}
		})
	}

	unsupported := []string{
		"",
		"   ",
		">=20 || >=22",
		"20.x",
		"1.2.x",
		"*",
		"latest",
		">=",
		"^",
		"<=20",
		"20.11.0.1",
		"> 20",
	}
	for _, s := range unsupported {
		t.Run("unsupported "+s, func(t *testing.T) {
			if _, err := parseNodeRequirement(s); err == nil {
				t.Errorf("parseNodeRequirement(%q) = nil error, want unsupported", s)
			}
		})
	}
}

func TestParseInstalledNodeVersion(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		want    nodeVersion
		wantErr bool
	}{
		{"plain", "20.11.0", nodeVersion{20, 11, 0}, false},
		{"v prefix and newline", "v20.11.0\n", nodeVersion{20, 11, 0}, false},
		{"prerelease suffix dropped", "21.0.0-rc.1", nodeVersion{21, 0, 0}, false},
		{"build suffix dropped", "20.11.0+build.7", nodeVersion{20, 11, 0}, false},
		{"major only", "20", nodeVersion{20, 0, 0}, false},
		{"empty", "", nodeVersion{}, true},
		{"not a version", "not-a-version", nodeVersion{}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseInstalledNodeVersion(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("parseInstalledNodeVersion(%q) = %+v, want an error", tc.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseInstalledNodeVersion(%q) error: %v", tc.in, err)
			}
			if got != tc.want {
				t.Errorf("parseInstalledNodeVersion(%q) = %+v, want %+v", tc.in, got, tc.want)
			}
		})
	}
}

func TestNodeRequirementCombinesConditions(t *testing.T) {
	req, err := parseNodeRequirement(">=20 <23")
	if err != nil {
		t.Fatalf("parseNodeRequirement error: %v", err)
	}
	for _, tc := range []struct {
		version string
		want    bool
	}{
		{"20.0.0", true},
		{"22.99.99", true},
		{"23.0.0", false},
		{"19.99.99", false},
	} {
		v, err := parseInstalledNodeVersion(tc.version)
		if err != nil {
			t.Fatalf("parseInstalledNodeVersion(%q) error: %v", tc.version, err)
		}
		if got := req.satisfiedBy(v); got != tc.want {
			t.Errorf("satisfiedBy(%s) = %v, want %v", tc.version, got, tc.want)
		}
	}
}
