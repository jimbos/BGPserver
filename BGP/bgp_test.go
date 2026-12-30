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

func TestParseCommunity(t *testing.T) {
	v, err := ParseCommunity("65000:100")
	if err != nil {
		t.Fatal(err)
	}
	if want := uint32(65000)<<16 | 100; v != want {
		t.Fatalf("got %d want %d", v, want)
	}
	if _, err := ParseCommunity("65000"); err == nil {
		t.Fatal("want error for missing VALUE")
	}
	if _, err := ParseCommunity("70000:1"); err == nil {
		t.Fatal("want error for ASN > 65535")
	}
	if v, err := ParseCommunity("NO_ADVERTISE"); err != nil || v != 0xffffff02 {
		t.Fatalf("NO_ADVERTISE = %v, %v", v, err)
	}
	if v, err := ParseCommunity("no-export"); err != nil || v != 0xffffff01 {
		t.Fatalf("no-export = %v, %v", v, err)
	}
}

func TestCommunityPrefixAndNamed(t *testing.T) {
	loadIni(writeTempConfig(t, `
[server]
RouterId = 192.0.2.1
ASN = 64512
NextHop = 192.0.2.1
UpdateSource = 192.0.2.1

[community "我们的IP段"]
PREFIX = 203.0.113.0/24, 198.51.100.0/24
COMMUNITY = NO_ADVERTISE
`))
	if n := len(bgpConfig.Communities); n != 1 {
		t.Fatalf("want 1 rule, got %d", n)
	}
	if got := matchCommunities(999, "whatever", "", "203.0.113.0", 24); len(got) != 1 || got[0] != 0xffffff02 {
		t.Errorf("prefix hit = %v", got)
	}
	if got := matchCommunities(999, "whatever", "", "203.0.113.128", 25); len(got) != 1 || got[0] != 0xffffff02 {
		t.Errorf("more specific hit = %v", got)
	}
	if got := matchCommunities(999, "whatever", "", "203.0.114.0", 24); len(got) != 0 {
		t.Errorf("prefix miss = %v", got)
	}
}

func TestCommunityRules(t *testing.T) {
	loadIni(writeTempConfig(t, `
[server]
RouterId = 192.0.2.1
ASN = 64512
NextHop = 192.0.2.1
UpdateSource = 192.0.2.1

[peer "p1"]
IP = 192.0.2.10
ASN = 65001

[community "中国移动"]
ASN = 9808, 56046
COMMUNITY = 65000:100

[community "中国联通"]
ASN = AS4837
ORG = CNCGROUP | China Unicom
COMMUNITY = 65000:200, 65000:201

[community "只有 ASN 没 community"]
ASN = 1234
`))

	if n := len(bgpConfig.Communities); n != 2 {
		t.Fatalf("want 2 valid community rules, got %d: %+v", n, bgpConfig.Communities)
	}

	cases := []struct {
		origin uint32
		info   string
		want   int
	}{
		{9808, "China Mobile Communications Corporation", 1},
		{56046, "", 1},
		{4837, "", 2},                            // ASN → 联通的 2 个 community
		{12345, "China Unicom International", 2}, // ORG 关键词命中
		{9808, "China Mobile", 1},
		{15169, "Google LLC", 0},
	}
	for _, c := range cases {
		if got := matchCommunities(c.origin, c.info, "", "", 0); len(got) != c.want {
			t.Errorf("matchCommunities(%d, %q) = %v, want %d entries", c.origin, c.info, got, c.want)
		}
	}

	// 具体值
	if got := matchCommunities(9808, "", "", "", 0); len(got) != 1 || got[0] != uint32(65000)<<16|100 {
		t.Errorf("9808 community = %v", got)
	}
}

func TestCommunityDefault(t *testing.T) {
	loadIni(writeTempConfig(t, `
[server]
RouterId = 192.0.2.1
ASN = 64512
NextHop = 192.0.2.1
UpdateSource = 192.0.2.1

[community "中国移动"]
ASN = 9808
COMMUNITY = 65000:100

[community "未归属默认"]
DEFAULT = true
COMMUNITY = 65000:199
`))

	if n := len(bgpConfig.Communities); n != 2 {
		t.Fatalf("want 2 rules (incl default), got %d", n)
	}
	if got := matchCommunities(9808, "", "", "", 0); len(got) != 1 || got[0] != uint32(65000)<<16|100 {
		t.Errorf("matched origin should not get default: %v", got)
	}
	if got := matchCommunities(12345, "Whatever", "", "", 0); len(got) != 1 || got[0] != uint32(65000)<<16|199 {
		t.Errorf("unmatched origin should get default: %v", got)
	}
}

func TestCommunityCountryRules(t *testing.T) {
	loadIni(writeTempConfig(t, `
[server]
RouterId = 192.0.2.1
ASN = 64512
NextHop = 192.0.2.1
UpdateSource = 192.0.2.1

[community "亚太"]
COUNTRY = JP, KR, HK
COMMUNITY = 65000:200, 65000:201

[community "北美"]
COUNTRY = US, CA
COMMUNITY = 65000:200, 65000:202
`))
	if n := len(bgpConfig.Communities); n != 2 {
		t.Fatalf("want 2 country rules, got %d", n)
	}
	// 命中国家：两条 community
	got := matchCommunities(999, "whatever", "JP", "", 0)
	if len(got) != 2 || got[0] != uint32(65000)<<16|200 || got[1] != uint32(65000)<<16|201 {
		t.Errorf("JP = %v", got)
	}
	// 小写国家码也能匹配
	if got := matchCommunities(999, "whatever", "us", "", 0); len(got) != 2 || got[1] != uint32(65000)<<16|202 {
		t.Errorf("us = %v", got)
	}
	// 国家不在任何规则里 → 无命中
	if got := matchCommunities(999, "whatever", "DE", "", 0); len(got) != 0 {
		t.Errorf("DE = %v", got)
	}
	// 没有国家信息时不命中
	if got := matchCommunities(999, "whatever", "", "", 0); len(got) != 0 {
		t.Errorf("empty country = %v", got)
	}
}

func TestCommunityExclusive(t *testing.T) {
	loadIni(writeTempConfig(t, `
[server]
RouterId = 192.0.2.1
ASN = 64512
NextHop = 192.0.2.1
UpdateSource = 192.0.2.1

[community "北美"]
COUNTRY = US
COMMUNITY = 65000:200, 65000:202

[community "美国"]
COUNTRY = US
COMMUNITY = 65000:200, 65000:202, 65000:215

[community "CDN"]
ASN = 13335
EXCLUSIVE = true
COMMUNITY = 65000:300

[community "未归属默认"]
DEFAULT = true
COMMUNITY = 65000:199
`))
	// CDN ASN 同时属于 US：独占规则命中后只留 CDN
	got := matchCommunities(13335, "Cloudflare, Inc.", "US", "", 0)
	if len(got) != 1 || got[0] != uint32(65000)<<16|300 {
		t.Errorf("exclusive hit = %v", got)
	}
	// 非独占规则照常累加，重叠的 community 去重
	got = matchCommunities(15169, "Google LLC", "US", "", 0)
	if len(got) != 3 || got[0] != uint32(65000)<<16|200 || got[1] != uint32(65000)<<16|202 || got[2] != uint32(65000)<<16|215 {
		t.Errorf("non-exclusive = %v", got)
	}
	// 未命中任何规则 → 默认
	got = matchCommunities(12345, "Whatever", "DE", "", 0)
	if len(got) != 1 || got[0] != uint32(65000)<<16|199 {
		t.Errorf("default = %v", got)
	}
}
