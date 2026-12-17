package config

import "testing"

func TestValidHost(t *testing.T) {
	for h, want := range map[string]bool{
		"status.example.com":         true,
		"Status.Example.com":         true,
		"localhost:3100":             true,
		"10.0.0.1":                   true,
		"[::1]:8080":                 true,
		"https://status.example.com": false,
		"status.example.com/":        false,
		"status.example.com:http":    false,
		"a b":                        false,
		"":                           false,
		"-bad.example.com":           false,
		"[::1]":                      false,
		"::1":                        true,
		"localhost:70000":            false,
		"localhost:":                 false,
	} {
		if got := ValidHost(h); got != want {
			t.Errorf("ValidHost(%q) = %v, want %v", h, got, want)
		}
	}
}
