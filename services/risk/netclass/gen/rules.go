package main

import (
	"strings"
	"unicode"
)

// 机房判定规则：一个地址段只要满足任一条就算机房（云主机、IDC、CDN、VPN 与代理服务的出口）。
//
//  1. 宣告它的 ASN 在 hostingASNs 里
//  2. ASN 的机构名（IPtoASN 的描述，形如「CHINANET-IDC-BJ-AP - IDC, China Telecommunications Corporation」）
//     含 hostingTokens 里的整词，或含 hostingPhrases 里的词组，且不含 residentialPhrases
//  3. ip2region 给的运营商名是 hostingISPs 里的云厂商、CDN
//
// 国内各地运营商的 IDC 多数有自己的 ASN，机构名带 IDC（ChinaNet-Jiangsu-Changzhou-Liyang-IDC、UNICOM-JSWX-IDC、
// ShanXiMCC-IDC……），第 2 条能认出来；云厂商在 ip2region 里写成「阿里」「腾讯」「华为」「金山云」，第 3 条补上
// 用运营商 ASN 宣告的那部分。仍有一部分 IDC 直接用省网的地址段与 ASN（比如部分电信 IDC 挂在 AS4134 下），
// 公开数据里认不出来，这部分按接入网处理。

// hostingASNs 已知的云厂商、机房、CDN、VPN 服务的 ASN（机构名里没有明显关键词的那些）
var hostingASNs = map[int64]bool{
	// 国内云厂商
	37963: true, 45102: true, 24429: true, // 阿里云、阿里巴巴（境外）、淘宝
	45090: true, 132203: true, 132591: true, // 腾讯
	55990: true, 136907: true, // 华为云
	38365: true, 55967: true, // 百度
	59019: true,               // 金山云
	135377: true,              // UCloud
	137718: true, 138699: true, // 火山引擎、字节跳动
	// 境外云、机房、CDN
	16509: true, 14618: true, // Amazon
	15169: true, 396982: true, // Google（GOOGLE、GOOGLE-CLOUD-PLATFORM）
	8075: true,                // Microsoft
	31898: true,               // Oracle
	13335: true, 209242: true, // Cloudflare（含 WARP）
	20940: true, 16625: true, // Akamai
	54113: true,  // Fastly
	14061: true,  // DigitalOcean
	63949: true,  // Linode
	20473: true,  // Vultr（Choopa）
	16276: true,  // OVH
	24940: true,  // Hetzner
	21859: true,  // Zenlayer
	9009: true,   // M247
	60781: true, 28753: true, // Leaseweb
	51167: true,              // Contabo
	47583: true,              // Hostinger
	12876: true,              // Scaleway
	36007: true,              // Kamatera
	212238: true,             // Datacamp（CDN77）
	60068: true,              // CDN77
	40676: true,              // Psychz
	35916: true,              // Multacom
	36352: true,              // ColoCrossing
	906: true,                // DMIT
	25820: true,              // IT7
	62240: true,              // Clouvider
	8100: true,               // QuadraNet
	63023: true,              // GTHost
	138915: true,             // Kaopu Cloud
	55933: true,              // Cloudie
	199524: true,             // G-Core Labs
	9312: true,               // xTom
	151407: true, 154648: true, // 境外中文机房（Hytron、Termrat 等）
}

// hostingTokens 机构名里出现这些整词就是机房（按非字母数字切词后比较，避免 idc 撞上 cidco 这类词）
var hostingTokens = map[string]bool{
	"idc": true, "vps": true, "cdn": true, "colo": true, "colocation": true, "hosting": true, "hoster": true,
	"datacenter": true, "datacentre": true, "datacenters": true, "server": true, "servers": true, "dedicated": true,
	"cloud": true, "clouds": true, "vpn": true, "proxy": true, "proxies": true,
}

// hostingPhrases 机构名里出现这些词组（小写子串）就是机房：云厂商、CDN 与机房品牌
var hostingPhrases = []string{
	"data center", "data centre", "data-center", "web services", "internet data",
	"alibaba", "aliyun", "tencent", "huawei", "baidu", "kingsoft", "ucloud", "volcano engine", "bytedance", "byteplus",
	"qiniu", "jingdong", "wangsu", "chinanetcenter", "chinacache", "21vianet",
	"amazon", "google", "microsoft", "azure", "oracle", "akamai", "cloudflare", "fastly", "digitalocean", "digital ocean",
	"linode", "vultr", "choopa", "ovh", "hetzner", "zenlayer", "leaseweb", "m247", "contabo", "hostinger", "scaleway",
	"kamatera", "datacamp", "cdn77", "psychz", "multacom", "colocrossing", "racknerd", "hostwinds", "ionos",
	"gthost", "kaopu", "bandwagon", "it7 networks", "dmit", "hytron", "termrat", "cloudinnovation", "cloud innovation",
	"g-core", "gcore", "xtom", "clouvider", "quadranet", "nforce", "worldstream", "servers.com", "hivelocity",
	"incapsula", "imperva", "edgecast", "limelight", "stackpath", "bunny", "netlify", "vercel", "heroku",
	"mullvad", "nordvpn", "expressvpn", "private internet access", "proton ag", "surfshark", "datapacket",
}

// residentialPhrases 机构名里有这些词的是住宅网络，不当机房（例如 Google Fiber 是家庭宽带）
var residentialPhrases = []string{"google fiber", "fiber broadband"}

// hostingISPs ip2region 的运营商名（完全一致）里的云厂商与 CDN
var hostingISPs = map[string]bool{
	"阿里": true, "阿里云": true, "阿里巴巴": true, "腾讯": true, "腾讯云": true, "华为": true, "华为云": true,
	"百度": true, "百度云": true, "金山云": true, "字节跳动": true, "火山引擎": true, "网宿科技": true, "优刻得": true,
	"UCloud": true, "七牛云": true, "京东云": true, "天翼云": true, "移动云": true, "联通云": true, "青云": true,
	"世纪互联": true, "蓝汛": true, "Cloudflare": true, "Cloudflare, Inc.": true, "谷歌": true, "Google": true,
	"Google LLC": true, "Amazon": true, "Amazon.com, Inc.": true, "亚马逊": true, "微软": true,
	"Microsoft Corporation": true, "阿卡迈": true, "Akamai": true, "Akamai International B.V.": true,
	"Akamai Technologies, Inc.": true, "Zenlayer": true, "自由云托管": true,
}

// HostingAS ASN 与机构名看起来是不是机房
func HostingAS(asn int64, name string) bool {
	if hostingASNs[asn] {
		return true
	}
	lower := strings.ToLower(name)
	for _, p := range residentialPhrases {
		if strings.Contains(lower, p) {
			return false
		}
	}
	for _, w := range strings.FieldsFunc(lower, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if hostingTokens[w] {
			return true
		}
	}
	for _, p := range hostingPhrases {
		if strings.Contains(lower, p) {
			return true
		}
	}
	return false
}

// HostingISP ip2region 的运营商名是不是云厂商或 CDN
func HostingISP(isp string) bool { return hostingISPs[strings.TrimSpace(isp)] }
