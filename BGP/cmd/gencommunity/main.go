// Command gencommunity 生成合并版运营商 community 配置（communities-merged.ini）。
//
// 输入：
//
//	-policies   VyOS/FRR as-path-list 配置文本
//	            （如 set policy as-path-list CT_ALL rule 5 regex '_(4134|4809)$'）
//	-caida      CAIDA as-org2info.txt.gz
//	-snapshot   ChinaBGPZip.gob（用于按前缀数统计）
//
// 输出：
//
//	-out             communities-merged.ini（直接拼到 config.ini 后面）
//	-unassigned-out  未归属 ASN 的 CSV（可选）
//
// 归类顺序：先用 CAIDA 的 org_name/aut_name 关键词（cernet/cstnet、unicom/cncgroup、
// china mobile/cmnet/tietong、china telecom/chinanet、broadcast/catv），再用 -policies
// 里的手工 as-path-list 补缺；都判不出的列入未归属（运行时由 config 的 DEFAULT 规则兜底）。
//
// 用法（在 BGP 目录下）：
//
//	go run ./cmd/gencommunity -policies ./vyos-aspath.txt -caida ./caida-as2org.txt.gz -snapshot ./ChinaBGPZip.gob
package main

import (
	"bufio"
	"compress/gzip"
	"encoding/csv"
	"encoding/gob"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"bgp/updateBGPStruct"
)

type groupDef struct {
	PolicyNames []string // as-path-list 里的 list 名
	Title       string   // 输出段名
	Community   string   // 占位 community，按需改
}

var groups = []groupDef{
	{PolicyNames: []string{"CT_ALL"}, Title: "中国电信", Community: "65000:101"},
	{PolicyNames: []string{"CHINA-UNICOM-FULL", "CHINA-UNICOM"}, Title: "中国联通", Community: "65000:102"},
	{PolicyNames: []string{"CHINA-MOBILE"}, Title: "中国移动", Community: "65000:103"},
	{PolicyNames: []string{"CERNET-CSTNET"}, Title: "教育网科研网", Community: "65000:104"},
	{PolicyNames: []string{"CHINA-BROADNET"}, Title: "广电网络", Community: "65000:105"},
	{PolicyNames: []string{"OTHER-ISPS"}, Title: "其他ISP云厂商", Community: "65000:106"},
}

const (
	defaultTitle     = "未归属默认"
	defaultCommunity = "65000:199"
)

var (
	reCERNET  = regexp.MustCompile(`(?i)cernet|cstnet|education`)
	reUnicom  = regexp.MustCompile(`(?i)china\s*unicom|chinunicom|cncgroup|china169|unicom`)
	reMobile  = regexp.MustCompile(`(?i)china\s*mobile|chinamobile|cmnet|tietong`)
	reTelecom = regexp.MustCompile(`(?i)china\s*telecom|chinanet|chinatel|provincial net of ct|telecom`)
	reBroad   = regexp.MustCompile(`(?i)broadnet|broadcast|cable|catv|广播电视`)
)

