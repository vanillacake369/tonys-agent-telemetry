package textutil

import "testing"

func TestTruncateRunes(t *testing.T) {
	cases := []struct {
		name, s string
		n       int
		want    string
	}{
		{"empty", "", 5, ""},
		{"shorter", "abc", 5, "abc"},
		{"exact", "abcde", 5, "abcde"},
		{"longer_ascii", "abcdef", 3, "abc"},
		{"longer_utf8", "한국어테스트", 3, "한국어"},
		{"zero", "anything", 0, ""},
		{"negative", "anything", -1, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := TruncateRunes(tc.s, tc.n); got != tc.want {
				t.Errorf("TruncateRunes(%q, %d) = %q, want %q", tc.s, tc.n, got, tc.want)
			}
		})
	}
}

func TestTruncateRunesWithEllipsis(t *testing.T) {
	cases := []struct {
		name, s string
		n       int
		want    string
	}{
		{"empty", "", 5, ""},
		{"shorter", "abc", 5, "abc"},
		{"exact_no_ellipsis", "abcde", 5, "abcde"},
		{"longer_ascii", "abcdef", 3, "abc…"},
		{"longer_utf8", "한국어테스트", 3, "한국어…"},
		{"zero", "anything", 0, ""},
		{"negative", "anything", -1, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := TruncateRunesWithEllipsis(tc.s, tc.n); got != tc.want {
				t.Errorf("TruncateRunesWithEllipsis(%q, %d) = %q, want %q",
					tc.s, tc.n, got, tc.want)
			}
		})
	}
}

func TestStripANSI(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"plain", "hello", "hello"},
		{"red_text", "\x1b[31mhello\x1b[0m", "hello"},
		{"nested_styles", "\x1b[1m\x1b[31mbold red\x1b[0m\x1b[0m", "bold red"},
		{"truncated_esc", "abc\x1b[", "abc"},
		{"empty", "", ""},
		// Non-CSI escape sequences (OSC, DCS) are NOT stripped — they don't
		// match the ESC[ prefix; document that limitation in the test.
		{"osc_left_alone", "abc\x1b]0;title\x07def", "abc\x1b]0;title\adef"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := StripANSI(tc.in); got != tc.want {
				t.Errorf("StripANSI(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestClamp(t *testing.T) {
	cases := []struct {
		name           string
		v, lo, hi, out int
	}{
		{"within", 5, 0, 10, 5},
		{"below", -3, 0, 10, 0},
		{"above", 15, 0, 10, 10},
		{"at_lo", 0, 0, 10, 0},
		{"at_hi", 10, 0, 10, 10},
		{"negative_range", -5, -10, -1, -5},
		{"single_point", 7, 7, 7, 7},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Clamp(tc.v, tc.lo, tc.hi); got != tc.out {
				t.Errorf("Clamp(%d, %d, %d) = %d, want %d",
					tc.v, tc.lo, tc.hi, got, tc.out)
			}
		})
	}
}
