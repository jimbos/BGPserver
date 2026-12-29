// Command refreshdata 用来刷新 BGPserver 的两份数据文件：
//
//   - ChinaBGPZip.gob：从一份 MRT TABLE_DUMP_V2 的 RIB dump 重新生成的前缀快照
//   - map.json.gz：ASN → "AS 名, 国家码"。默认从 bgp.potaroo.net 抓；
//     传 -caida <as-org2info.txt.gz> 时以 CAIDA as2org 为主（值写成 "org | aut_name, 国家"），
//     potaroo 只补 CAIDA 缺的 ASN
//
// 用法（在 BGP 目录下）：
//
//	go run ./cmd/refreshdata
//	go run ./cmd/refreshdata -no-rib -caida ./caida-as2org.txt.gz
//	go run ./cmd/refreshdata -rib ./latest-bview.gz -no-asn
//	go run ./cmd/refreshdata -no-rib
//
// 生成的 .gob / .json.gz 和 bgp 二进制放同一目录即可。
package main

import (
	"bufio"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"bgp/updateBGPStruct"

	"github.com/osrg/gobgp/v3/pkg/packet/bgp"
	"github.com/osrg/gobgp/v3/pkg/packet/mrt"
)

const (
	defaultRIBSource = "https://data.ris.ripe.net/rrc21/latest-bview.gz"
	defaultASNSource = "https://bgp.potaroo.net/cidr/autnums.html"
)

var (
	ribSource  = flag.String("rib", defaultRIBSource, "MRT RIB dump 来源：http(s) URL 或本地文件（支持 gzip 压缩）")
	gobOut     = flag.String("gob-out", "ChinaBGPZip.gob", "前缀快照输出文件")
	asnSource  = flag.String("asn-url", defaultASNSource, "autnums.html 来源")
	asnOut     = flag.String("asn-out", "map.json.gz", "ASN → 国家 映射输出文件")
	caidaSrc   = flag.String("caida", "", "CAIDA as-org2info.txt.gz 来源（URL/本地文件）；给了就以 CAIDA 为主、potaroo 兜底")
	skipRIB    = flag.Bool("no-rib", false, "不重建 ChinaBGPZip.gob")
	skipASNMap = flag.Bool("no-asn", false, "不重建 map.json.gz")
)

func main() {
	flag.Parse()
	start := time.Now()

	if !*skipASNMap {
		n, err := refreshASNMap(*asnSource, *caidaSrc, *asnOut)
		if err != nil {
			fmt.Fprintln(os.Stderr, "refresh map.json.gz:", err)
			os.Exit(1)
		}
		fmt.Printf("%s: %d 条 ASN 记录\n", *asnOut, n)
	}

	if !*skipRIB {
		n, err := rebuildSnapshot(*ribSource, *gobOut)
		if err != nil {
			fmt.Fprintln(os.Stderr, "rebuild ChinaBGPZip.gob:", err)
			os.Exit(1)
		}
		fmt.Printf("%s: %d 条前缀\n", *gobOut, n)
	}

	fmt.Printf("完成，用时 %s\n", time.Since(start).Round(time.Second))
}

// ---------- map.json.gz ----------

var autnumRe = regexp.MustCompile(`as=AS(\d+)&view.+?</a>(.+)$`)

func loadPotarooMap(src string) (map[uint32]string, error) {
	body, err := readSource(src)
	if err != nil {
		return nil, err
	}
	defer body.Close()

	m := make(map[uint32]string, 120000)
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		sub := autnumRe.FindStringSubmatch(sc.Text())
		if len(sub) < 3 {
			continue
		}
		asn, err := strconv.Atoi(sub[1])
		if err != nil {
			continue
		}
		m[uint32(asn)] = sub[2]
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(m) == 0 {
		return nil, fmt.Errorf("没有解析出任何 ASN 记录（来源格式变了？）")
	}
	return m, nil
}

