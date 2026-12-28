package engine

import (
	"net"
	"slices"
	"testing"
)

func TestHostAllowedTakesSubdomainsOnly(t *testing.T) {
	allowed := []string{"example.com", "jobs.example.org"}
	for host, want := range map[string]bool{
		"example.com":          true,
		"www.example.com":      true,
		"a.b.example.com":      true,
		"badexample.com":       false,
		"example.com.evil.net": false,
		"jobs.example.org":     true,
		"example.org":          false,
		"api.anthropic.com":    false,
	} {
		if got := hostAllowed(host, allowed); got != want {
			t.Errorf("hostAllowed(%q) = %v, want %v", host, got, want)
		}
	}
}

func TestNormalizeHostsCleansWhatWasTyped(t *testing.T) {
	got, err := normalizeHosts([]string{" https://WWW.Example.com/jobs?x=1 ", "*.example.org", "example.org", "news.site.io:443", ""})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"example.org", "news.site.io", "www.example.com"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for _, bad := range []string{"localhost", "10.0.0.1", "exa mple.com", "..com", "ex_ample.com"} {
		if _, err := normalizeHosts([]string{bad}); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestPublicIPRefusesLocalNetworks(t *testing.T) {
	for addr, want := range map[string]bool{
		"93.184.216.34": true,
		"2606:4700::1":  true,
		"127.0.0.1":     false,
		"10.1.2.3":      false,
		"172.20.0.5":    false,
		"192.168.1.1":   false,
		"169.254.1.1":   false,
		"100.64.0.1":    false,
		"0.0.0.0":       false,
		"::1":           false,
		"fd00::1":       false,
		"fe80::1":       false,
	} {
		if got := publicIP(net.ParseIP(addr)); got != want {
			t.Errorf("publicIP(%s) = %v, want %v", addr, got, want)
		}
	}
}
