package desktopui

import "testing"

// A Windows account name arrives as "DOMAIN\name" or "HOST\name", where the
// part before the backslash names the device or domain, not the person. The
// table shows the account alone.
func TestAccountNameDropsTheDevicePrefix(t *testing.T) {
	cases := map[string]string{
		`ZCG040000711\HUAWEI`: "HUAWEI",
		`DOMAIN\alice`:        "alice",
		"alice":               "alice",
		"":                    "",
	}
	for name, want := range cases {
		if got := accountName(name); got != want {
			t.Errorf("accountName(%q) = %q, want %q", name, got, want)
		}
	}
}
