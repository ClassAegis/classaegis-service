// SPDX-License-Identifier: AGPL-3.0-only
package wol

import "testing"

// TestParseMAC: colon/hyphen/dotted/clean-hex formats normalize identically.
func TestParseMAC(t *testing.T) {
	want := "aa:bb:cc:dd:ee:ff"
	for _, in := range []string{
		"AA:BB:CC:DD:EE:FF", "aa-bb-cc-dd-ee-ff", "aabb.ccdd.eeff", "aabbccddeeff",
	} {
		mac, err := parseMAC(in)
		if err != nil || mac.String() != want {
			t.Fatalf("parseMAC(%q) = %v, %v", in, mac, err)
		}
	}
	for _, bad := range []string{"", "AA:BB:CC:DD:EE", "zz:bb:cc:dd:ee:ff", "11"} {
		if _, err := parseMAC(bad); err == nil {
			t.Fatalf("%q should fail", bad)
		}
	}
}
