package server

import "testing"

func TestCSVEscape(t *testing.T) {
	cases := []struct{ in, want string }{
		{"plain", "plain"},
		{"hello,world", "\"hello,world\""},
		{"he\"llo", "\"he\"\"llo\""},
		{"line\nbreak", "\"line\nbreak\""},
		{"", ""},
	}
	for _, c := range cases {
		if got := csvEscape(c.in); got != c.want {
			t.Fatalf("csvEscape(%q)=%q want %q", c.in, got, c.want)
		}
	}
}
