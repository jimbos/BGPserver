# BGPserver
a live BGP server peer FOR any country  实时获取全球BGP 路由软件<br>
路由采集信息以中国地区为优化any cast类型的路由
###    编辑config.ini 配置文件 设定相关参数
###    运行命令 参数 -c 为指定config.ini 文件路径（相对路径即可）
###    -l 参数 指定需要获得的国家路由 例如CN、US 特定两个参数NCN 所有非CN路由 ALL 为全球BGP路由 
. 例如 bgp -c ./config.ini -l ALL  为全球BGP bgp -c ./config.ini -l US 为美国路由 无需区分大小写
. bgp -c ./config.ini -l NCN 为非CN路由<br>
. config.ini配置文件只需简单设置 服务器routerid peer nexthop 和peer端IP 和peer 端ASN 和updateSource 即可 
###    config.ini 支持配置多个 Peer
每个 Peer 写一个 `[peer "名字"]` 段，名字各不相同（peer1、peer2 …），`IP` 是对端地址，`ASN` 是对端 ASN：

```ini
[server]
RouterId = 192.168.1.23
ASN = 11111
NextHop = 192.168.1.23
UpdateSource = 192.168.1.23

[peer "peer1"]
IP = 192.0.2.10
ASN = 65001

[peer "peer2"]
IP = 192.0.2.20
ASN = 65002
```

只配置一个 Peer 时，原来的 `[peer]` 段仍然可用；但不要写多个同名 `[peer]`，ini 库会把同名 section 合并成一个。
###    按运营商自动打 community

config.ini 里每个 `[community "运营商"]` 段是一条规则：命中 origin ASN 或 AS 名时，给路由的 BGP 属性加上 `COMMUNITY`：

```ini
[community "中国电信"]
ASN = 4134, 4809, 4812, 4816
COMMUNITY = 65000:100

[community "中国联通"]
ASN = 4837
ORG = CNCGROUP | China Unicom
COMMUNITY = 65000:200, 65000:201
```

- `ASN`：匹配 origin ASN（ASPath 最后一个 ASN），逗号分隔，`9808` 或 `AS9808` 都行
- `ORG`：不区分大小写的子串，匹配 `map.json.gz` 里 AS 名的前半段（如 `China Unicom`）；多个关键词用 `|` 分隔
- `COUNTRY`：按 origin AS 的注册国家匹配，ISO 3166-1 alpha-2 国家码，逗号分隔（如 `JP, KR, SG`）；取 `map.json.gz` 里 AS 名末尾的国家字段，适合按地区打标（注册国不等于用户实际位置，CDN/云厂商常落在大厂注册地）
- `PREFIX`：按路由前缀匹配（CIDR，逗号分隔，如 `203.0.113.0/24, 198.51.100.0/24`），落在其中的前缀生效
- `PREFIX_FILE`：每行一个 CIDR 的文件路径（`#` 开头为注释）
- `COMMUNITY`：`ASN:VALUE` 标准 community，逗号分隔可写多个；也可写 well-known 名字 `NO_EXPORT` / `NO_ADVERTISE` / `NO_EXPORT_SUBCONFED` / `NO_PEER` / `BLACKHOLE`
- 同一条路由可以命中多条规则，community 会都加上（重复的自动去重）
- `DEFAULT = true`：兜底规则，前面的规则都没命中时才用（只写 `DEFAULT` + `COMMUNITY` 即可）
- `EXCLUSIVE = true`：独占规则，命中后忽略其它非独占规则的命中，用于 CDN 这类独立分类（避免再被国家/地区规则打标）

按地区 / CDN 的写法示例：

```ini
[community "亚太"]
COUNTRY = JP, KR, SG
COMMUNITY = 65000:200, 65000:201

[community "CDN"]
ASN = 13335
EXCLUSIVE = true
COMMUNITY = 65000:300
```

> 国家/地区与国家码的对应清单、CDN ASN 清单按需自行维护，不随仓库提供。
  <br>
##### 程序运行需要两个文件 map.json.gz、chinaBGPZip.gob 务必放置于bgp文件同一目录下 
##### 刷新这两个数据文件：`cd BGP && go run ./cmd/refreshdata`
- 默认从 RIPE RIS 的 rrc21 latest-bview（MRT RIB）重建 `ChinaBGPZip.gob`，从 bgp.potaroo.net 的 autnums.html 重建 `map.json.gz`
- 可选项：`-rib <url|本地文件>`、`-gob-out`、`-asn-url`、`-asn-out`、`-caida <as-org2info.txt.gz>`（用 CAIDA 组织表生成 map.json.gz，potaroo 兜底）、`-no-rib`、`-no-asn`
##### 生成合并版运营商 community 配置：`cd BGP && go run ./cmd/gencommunity -policies ./vyos-aspath.txt -caida ./caida-as2org.txt.gz -snapshot ./ChinaBGPZip.gob`
- 输入：VyOS/FRR 的 `set policy as-path-list ...` 文本（`-policies`，可选）、CAIDA as2org、ChinaBGPZip.gob
- 输出：`communities-merged.ini`（`-out`）；`-unassigned-out unassigned-orgs.csv` 可导出未归属 ASN
- 归类：CAIDA org_name/aut_name 关键词优先（cernet/cstnet、unicom、mobile、telecom、catv），再用 as-path-list 补缺，都没命中列入未归属 → 运行时由 `DEFAULT` 规则兜底
##### 建议在能科学上网的环境下运行 否则不一定保证能接收到实时路由
##### BGP 通信端口为TCP 179 请注意开发防火墙
##### *仅用于学习目的*
