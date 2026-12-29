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
  <br>
##### 程序运行需要两个文件 map.json.gz、chinaBGPZip.gob 务必放置于bgp文件同一目录下 
##### 刷新这两个数据文件：`cd BGP && go run ./cmd/refreshdata`
- 默认从 RIPE RIS 的 rrc21 latest-bview（MRT RIB）重建 `ChinaBGPZip.gob`，从 bgp.potaroo.net 的 autnums.html 重建 `map.json.gz`
- 可选项：`-rib <url|本地文件>`、`-gob-out`、`-asn-url`、`-asn-out`、`-no-rib`、`-no-asn`
##### 建议在能科学上网的环境下运行 否则不一定保证能接收到实时路由
##### BGP 通信端口为TCP 179 请注意开发防火墙
##### *仅用于学习目的*
