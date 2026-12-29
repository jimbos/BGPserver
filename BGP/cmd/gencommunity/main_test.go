package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestClassify(t *testing.T) {
	cases := []struct {
		name string
		want int
	}{
		{"CERNET2 IX at Zhengzhou University CSTNET", 3},
		{"China Unicom China169 Backbone", 1},
		{"China Mobile Communications Corporation CMNET", 2},
		{"China Telecom Chinanet", 0},
		{"Beijing Gehua CATV Network", 4},
		{"Cloudflare, Inc. CLOUDFLARENET", -1},
	}
	for _, c := range cases {
		if got := classify(c.name); got != c.want {
			t.Errorf("classify(%q) = %d, want %d", c.name, got, c.want)
		}
	}
}

func TestLoadPolicies(t *testing.T) {
	p := filepath.Join(t.TempDir(), "policies.txt")
	content := `set policy as-path-list CT_ALL rule 5 action permit
set policy as-path-list CT_ALL rule 5 regex '_(4134|4809)$'
set policy as-path-list CHINA-MOBILE rule 40 regex '_(9808|9809)$'
`
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := loadPolicies(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(got["CT_ALL"]) != 2 || !got["CT_ALL"][4134] || !got["CT_ALL"][4809] {
		t.Errorf("CT_ALL = %v", got["CT_ALL"])
	}
	if len(got["CHINA-MOBILE"]) != 2 || !got["CHINA-MOBILE"][9808] {
		t.Errorf("CHINA-MOBILE = %v", got["CHINA-MOBILE"])
	}
}
