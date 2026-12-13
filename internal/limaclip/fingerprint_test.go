package limaclip

import (
	"strings"
	"testing"
)

func TestFingerprintKnownValue(t *testing.T) {
	const want = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	if got := Fingerprint("hello"); got != want {
		t.Fatalf("Fingerprint(hello) = %s, want %s", got, want)
	}
}

func TestFingerprintChangesWithText(t *testing.T) {
	if Fingerprint("one") == Fingerprint("two") {
		t.Fatal("different text produced the same fingerprint")
	}
}

func TestSizeLimit(t *testing.T) {
	tests := []struct {
		name string
		text string
		want bool
	}{
		{"empty", "", true},
		{"exactly 1 MiB", strings.Repeat("a", MaxTextBytes), true},
		{"1 MiB plus one byte", strings.Repeat("a", MaxTextBytes+1), false},
		// "é" is two bytes in UTF-8, so the limit counts bytes, not runes.
		{"multibyte exactly 1 MiB", strings.Repeat("é", MaxTextBytes/2), true},
		{"multibyte over 1 MiB", strings.Repeat("é", MaxTextBytes/2+1), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := WithinSizeLimit(tc.text); got != tc.want {
				t.Fatalf("WithinSizeLimit(%d bytes) = %v, want %v", len(tc.text), got, tc.want)
			}
		})
	}
}
