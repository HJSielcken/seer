package mcp

import "testing"

func TestOnInternet(t *testing.T) {
	for host, want := range map[string]bool{
		"seer.example.org": true, "Seer.Example.org:8443": true,
		"localhost:8484": false, "127.0.0.1:8484": false, "[::1]:8484": false, "192.168.1.10": false,
		"seer": false, "nas.local:8484": false, "seer.home.arpa": false,
	} {
		if got := onInternet(host); got != want {
			t.Errorf("%s: %v", host, got)
		}
	}
}