func main() {
	policiesPath := flag.String("policies", "", "VyOS/FRR as-path-list 配置文本（可选）")
	caidaPath := flag.String("caida", "caida-as2org.txt.gz", "CAIDA as-org2info.txt.gz")
	snapshotPath := flag.String("snapshot", "ChinaBGPZip.gob", "ChinaBGPZip.gob 前缀快照")
	outPath := flag.String("out", "communities-merged.ini", "输出的 community 配置")
	unassignedPath := flag.String("unassigned-out", "", "未归属 ASN 的 CSV 输出（可选）")
	flag.Parse()

	policies := map[string]map[uint32]bool{}
	if *policiesPath != "" {
		var err error
		policies, err = loadPolicies(*policiesPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, "load policies:", err)
			os.Exit(1)
		}
	}

	caida, err := loadCAIDA(*caidaPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "load CAIDA:", err)
		os.Exit(1)
	}

	hist, err := loadSnapshotHist(*snapshotPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "load snapshot:", err)
		os.Exit(1)
	}

	assigned := make([]map[uint32]bool, len(groups))
	for i := range assigned {
		assigned[i] = map[uint32]bool{}
	}
	unassigned := map[uint32]int{}
	cnPrefixes := 0

	for asn, n := range hist {
		if n == 0 || caida.country[asn] != "CN" {
			continue
		}
		cnPrefixes += n
		idx := classify(caida.autName[asn] + " " + caida.orgName[asn])
		if idx < 0 {
			var cands []int
			for i, g := range groups {
				for _, pn := range g.PolicyNames {
					if policies[pn][asn] {
						cands = append(cands, i)
						break
					}
				}
			}
			switch {
			case len(cands) == 1:
				idx = cands[0]
			case len(cands) > 1:
				// 冲突（如 37963 同时在联通和 OTHER）按 OTHER-ISPS 处理
				fmt.Fprintf(os.Stderr, "warning: AS%d in multiple as-path-lists %v, using OTHER-ISPS\n", asn, cands)
				idx = len(groups) - 1
			}
		}
		if idx < 0 {
			unassigned[asn] = n
			continue
		}
		assigned[idx][asn] = true
	}

	var out strings.Builder
	fmt.Fprintf(&out, "# 合并版运营商 community 规则（CAIDA as2org 关键词 ∪ 手工 as-path-list）\n")
	if caida.date != "" {
		fmt.Fprintf(&out, "# 数据: CAIDA as2org %s\n", caida.date)
	}
	out.WriteString("# community 号码是占位，按自己现网规则改\n\n")

	fmt.Println("CN prefixes:", cnPrefixes)
	totalAssigned := 0
	for i, g := range groups {
		asns := sortedKeys(assigned[i])
		written := 0
		for _, a := range asns {
			written += hist[a]
		}
		totalAssigned += written
		fmt.Printf("%-10s asn=%3d prefixes=%6d\n", g.Title, len(asns), written)

		ss := make([]string, len(asns))
		for j, a := range asns {
			ss[j] = strconv.FormatUint(uint64(a), 10)
		}
		fmt.Fprintf(&out, "[community %q]\nASN = %s\nCOMMUNITY = %s\n\n", g.Title, strings.Join(ss, ", "), g.Community)
	}
	fmt.Fprintf(&out, "[community %q]\nDEFAULT = true\nCOMMUNITY = %s\n", defaultTitle, defaultCommunity)

	if err := os.WriteFile(*outPath, []byte(out.String()), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "write:", err)
		os.Exit(1)
	}
	fmt.Printf("%s: 写入 %d 个 community 段（含默认）\n", *outPath, len(groups)+1)

	unCount, unPrefixes := 0, 0
	for _, n := range unassigned {
		unCount++
		unPrefixes += n
	}
	if cnPrefixes > 0 {
		fmt.Printf("未归属: %d ASN / %d prefixes (%.1f%%)\n",
			unCount, unPrefixes, 100*float64(unPrefixes)/float64(cnPrefixes))
	}

	if *unassignedPath != "" {
		if err := writeUnassignedCSV(*unassignedPath, unassigned, caida); err != nil {
			fmt.Fprintln(os.Stderr, "write unassigned csv:", err)
			os.Exit(1)
		}
		fmt.Printf("%s: %d 条未归属 ASN\n", *unassignedPath, len(unassigned))
	}
}

// classify 按 CAIDA 名字关键词归类，返回 groups 下标；未命中返回 -1。
func classify(s string) int {
	switch {
	case reCERNET.MatchString(s):
		return 3
	case reUnicom.MatchString(s):
		return 1
	case reMobile.MatchString(s):
		return 2
	case reTelecom.MatchString(s):
		return 0
	case reBroad.MatchString(s):
		return 4
	}
	return -1
}

// ---------- 输入 ----------

var policyRe = regexp.MustCompile(`_\(([0-9|]+)\)\$`)

