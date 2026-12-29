package main

import (
	"bgp/NetCount"
	"bgp/updateBGPStruct"
	ASDetail "bgp/updateBGPStruct"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/gorilla/websocket"
	api "github.com/osrg/gobgp/v3/api"
	"github.com/osrg/gobgp/v3/pkg/log"
	"github.com/osrg/gobgp/v3/pkg/server"
	"github.com/sirupsen/logrus"
	apb "google.golang.org/protobuf/types/known/anypb"
	"gopkg.in/ini.v1"
	sdlog "log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

var ChinaBGP updateBGPStruct.MainData
var USA_BGP updateBGPStruct.MainData

type Params struct {
	MoreSpecific  bool            `json:"moreSpecific"`
	Host          string          `json:"host"`
	SocketOptions map[string]bool `json:"socketOptions"`
}

type Message struct {
	Type string `json:"type"`
	Data Params `json:"data"`
}

type BGP struct {
	Type string `json:"type"`
	Data struct {
		Timestamp     float64       `json:"timestamp"`
		Peer          string        `json:"peer"`
		PeerAsn       string        `json:"peer_asn"`
		Id            string        `json:"id"`
		Host          string        `json:"host"`
		Type          string        `json:"type"`
		Path          []interface{} `json:"path"`
		Community     [][]uint32    `json:"community"`
		Origin        string        `json:"origin"`
		Aggregator    string        `json:"aggregator"`
		Announcements []struct {
			NextHop  string   `json:"next_hop"`
			Prefixes []string `json:"prefixes"`
		} `json:"announcements"`
		Withdrawals []string `json:"withdrawals"`
		Raw         string   `json:"raw"`
	} `json:"data"`
}
type myLogger struct {
	logger *logrus.Logger
}

func (l *myLogger) Panic(msg string, fields log.Fields) {
	l.logger.WithFields(logrus.Fields(fields)).Panic(msg)
}

func (l *myLogger) Fatal(msg string, fields log.Fields) {
	l.logger.WithFields(logrus.Fields(fields)).Fatal(msg)
}

func (l *myLogger) Error(msg string, fields log.Fields) {
	l.logger.WithFields(logrus.Fields(fields)).Error(msg)
}

func (l *myLogger) Warn(msg string, fields log.Fields) {
	l.logger.WithFields(logrus.Fields(fields)).Warn(msg)
}

func (l *myLogger) Info(msg string, fields log.Fields) {
	//l.logger.WithFields(logrus.Fields(fields)).Info(msg)
}

func (l *myLogger) Debug(msg string, fields log.Fields) {
	//l.logger.WithFields(logrus.Fields(fields)).Debug(msg)
}

func (l *myLogger) SetLevel(level log.LogLevel) {
	//l.logger.SetLevel(logrus.Level(level))
}

func (l *myLogger) GetLevel() log.LogLevel {
	return log.LogLevel(l.logger.GetLevel())
}

var ASdata = NetCount.AsLoadFile()

func DecodePATH(path []interface{}) []uint32 {
	newPath := make([]uint32, 0, 32)
	for _, element := range path {
		switch v := element.(type) {
		case float64:
			newPath = append(newPath, uint32(v))
		case []interface{}:

			//for _, element2 := range v {
			//	switch _ = element2.(type) {
			//	case float64:
			//
			//	}
			//}
		}
	}
	return newPath
}

func ChangFormat(data *BGP) (add, del []*updateBGPStruct.Result) {
	if strings.Contains(data.Data.Peer, ":") || (len(data.Data.Announcements) < 1 && len(data.Data.Withdrawals) < 1) {
		return nil, nil
	}
	addRouters := make([]*updateBGPStruct.Result, 0, 1)
	delRouters := make([]*updateBGPStruct.Result, 0, 1)
	path := DecodePATH(data.Data.Path)
	if len(path) > 0 {

		ASInfo, ok := ASdata[path[len(path)-1]]
		detail := ""
		country := ""
		if ok {
			splitTmp := strings.Split(ASInfo, ",")
			country = strings.TrimSpace(splitTmp[len(splitTmp)-1])
			if len(splitTmp) > 1 {
				detail = strings.TrimSpace(strings.Join(splitTmp[:len(splitTmp)-1], ","))
			} else {
				detail = strings.TrimSpace(ASInfo)
			}
		}

		for _, prefix := range data.Data.Announcements[0].Prefixes {
			if strings.Contains(prefix, ":") {
				continue
			}
			prefixTmp := strings.Split(prefix, "/")
			mask, _ := strconv.Atoi(prefixTmp[1])
			addRouters = append(addRouters, &updateBGPStruct.Result{
				ASDetail: &ASDetail.ASDetail{
					NetMask: uint32(mask),
					ASPath:  path,
				},
				NetPrefix: prefixTmp[0],
				ASInfo:    detail,
				Country:   country,
			})
		}
	}
	if len(data.Data.Withdrawals) > 0 {
		for _, delPrefix := range data.Data.Withdrawals {
			if strings.Contains(delPrefix, ":") {
				continue
			}
			delprefixTmp := strings.Split(delPrefix, "/")
			mask, _ := strconv.Atoi(delprefixTmp[1])
			delRouters = append(delRouters, &updateBGPStruct.Result{
				ASDetail: &ASDetail.ASDetail{
					NetMask: uint32(mask),
					ASPath:  path,
				},
				NetPrefix: delprefixTmp[0],
			})

		}
	}

	return addRouters, delRouters
}
func Add(s *server.BgpServer, result *updateBGPStruct.Result) {
	nlri, _ := apb.New(&api.IPAddressPrefix{
		Prefix:    result.NetPrefix,
		PrefixLen: result.NetMask,
	})
	//a5, _ := apb.New(&api.MultiExitDiscAttribute{
	//	Med: uint32(100),
	//})
	a1, _ := apb.New(&api.OriginAttribute{
		Origin: uint32(result.Type),
	})
	a2, _ := apb.New(&api.NextHopAttribute{
		NextHop: bgpConfig.NextHop,
	})
	var a3 *apb.Any
	if len(result.AsSet) > 0 {
		a3, _ = apb.New(&api.AsPathAttribute{
			Segments: []*api.AsSegment{
				{
					Type:    2,
					Numbers: result.ASPath,
				},
				{
					Type:    1,
					Numbers: result.AsSet,
				},
			},
		})
	} else {
		a3, _ = apb.New(&api.AsPathAttribute{
			Segments: []*api.AsSegment{
				{
					Type:    2,
					Numbers: result.ASPath,
				},
			},
		})
	}

	//var a7 *apb.Any
	//if len(result.AsSet) > 0 {
	//	a7, _ = apb.New(&api.AggregatorAttribute{
	//		Asn:     uint32(32),
	//		Address: "192.168.2.22",
	//	})
	//} else {
	//	a7 = nil
	//}
	var attrs []*apb.Any
	attrs = []*apb.Any{a1, a2, a3}
	// 按 config.ini 的 [community ...] 规则给路由打 community。
	// Origin ASN = AS_PATH 最后一个 ASN。
	if len(result.ASPath) > 0 {
		origin := result.ASPath[len(result.ASPath)-1]
		if cs := matchCommunities(origin, result.ASInfo); len(cs) > 0 {
			if a4, err := apb.New(&api.CommunitiesAttribute{Communities: cs}); err == nil {
				attrs = append(attrs, a4)
			}
		}
	}

	_, err := s.AddPath(context.Background(), &api.AddPathRequest{
		Path: &api.Path{
			Family: &api.Family{Afi: api.Family_AFI_IP, Safi: api.Family_SAFI_UNICAST},
			Nlri:   nlri,
			Pattrs: attrs,
		},
	})
	if err != nil {
		fmt.Println(err)
	}

}
func Del(s *server.BgpServer, result *updateBGPStruct.Result) {
	a2, _ := apb.New(&api.NextHopAttribute{
		NextHop: bgpConfig.NextHop,
	})

	attrs := []*apb.Any{a2}

	nlri, _ := apb.New(&api.IPAddressPrefix{
		Prefix:    result.NetPrefix,
		PrefixLen: result.NetMask,
	})
	err := s.DeletePath(context.Background(), &api.DeletePathRequest{
		Path: &api.Path{
			Family: &api.Family{Afi: api.Family_AFI_IP, Safi: api.Family_SAFI_UNICAST},
			Nlri:   nlri,
			Pattrs: attrs,
		},
	})
	if err != nil {
		fmt.Println("err")
		fmt.Println("err")
		fmt.Println("err")
		fmt.Println("err")
		fmt.Println("err")
		fmt.Println(err.Error())
		return
	}

}
func Get(s *server.BgpServer) {
	fmt.Println("Start connect to BGP server")
	var dialer *websocket.Dialer
	ws, _, err := dialer.Dial("wss://ris-live.ripe.net/v1/ws/?client=go-example-1", nil)
	if err != nil {
		fmt.Println("dial:", err)
	}
	defer ws.Close()

	params := Params{
		MoreSpecific: true,
		Host:         "rrc21",
		SocketOptions: map[string]bool{
			"includeRaw": true,
		},
	}
	msg := Message{
		Type: "ris_subscribe",
		Data: params,
	}

	message, _ := json.Marshal(msg)
	ws.WriteMessage(websocket.TextMessage, message)
	for {
		_, messageTpye, err := ws.ReadMessage()
		if err != nil {
			fmt.Println("read:", err)
			Get(s)
			return
		}
		var bgpData BGP
		err = json.Unmarshal(messageTpye, &bgpData)

		if err != nil {
			fmt.Println(string(messageTpye))
			fmt.Println("json err1", err.Error())
			return
		}
		add, del := ChangFormat(&bgpData)
		for _, route := range add {

			flag := findInCN(route.NetPrefix)

			if flag {

				Add(s, route)
				sdlog.Println("add  ", route.ASPath, route.Country, route.NetPrefix, route.ASInfo)

			}

		}
		for _, route := range del {
			flag := findInCN(route.NetPrefix)

			if flag {
				sdlog.Println("del  ", route.ASPath, route.Country, route.NetPrefix, route.ASInfo)
				Del(s, route)

			}
		}

	}
}

var wg sync.WaitGroup
var COUNTRY string

func findInCN(IP string) bool {

	_, data1 := ChinaBGP.Find(IP)
	if data1 != nil {
		if COUNTRY == "ALL" {
			return true
		}
		if COUNTRY == "NCN" {
			if data1.Country != "CN" {
				return true
			} else {
				return false
			}
		}

		if data1.Country == COUNTRY {
			return true
		} else {
			return false
		}
	}
	//else {
	//	_, result := USA_BGP.Find(IP)
	//	if result != nil {
	//		if result.Country == "CN" {
	//			return true
	//		}
	//	}
	//
	//}
	return false
}

// PeerConfig 是 config.ini 中一个 [peer ...] 段的配置
type PeerConfig struct {
	Name string // section 名，如：peer "peer1"
	IP   string
	ASN  int
}

type BGPConfig struct {
	ID           string
	ServerASN    int
	NextHop      string
	UpdateSource string
	Peers        []PeerConfig
	Communities  []CommunityRule
}

// CommunityRule 是 config.ini 中一个 [community "名称"] 段的配置：
// 按 origin ASN 或 AS 名关键词匹配运营商，给命中的路由打上对应 community。
type CommunityRule struct {
	Name      string
	ASNs      map[uint32]bool
	Orgs      []string // 不区分大小写的子串，匹配 map.json.gz 里 AS 名的前半段
	Community []uint32
	Default   bool // 兜底规则：其它规则都没命中时使用
}

var bgpConfig BGPConfig

// isPeerSection 判断 section 是否表示一个配置的 peer。
// 支持 [peer] 以及 [peer "peer1"]、[peer "peer2"] 这种带名字的写法。
func isPeerSection(name string) bool {
	return name == "peer" || strings.HasPrefix(name, `peer "`)
}

// isCommunitySection 判断 section 是否是 [community "名称"] 形式的 community 规则。
func isCommunitySection(name string) bool {
	return name == "community" || strings.HasPrefix(name, `community "`)
}

// ParseCommunity 把 "ASN:VALUE" 形式的标准 community 转成 uint32。
func ParseCommunity(s string) (uint32, error) {
	parts := strings.SplitN(strings.TrimSpace(s), ":", 2)
	if len(parts) != 2 {
		return 0, fmt.Errorf("invalid community %q (want ASN:VALUE)", s)
	}
	hi, err := strconv.ParseUint(strings.TrimSpace(parts[0]), 10, 16)
	if err != nil {
		return 0, fmt.Errorf("invalid community %q: %v", s, err)
	}
	lo, err := strconv.ParseUint(strings.TrimSpace(parts[1]), 10, 16)
	if err != nil {
		return 0, fmt.Errorf("invalid community %q: %v", s, err)
	}
	return uint32(hi)<<16 | uint32(lo), nil
}

// matchCommunities 返回 origin ASN / AS 名命中规则时应打上的 community 列表。
func matchCommunities(origin uint32, asInfo string) []uint32 {
	var out []uint32
	info := strings.ToLower(asInfo)
	for _, rule := range bgpConfig.Communities {
		hit := rule.ASNs[origin]
		if !hit {
			for _, kw := range rule.Orgs {
				if kw != "" && strings.Contains(info, strings.ToLower(kw)) {
					hit = true
					break
				}
			}
		}
		if hit {
			out = append(out, rule.Community...)
		}
	}
	if len(out) == 0 {
		for _, rule := range bgpConfig.Communities {
			if rule.Default {
				out = append(out, rule.Community...)
			}
		}
	}
	return out
}

// parseCommunityRule 解析一个 [community "名称"] section。
func parseCommunityRule(sec *ini.Section) (CommunityRule, bool) {
	rule := CommunityRule{Name: sec.Name()}
	for _, s := range strings.Split(sec.Key("ASN").String(), ",") {
		s = strings.TrimSpace(strings.ToUpper(s))
		if s == "" {
			continue
		}
		s = strings.TrimPrefix(s, "AS")
		asn, err := strconv.ParseUint(s, 10, 32)
		if err != nil {
			fmt.Printf("skip invalid ASN %q in section %q\n", s, sec.Name())
			continue
		}
		if rule.ASNs == nil {
			rule.ASNs = map[uint32]bool{}
		}
		rule.ASNs[uint32(asn)] = true
	}
	for _, kw := range strings.Split(sec.Key("ORG").String(), "|") {
		kw = strings.TrimSpace(kw)
		if kw != "" {
			rule.Orgs = append(rule.Orgs, kw)
		}
	}
	for _, c := range strings.Split(sec.Key("COMMUNITY").String(), ",") {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		v, err := ParseCommunity(c)
		if err != nil {
			fmt.Printf("skip %v in section %q\n", err, sec.Name())
			continue
		}
		rule.Community = append(rule.Community, v)
	}
	rule.Default = sec.Key("DEFAULT").MustBool(false)
	if len(rule.Community) == 0 || (len(rule.ASNs) == 0 && len(rule.Orgs) == 0 && !rule.Default) {
		fmt.Printf("skip incomplete community section %q (need ASN/ORG or DEFAULT, plus COMMUNITY)\n", sec.Name())
		return rule, false
	}
	return rule, true
}

func loadIni(configPath string) *BGPConfig {
	cfg, err := ini.Load(configPath)
	if err != nil {
		fmt.Printf("Failed to load config: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("start load config")

	server := cfg.Section("server")
	bgpConfig.ID = server.Key("RouterId").String()
	sAsn, _ := strconv.Atoi(server.Key("ASN").String())
	bgpConfig.ServerASN = sAsn
	bgpConfig.NextHop = server.Key("NextHop").String()
	bgpConfig.UpdateSource = server.Key("UpdateSource").String()

	// 每个 [peer ...] section 解析成一个 peer。
	// 注意 ini 库会把同名的重复 section 合并，所以多个 peer 要用不同的 section 名，
	// 例如 [peer "peer1"]、[peer "peer2"]。
	bgpConfig.Peers = nil
	for _, sec := range cfg.Sections() {
		if !isPeerSection(sec.Name()) {
			continue
		}
		ip := strings.TrimSpace(sec.Key("IP").String())
		asn, err := strconv.Atoi(strings.TrimSpace(sec.Key("ASN").String()))
		if ip == "" || err != nil || asn <= 0 {
			fmt.Printf("skip invalid peer section %q: IP=%q ASN=%q\n", sec.Name(), ip, sec.Key("ASN").String())
			continue
		}
		bgpConfig.Peers = append(bgpConfig.Peers, PeerConfig{
			Name: sec.Name(),
			IP:   ip,
			ASN:  asn,
		})
		fmt.Printf("loaded peer %s: IP=%s ASN=%d\n", sec.Name(), ip, asn)
	}
	if len(bgpConfig.Peers) == 0 {
		fmt.Println("warning: no peer configured")
	}

	// 每个 [community "名称"] section 解析成一条运营商 → community 规则。
	bgpConfig.Communities = nil
	for _, sec := range cfg.Sections() {
		if !isCommunitySection(sec.Name()) {
			continue
		}
		if rule, ok := parseCommunityRule(sec); ok {
			bgpConfig.Communities = append(bgpConfig.Communities, rule)
			fmt.Printf("loaded community rule %s: ASN=%d ORG=%v COMMUNITY=%v\n",
				rule.Name, len(rule.ASNs), rule.Orgs, rule.Community)
		}
	}

	return &bgpConfig
}

func main() {
	log := logrus.New()
	configFile := flag.String("c", "config.json", "config file")
	userCountry := flag.String("l", "CN", "country")

	flag.Parse()
	*userCountry = strings.ToUpper(*userCountry)
	COUNTRY = *userCountry
	fmt.Println(configFile)
	bgpConfig := loadIni(*configFile)

	s := server.NewBgpServer(server.LoggerOption(&myLogger{logger: log}))
	wg.Add(1)
	go s.Serve()

	// global configuration
	if err := s.StartBgp(context.Background(), &api.StartBgpRequest{
		Global: &api.Global{
			Asn:        uint32(bgpConfig.ServerASN),
			RouterId:   bgpConfig.ID,
			ListenPort: 179, // -1 gobgp won't listen on tcp:
			//UseMultiplePaths: true,
			ListenAddresses: []string{"0.0.0.0"},
			GracefulRestart: &api.GracefulRestart{
				Enabled:             true, // 启用Graceful Restart
				RestartTime:         120,  // 重启时间（以秒为单位）
				NotificationEnabled: true, // 启用Graceful Restart通知
			},
		},
	}); err != nil {
		log.Fatal(err)
	}

	// monitor the change of the peer state
	if err := s.WatchEvent(context.Background(), &api.WatchEventRequest{Peer: &api.WatchEventRequest_Peer{}}, func(r *api.WatchEventResponse) {
		if p := r.GetPeer(); p != nil && p.Type == api.WatchEventResponse_PeerEvent_STATE {
			log.Info(p)
		}
	}); err != nil {
		log.Fatal(err)
	}
	// 循环添加 INI 配置文件中的每一个 Peer 邻居
	for _, peer := range bgpConfig.Peers {
		n := &api.Peer{
			Conf: &api.PeerConf{
				NeighborAddress: peer.IP,
				PeerAsn:         uint32(peer.ASN),
			},
			Transport: &api.Transport{
				LocalAddress: bgpConfig.UpdateSource,
			},
			EbgpMultihop: &api.EbgpMultihop{
				Enabled:     true,
				MultihopTtl: 32, // 设置跳数
			},
		}
		if err := s.AddPeer(context.Background(), &api.AddPeerRequest{Peer: n}); err != nil {
			log.Errorf("Failed to add peer %s (%s): %v", peer.IP, peer.Name, err)
		} else {
			log.Infof("Successfully added BGP peer: %s AS%d (%s)", peer.IP, peer.ASN, peer.Name)
		}
	}
	// add routes
	// do something useful here instead of exiting
	//USA_BGP.ZipLoad("USA_BGPZip.gob")
	executable, _ := os.Executable()
	dir := filepath.Dir(executable)
	fileDir := filepath.Join(dir, "ChinaBGPZip.gob")
	ChinaBGP.ZipLoad(fileDir)
	for _, k := range ChinaBGP.MaskRouteList {

		for _, data := range k {
			format := ChinaBGP.ChangFormat(data)
			if *userCountry == "CN" {
				if format.Country == "CN" {
					Add(s, format)
				}
			} else if *userCountry == "NCN" {
				if format.Country != "CN" {
					Add(s, format)
				}
			} else if *userCountry == "ALL" {
				Add(s, format)
			} else {
				if format.Country == COUNTRY {
					Add(s, format)
				}

			}

		}
	}
	Get(s)

	wg.Wait()
}

// implement github.com/osrg/gobgp/v3/pkg/log/Logger interface
