package tui

import "testing"

func TestCleanHost(t *testing.T) {
	tests := map[string]string{
		" https://vpn.example.com/path ": "vpn.example.com",
		"http://203.0.113.10":            "203.0.113.10",
		"2001:db8::1":                    "2001:db8::1",
		"  example.com\t":                "example.com",
	}
	for input, wanted := range tests {
		if got := cleanHost(input); got != wanted {
			t.Errorf("cleanHost(%q) = %q, want %q", input, got, wanted)
		}
	}
}

func TestSettingsValidationHelpers(t *testing.T) {
	if !validRepository("owner/repo") {
		t.Fatal("valid repo rejected")
	}
	for _, value := range []string{"", "owner", "owner/", "/repo", "own er/repo", "a/b/c"} {
		if validRepository(value) {
			t.Errorf("invalid repo %q accepted", value)
		}
	}
	if sourceIndex("loyalsoldier") != 0 || sourceIndex("v2fly") != 1 || sourceIndex("custom") != 2 {
		t.Fatal("unexpected source index")
	}
}