// loadPolicies 解析 VyOS/FRR 的 set policy as-path-list NAME rule N regex '_(...)$' 文本。
func loadPolicies(path string) (map[string]map[uint32]bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	out := map[string]map[uint32]bool{}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "set policy as-path-list") {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		name := f[3]
		m := policyRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		if out[name] == nil {
			out[name] = map[uint32]bool{}
		}
		for _, s := range strings.Split(m[1], "|") {
			asn, err := strconv.ParseUint(s, 10, 32)
			if err != nil {
				continue
			}
			out[name][uint32(asn)] = true
		}
	}
	return out, nil
}

type caidaData struct {
	orgName map[uint32]string
	autName map[uint32]string
	country map[uint32]string
	date    string
}

// loadCAIDA 解析 CAIDA as-org2info.txt(.gz)。
func loadCAIDA(path string) (*caidaData, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	br := bufio.NewReaderSize(f, 1<<20)
	var r io.Reader = br
	if magic, _ := br.Peek(2); len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, err := gzip.NewReader(br)
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		r = gz
	}

	type org struct{ name, country string }
	orgs := map[string]org{}
	autName := map[uint32]string{}
	autOrg := map[uint32]string{}
	cd := &caidaData{
		orgName: map[uint32]string{},
		autName: map[uint32]string{},
		country: map[uint32]string{},
	}

	section := ""
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "# date:") {
			cd.date = strings.TrimSpace(strings.TrimPrefix(line, "# date:"))
			continue
		}
		if strings.HasPrefix(line, "# format:") {
			switch {
			case strings.Contains(line, "aut|"):
				section = "aut"
			case strings.Contains(line, "org_id|"):
				section = "org"
			}
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		p := strings.Split(line, "|")
		switch {
		case section == "org" && len(p) >= 4:
			orgs[p[0]] = org{name: p[2], country: p[3]}
		case section == "aut" && len(p) >= 4:
			asn, err := strconv.ParseUint(p[0], 10, 32)
			if err != nil {
				continue
			}
			autName[uint32(asn)] = p[2]
			autOrg[uint32(asn)] = p[3]
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}

	for asn, oid := range autOrg {
		o, ok := orgs[oid]
		if !ok {
			continue
		}
		cd.orgName[asn] = o.name
		cd.autName[asn] = autName[asn]
		cd.country[asn] = o.country
	}
	if len(cd.country) == 0 {
		return nil, fmt.Errorf("no ASN parsed from %s", path)
	}
	return cd, nil
}

// loadSnapshotHist 读 ChinaBGPZip.gob（gzip+gob），返回 origin ASN → 前缀数。
func loadSnapshotHist(path string) (map[uint32]int, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	var snap map[int][]*updateBGPStruct.ASDetail
	if err := gob.NewDecoder(gz).Decode(&snap); err != nil {
		return nil, err
	}
	hist := map[uint32]int{}
	for _, list := range snap {
		for _, d := range list {
			if len(d.ASPath) == 0 {
				continue
			}
			hist[d.ASPath[len(d.ASPath)-1]]++
		}
	}
	return hist, nil
}

// ---------- 输出 ----------

func sortedKeys(m map[uint32]bool) []uint32 {
	out := make([]uint32, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func writeUnassignedCSV(path string, unassigned map[uint32]int, cd *caidaData) error {
	type kv struct {
		asn uint32
		n   int
	}
	var list []kv
	for a, n := range unassigned {
		list = append(list, kv{a, n})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].n > list[j].n })

	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	_ = w.Write([]string{"asn", "prefixes", "aut_name", "org_name", "country"})
	for _, x := range list {
		_ = w.Write([]string{
			strconv.FormatUint(uint64(x.asn), 10),
			strconv.Itoa(x.n),
			cd.autName[x.asn],
			cd.orgName[x.asn],
			cd.country[x.asn],
		})
	}
	w.Flush()
	return w.Error()
}
