package cli

import "testing"

func TestParseSize(t *testing.T) {
	cases := map[string]int64{
		"512":    512,
		"1K":     1024,
		"2KiB":   2048,
		"3M":     3 << 20,
		"1.5MiB": 1572864,
		"2GB":    2_000_000_000,
		"0":      0,
	}
	for in, want := range cases {
		got, err := ParseSize(in)
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		if got != want {
			t.Fatalf("%s = %d, want %d", in, got, want)
		}
	}
	for _, bad := range []string{"", "-1", "abc", "1Q"} {
		if _, err := ParseSize(bad); err == nil {
			t.Fatalf("%q should fail", bad)
		}
	}
}