// loadCAIDAMap 解析 CAIDA as-org2info.txt(.gz)。
// 值写成 "org_name | aut_name, 国家码"：一个组织的多个 ASN 归到同一个 org_name，
// aut_name 保留 RIR 注册的 AS 名（如 CHINANET-BACKBONE）。
func loadCAIDAMap(src string) (map[uint32]string, error) {
	body, err := readSource(src)
	if err != nil {
		return nil, err
	}
	defer body.Close()

	type org struct{ name, country string }
	orgs := map[string]org{}
	autName := map[uint32]string{}
	autOrg := map[uint32]string{}

	section := ""
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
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

	out := make(map[uint32]string, len(autOrg))
	for asn, oid := range autOrg {
		o, ok := orgs[oid]
		if !ok {
			continue
		}
		name := strings.TrimSpace(o.name)
		if an := strings.TrimSpace(autName[asn]); an != "" {
			name += " | " + an
		}
		out[asn] = name + ", " + o.country
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("CAIDA 文件里没有解析出 ASN（格式不对？）")
	}
	return out, nil
}

// refreshASNMap 生成 map.json.gz。caidaSrc 非空时以 CAIDA as2org 为主，
// potaroo autnums 只补 CAIDA 没有的 ASN；为空时退化为只用 potaroo。
func refreshASNMap(src, caidaSrc, out string) (int, error) {
	var m map[uint32]string
	if caidaSrc != "" {
		cm, err := loadCAIDAMap(caidaSrc)
		if err != nil {
			return 0, err
		}
		m = cm
		fmt.Printf("CAIDA as2org: %d 条 ASN\n", len(cm))
	}
	pm, err := loadPotarooMap(src)
	if err != nil {
		if m == nil {
			return 0, err
		}
		fmt.Printf("warning: potaroo 兜底抓取失败（%v），只用 CAIDA\n", err)
	} else if m == nil {
		m = pm
	} else {
		added := 0
		for asn, v := range pm {
			if _, ok := m[asn]; !ok {
				m[asn] = v
				added++
			}
		}
		fmt.Printf("potaroo 兜底补了 %d 条，共 %d 条\n", added, len(m))
	}

	tmp := out + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return 0, err
	}
	gz := gzip.NewWriter(f)
	if err := json.NewEncoder(gz).Encode(m); err != nil {
		f.Close()
		os.Remove(tmp)
		return 0, err
	}
	if err := gz.Close(); err != nil {
		f.Close()
		os.Remove(tmp)
		return 0, err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return 0, err
	}
	if err := os.Rename(tmp, out); err != nil {
		os.Remove(tmp)
		return 0, err
	}
	return len(m), nil
}

// ---------- ChinaBGPZip.gob ----------

type prefixKey struct {
	net  uint32
	mask uint8
}

func rebuildSnapshot(src, out string) (int, error) {
	r, err := readSource(src)
	if err != nil {
		return 0, err
	}
	defer r.Close()

	byPrefix := make(map[prefixKey]*updateBGPStruct.ASDetail, 1000000)
	records := 0

	hdr := make([]byte, mrt.MRT_COMMON_HEADER_LEN)
	for {
		if _, err := io.ReadFull(r, hdr); err != nil {
			if err == io.EOF {
				break
			}
			return 0, err
		}
		h := &mrt.MRTHeader{}
		if err := h.DecodeFromBytes(hdr); err != nil {
			return 0, err
		}
		body := make([]byte, h.Len)
		if _, err := io.ReadFull(r, body); err != nil {
			return 0, err
		}
		msg, err := mrt.ParseMRTBody(h, body)
		if err != nil {
			continue // 坏记录跳过，继续
		}
		if msg.Header.Type != mrt.TABLE_DUMPv2 {
			continue
		}
		switch mrt.MRTSubTypeTableDumpv2(msg.Header.SubType) {
		case mrt.RIB_IPV4_UNICAST, mrt.RIB_IPV4_UNICAST_ADDPATH:
		default:
			continue // PEER_INDEX_TABLE / IPv6 等一律跳过
		}
		rib, ok := msg.Body.(*mrt.Rib)
		if !ok {
			continue
		}
		records++

		p, ok := rib.Prefix.(*bgp.IPAddrPrefix)
		if !ok || p.Length == 0 || p.Length > 32 {
			continue
		}
		ip4 := p.Prefix.To4()
		if ip4 == nil {
			continue
		}
		netAddr := binary.BigEndian.Uint32(ip4)
		mask := uint32(0xffffffff) << (32 - p.Length)
		netAddr &= mask

		d := bestRibEntry(rib.Entries)
		if d == nil {
			continue
		}
		d.Net = netAddr
		d.NetMask = uint32(p.Length)

		key := prefixKey{net: netAddr, mask: p.Length}
		if old, ok := byPrefix[key]; ok && len(old.ASPath) <= len(d.ASPath) {
			continue
		}
		byPrefix[key] = d
	}

	if len(byPrefix) == 0 {
		return 0, fmt.Errorf("没有解析出任何 IPv4 前缀（%d 条 RIB 记录）", records)
	}

	details := make([]*updateBGPStruct.ASDetail, 0, len(byPrefix))
	for _, d := range byPrefix {
		details = append(details, d)
	}
	md := &updateBGPStruct.MainData{TotalData: details}
	md.InitMainData()

	tmp := out + ".tmp"
	if err := os.Remove(tmp); err != nil && !os.IsNotExist(err) {
		return 0, err
	}
	md.ZipSave(tmp)
	if _, err := os.Stat(tmp); err != nil {
		return 0, fmt.Errorf("ZipSave 没有写出 %s: %v", tmp, err)
	}
	if err := os.Rename(tmp, out); err != nil {
		return 0, err
	}
	return len(details), nil
}

