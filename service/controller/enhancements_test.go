package controller

import "testing"

// TestIsLoopbackListen guards the metrics listener restriction: xray-core's
// app/metrics exposes /debug/pprof and /debug/vars, so it must never be bound
// to a non-loopback address.
func TestIsLoopbackListen(t *testing.T) {
	cases := []struct {
		listen string
		want   bool
	}{
		{"127.0.0.1:9090", true},
		{"localhost:9090", true},
		{"[::1]:9090", true},
		{"0.0.0.0:9090", false},
		{":9090", false},
		{"192.168.1.10:9090", false},
		{"example.com:9090", false},
		{"not-an-address", false},
	}
	for _, c := range cases {
		if got := IsLoopbackListen(c.listen); got != c.want {
			t.Errorf("IsLoopbackListen(%q) = %v, want %v", c.listen, got, c.want)
		}
	}
}
