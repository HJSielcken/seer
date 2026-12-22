package config

import "testing"

func TestParseProxies(t *testing.T) {
	got, err := ParseProxies(" 172.20.0.5, 10.0.0.0/8 ,,fd00::/8")
	if err != nil || len(got) != 3 || got[0].String() != "172.20.0.5/32" || got[2].String() != "fd00::/8" {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, err := ParseProxies(""); err != nil || got != nil {
		t.Fatalf("empty = %v, %v", got, err)
	}
	if _, err := ParseProxies("npm"); err == nil {
		t.Fatal("a host name was accepted")
	}
}