// bestRibEntry 取一条 RIB 记录里 AS path 最短的那条 entry（同长取先出现的）。
func bestRibEntry(entries []*mrt.RibEntry) *updateBGPStruct.ASDetail {
	var best *updateBGPStruct.ASDetail
	for _, e := range entries {
		d := entryToDetail(e)
		if d == nil {
			continue
		}
		if best == nil || len(d.ASPath)+len(d.AsSet) < len(best.ASPath)+len(best.AsSet) {
			best = d
		}
	}
	return best
}

func entryToDetail(e *mrt.RibEntry) *updateBGPStruct.ASDetail {
	var seq, set []uint32
	var originType uint8
	for _, attr := range e.PathAttributes {
		switch a := attr.(type) {
		case *bgp.PathAttributeAsPath:
			for _, param := range a.Value {
				switch param.GetType() {
				case bgp.BGP_ASPATH_ATTR_TYPE_SEQ:
					seq = append(seq, param.GetAS()...)
				case bgp.BGP_ASPATH_ATTR_TYPE_SET:
					set = append(set, param.GetAS()...)
				}
			}
		case *bgp.PathAttributeOrigin:
			originType = a.Value
		}
	}
	if len(seq) == 0 {
		return nil
	}
	return &updateBGPStruct.ASDetail{
		ASPath: seq,
		AsSet:  set,
		Type:   originType,
	}
}

// ---------- source helper ----------

// readSource 打开 http(s) URL 或本地文件；如果是 gzip 就套一层 gzip.Reader。
func readSource(src string) (io.ReadCloser, error) {
	var raw io.ReadCloser
	if strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://") {
		client := &http.Client{Timeout: 30 * time.Minute}
		resp, err := client.Get(src)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return nil, fmt.Errorf("GET %s: %s", src, resp.Status)
		}
		raw = resp.Body
	} else {
		f, err := os.Open(src)
		if err != nil {
			return nil, err
		}
		raw = f
	}

	br := bufio.NewReaderSize(raw, 1<<20)
	magic, err := br.Peek(2)
	if err != nil && err != io.EOF {
		raw.Close()
		return nil, err
	}
	if len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, err := gzip.NewReader(br)
		if err != nil {
			raw.Close()
			return nil, err
		}
		return &compoundCloser{Reader: gz, closers: []io.Closer{gz, raw}}, nil
	}
	return &compoundCloser{Reader: br, closers: []io.Closer{raw}}, nil
}

type compoundCloser struct {
	io.Reader
	closers []io.Closer
}

func (c *compoundCloser) Close() error {
	var first error
	for _, cl := range c.closers {
		if err := cl.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}
