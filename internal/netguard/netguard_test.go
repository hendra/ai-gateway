package netguard

import (
	"net"
	"testing"
)

func TestIsBlocked(t *testing.T) {
	cases := []struct {
		ip        string
		allowLoop bool
		want      bool
	}{
		{"127.0.0.1", false, true},
		{"127.0.0.1", true, false},
		{"10.0.0.1", false, true},
		{"172.16.0.1", false, true},
		{"192.168.1.2", false, true},
		{"169.254.169.254", false, true},
		{"::1", false, true},
		{"::1", true, false},
		{"8.8.8.8", false, false},
		{"1.1.1.1", false, false},
	}
	for _, c := range cases {
		ip := net.ParseIP(c.ip)
		got := isBlocked(ip, c.allowLoop)
		if got != c.want {
			t.Fatalf("ip=%s allowLoop=%v got=%v want=%v", c.ip, c.allowLoop, got, c.want)
		}
	}
}
