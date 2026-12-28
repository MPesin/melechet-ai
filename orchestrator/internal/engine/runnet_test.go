package engine

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
)

func TestFreeSubnet(t *testing.T) {
	got, err := freeSubnet("10.213.0.0/16", nil)
	if err != nil || got != "10.213.0.0/29" {
		t.Errorf("first block = %q, %v", got, err)
	}
	got, err = freeSubnet("10.213.0.0/16", []string{"10.213.0.0/29", "10.213.0.8/29", "172.18.0.0/16"})
	if err != nil || got != "10.213.0.16/29" {
		t.Errorf("third block = %q, %v", got, err)
	}
	// A network of any kind that covers a block takes it, whole or in part.
	got, err = freeSubnet("10.213.0.0/16", []string{"10.213.0.0/24", "10.213.1.4/30"})
	if err != nil || got != "10.213.1.8/29" {
		t.Errorf("first block clear of other networks = %q, %v", got, err)
	}
	if _, err := freeSubnet("10.213.0.0/16", []string{"10.0.0.0/8"}); err == nil {
		t.Error("a range wholly inside another network still gave a block")
	}
	// A range of two blocks, both taken.
	if _, err := freeSubnet("10.9.9.0/28", []string{"10.9.9.0/29", "10.9.9.8/29"}); err == nil {
		t.Error("a full range still gave a block")
	}
	for _, bad := range []string{"", "not-a-range", "10.0.0.0/30", "fd00::/64"} {
		if _, err := freeSubnet(bad, nil); err == nil {
			t.Errorf("freeSubnet(%q) gave a block", bad)
		}
	}
}

func TestRunNetworkNamesFollowTheInstance(t *testing.T) {
	old := runLabel
	defer func() { runLabel = old }()
	runLabel = "melechet-ai.run-id"
	if got := runNetName("abc"); got != "melechet-ai-run-abc" {
		t.Errorf("default name = %q", got)
	}
	runLabel = "ap-test.run-id"
	if got := runNetName("abc"); got != "ap-test-run-abc" {
		t.Errorf("name in a second stack = %q", got)
	}
}

// A repository is imported only from a public https address.
func TestImportRefusesPrivateAndOddAddresses(t *testing.T) {
	e := &Engine{}
	for _, bad := range []string{
		"http://github.com/x/y.git",
		"https://localhost/x.git",
		"https://127.0.0.1/x.git",
		"https://10.0.0.5/x.git",
		"https://169.254.169.254/latest/meta-data", // a cloud's metadata service
		"https://[::1]/x.git",
		"https://user:secret@github.com/x/y.git",
		"https://github.com:8443/x/y.git",
		"ssh://git@github.com/x/y.git",
		"file:///etc/passwd",
		"https:///x.git",
	} {
		if err := e.importRepo(context.Background(), bad, t.TempDir()+"/repo.git"); err == nil {
			t.Errorf("importRepo(%q) was allowed", bad)
		} else if strings.Contains(err.Error(), "git clone") {
			t.Errorf("importRepo(%q) got as far as git: %v", bad, err)
		}
	}
}

// One run may move only so much through the web proxy.
func TestEgressVolumeLimit(t *testing.T) {
	p := &egressProxy{e: &Engine{cfg: Config{EgressMaxBytes: 100}}, used: map[string]int64{}}
	var out bytes.Buffer
	p.metered(&out, strings.NewReader(strings.Repeat("x", 60)), "run-a")
	if out.Len() != 60 {
		t.Fatalf("within the limit, %d of 60 bytes passed", out.Len())
	}
	out.Reset()
	if over := p.metered(&out, strings.NewReader(strings.Repeat("x", 60)), "run-a"); !over || out.Len() != 0 {
		t.Errorf("over the limit: stopped=%v, %d bytes still passed", over, out.Len())
	}
	// An upload counts as it is sent.
	body := meteredBody{io.NopCloser(strings.NewReader("more")), p, "run-a"}
	if _, err := body.Read(make([]byte, 8)); err == nil {
		t.Error("an upload passed for a run over its limit")
	}
	// When the run is over, the next run on the same address starts clean.
	p.byIP = map[string]string{"10.213.0.3": "run-a", "10.213.0.11": "run-b"}
	p.forget("run-a")
	if _, kept := p.byIP["10.213.0.3"]; kept || p.used["run-a"] != 0 || p.byIP["10.213.0.11"] != "run-b" {
		t.Errorf("after a run ended the proxy remembers: %v %v", p.byIP, p.used)
	}
	p.used["run-a"] = 1000
	if p.spend("run-a", 0) {
		t.Error("a run over its limit may still open connections")
	}
	if !p.spend("run-b", 0) {
		t.Error("another run is held to the first one's limit")
	}
	p.e.cfg.EgressMaxBytes = 0
	if !p.spend("run-a", 1<<40) {
		t.Error("with no limit set, a run was stopped")
	}
}
