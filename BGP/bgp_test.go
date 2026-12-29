package main

import (
	"os"
	"path/filepath"
	"testing"
)

func writeTempConfig(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.ini")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadIniMultiplePeers(t *testing.T) {
	cfg := loadIni(writeTempConfig(t, `
[server]
RouterId = 192.0.2.1
ASN = 64512
NextHop = 192.0.2.1
UpdateSource = 192.0.2.1

[peer "peer1"]
IP = 192.0.2.10
ASN = 65001

[peer "peer2"]
IP = 192.0.2.20
ASN = 65002
`))

	if cfg.ServerASN != 64512 || cfg.ID != "192.0.2.1" {
		t.Fatalf("server section not loaded: %+v", cfg)
	}
	if len(cfg.Peers) != 2 {
		t.Fatalf("want 2 peers, got %d: %+v", len(cfg.Peers), cfg.Peers)
	}
	if cfg.Peers[0].IP != "192.0.2.10" || cfg.Peers[0].ASN != 65001 {
		t.Errorf("peer[0] = %+v", cfg.Peers[0])
	}
	if cfg.Peers[1].IP != "192.0.2.20" || cfg.Peers[1].ASN != 65002 {
		t.Errorf("peer[1] = %+v", cfg.Peers[1])
	}
}

func TestLoadIniSinglePeerCompat(t *testing.T) {
	cfg := loadIni(writeTempConfig(t, `
[server]
RouterId = 192.0.2.1
ASN = 64512
NextHop = 192.0.2.1
UpdateSource = 192.0.2.1

[peer]
IP = 192.0.2.10
ASN = 65001
`))

	if len(cfg.Peers) != 1 || cfg.Peers[0].IP != "192.0.2.10" || cfg.Peers[0].ASN != 65001 {
		t.Fatalf("single [peer] section not loaded: %+v", cfg.Peers)
	}
}

func TestLoadIniSkipsInvalidPeer(t *testing.T) {
	cfg := loadIni(writeTempConfig(t, `
[server]
RouterId = 192.0.2.1
ASN = 64512
NextHop = 192.0.2.1
UpdateSource = 192.0.2.1

[peer "good"]
IP = 192.0.2.10
ASN = 65001

[peer "bad"]
IP = 192.0.2.20
ASN = not-a-number
`))

	if len(cfg.Peers) != 1 || cfg.Peers[0].IP != "192.0.2.10" {
		t.Fatalf("invalid peer should be skipped: %+v", cfg.Peers)
	}
}
