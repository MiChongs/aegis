package engine

import (
	"encoding/json"
	"strings"
	"time"

	"aegis/services/risk/geopolicy"
	"aegis/services/risk/internal/bundle"
	"aegis/services/risk/netclass"
	"aegis/services/risk/netgeo"

	uaparser "github.com/mileusna/useragent"
)

// Device 客户端上报的设备要素
type Device struct {
	ID         string            `json:"id"`
	Platform   string            `json:"platform,omitempty"`
	Brand      string            `json:"brand,omitempty"`
	Model      string            `json:"model,omitempty"`
	OSVersion  string            `json:"osVersion,omitempty"`
	AppVersion string            `json:"appVersion,omitempty"`
	Screen     string            `json:"screen,omitempty"`
	Locale     string            `json:"locale,omitempty"`
	Timezone   string            `json:"timezone,omitempty"`
	Emulator   bool              `json:"emulator,omitempty"`
	Rooted     bool              `json:"rooted,omitempty"`
	Attrs      map[string]string `json:"attrs,omitempty"`
}

// Geo 调用方给出的网络情报。
//
// 属地与 ASN（Country、Province、City、ISP、ASN）平时由风控按 IP 离线查（netgeo），调用方不传；
// 控制台模拟器要假设属地时才传，传了任一项就整组以调用方为准（HasLocation）。
// 代理、VPN、Tor、机房与情报分是主服务接的外部 IP 情报，与风控自己的判定（netclass）取并集。
type Geo struct {
	Country    string `json:"country,omitempty"`
	Province   string `json:"province,omitempty"`
	City       string `json:"city,omitempty"`
	ISP        string `json:"isp,omitempty"`
	ASN        int64  `json:"asn,omitempty"`
	Proxy      bool   `json:"proxy,omitempty"`
	VPN        bool   `json:"vpn,omitempty"`
	Tor        bool   `json:"tor,omitempty"`
	Datacenter bool   `json:"datacenter,omitempty"`
	IPScore    int    `json:"ipScore,omitempty"`
	// Lat、Lng 控制台模拟器在地图上选的落点：给了就按城市精度当作这次请求的位置（见 HasPoint）
	Lat float64 `json:"lat,omitempty"`
	Lng float64 `json:"lng,omitempty"`
}

// HasPoint 调用方给了坐标
func (g Geo) HasPoint() bool { return g.Lat != 0 || g.Lng != 0 }

// HasLocation 调用方给了属地（见 Geo）
func (g Geo) HasLocation() bool {
	return g.Country != "" || g.Province != "" || g.City != "" || g.ISP != "" || g.ASN != 0
}

// Request 一次评估的输入（与 RPC 契约解耦，测试与模拟直接构造）
type Request struct {
	Scene      string `json:"scene"`
	AppID      int64  `json:"appId"`
	UserID     int64  `json:"userId,omitempty"`
	IdentityID int64  `json:"identityId,omitempty"`
	Account    string `json:"account,omitempty"`
	// AccountUserID 登录名对应的已有账号（校验前查到的，不代表是本人；0 = 不存在或没查）
	AccountUserID int64  `json:"accountUserId,omitempty"`
	IP            string `json:"ip,omitempty"`
	UserAgent     string `json:"userAgent,omitempty"`
	Device        Device `json:"device"`
	Geo           Geo    `json:"geo"`
	CaptchaPassed bool   `json:"captchaPassed,omitempty"`
	// CaptchaUnavailable 这个应用拿不到图形验证码：验证码处置转人工复核
	CaptchaUnavailable bool           `json:"captchaUnavailable,omitempty"`
	RequestID          string         `json:"requestId,omitempty"`
	Phone              string         `json:"phone,omitempty"`
	Email              string         `json:"email,omitempty"`
	TargetUserID       int64          `json:"targetUserId,omitempty"`
	Amount             float64        `json:"amount,omitempty"`
	Extra              map[string]any `json:"extra,omitempty"`
	Now                time.Time      `json:"now"`
}

// DeviceEnv 表达式里的 device.*
type DeviceEnv struct {
	ID         string `expr:"id" json:"id"`
	Platform   string `expr:"platform" json:"platform"`
	Brand      string `expr:"brand" json:"brand"`
	Model      string `expr:"model" json:"model"`
	OSVersion  string `expr:"os_version" json:"os_version"`
	AppVersion string `expr:"app_version" json:"app_version"`
	Emulator   bool   `expr:"emulator" json:"emulator"`
	Rooted     bool   `expr:"rooted" json:"rooted"`
	Present    bool   `expr:"present" json:"present"`
}

// ClientEnv 表达式里的 client.*（User-Agent 解析）
type ClientEnv struct {
	Browser  string `expr:"browser" json:"browser"`
	Version  string `expr:"version" json:"version"`
	OS       string `expr:"os" json:"os"`
	Mobile   bool   `expr:"mobile" json:"mobile"`
	Bot      bool   `expr:"bot" json:"bot"`
	Headless bool   `expr:"headless" json:"headless"`
	Empty    bool   `expr:"empty" json:"empty"`
	Length   int    `expr:"length" json:"length"`
}

// NetEnv 表达式里的 net.*（属地与 ASN 见 netgeo，网络类别见 netclass）
type NetEnv struct {
	Country  string `expr:"country" json:"country"` // ISO 代码，港澳台是 HK / MO / TW
	Province string `expr:"province" json:"province"`
	City     string `expr:"city" json:"city"`
	ISP      string `expr:"isp" json:"isp"`
	ASN      int64  `expr:"asn" json:"asn"`
	ASName   string `expr:"as_name" json:"as_name"`
	Proxy    bool   `expr:"proxy" json:"proxy"`
	VPN      bool   `expr:"vpn" json:"vpn"`
	Tor      bool   `expr:"tor" json:"tor"`
	// Datacenter 机房出口：云主机、IDC、CDN、VPN 与代理服务（netclass.Hosting，或外部情报这样判定）
	Datacenter bool   `expr:"datacenter" json:"datacenter"`
	Score      int    `expr:"score" json:"score"`
	IPv6       bool   `expr:"ipv6" json:"ipv6"`
	Private    bool   `expr:"private" json:"private"`
	Subnet     string `expr:"subnet" json:"subnet"` // 见 netclass.Subnet：大陆接入网为空
	// Operator 国内运营商（chinanet / cmcc / unicom / cernet / cstnet / drpeng，IPv4 与 IPv6），不在这几家的地址段里为空
	Operator string `expr:"operator" json:"operator"`
	// Mainland 中国大陆的地址（按 BGP 宣告，港澳台不在内）
	Mainland bool `expr:"mainland" json:"mainland"`
	// Shared 大陆接入网的 IPv4 共享出口（运营商级 NAT 或单位 NAT，多人共用一个地址），见 netclass
	Shared bool `expr:"shared" json:"shared"`
}

// GeoEnv 表达式里的 geo.*：落点、所在区域，以及与这个账号登录地理画像的比较（见 geopolicy）。
// 画像只在账号确认存在时读取（已登录，或登录前认出了账号），其余请求 profiled 为 false、距离与信号为零值
type GeoEnv struct {
	Located   bool     `expr:"located" json:"located"`
	Lat       float64  `expr:"lat" json:"lat"`
	Lng       float64  `expr:"lng" json:"lng"`
	Precision string   `expr:"precision" json:"precision"`
	Zones     []string `expr:"zones" json:"zones"`

	Profiled         bool    `expr:"profiled" json:"profiled"`
	Logins           int     `expr:"logins" json:"logins"`
	KnownCountries   int     `expr:"known_countries" json:"known_countries"`
	TravelKM         float64 `expr:"travel_km" json:"travel_km"`
	GapMinutes       float64 `expr:"gap_minutes" json:"gap_minutes"`
	SpeedKMH         float64 `expr:"speed_kmh" json:"speed_kmh"`
	HomeKM           float64 `expr:"home_km" json:"home_km"`
	HomeRadiusKM     float64 `expr:"home_radius_km" json:"home_radius_km"`
	ImpossibleTravel bool    `expr:"impossible_travel" json:"impossible_travel"`
	NewCountry       bool    `expr:"new_country" json:"new_country"`
	NewProvince      bool    `expr:"new_province" json:"new_province"`
	NewCity          bool    `expr:"new_city" json:"new_city"`
	FarFromHome      bool    `expr:"far_from_home" json:"far_from_home"`
}

// ListEnv 表达式里的 list.*
type ListEnv struct {
	Block bool     `expr:"block" json:"block"`
	Allow bool     `expr:"allow" json:"allow"`
	Watch bool     `expr:"watch" json:"watch"`
	Types []string `expr:"types" json:"types"` // 命中的名单类型
}

// Env 规则、派生特征看到的全部事实。用具名结构而不是 map：保存规则时就能做编译期校验，
// 写错变量名是当场的编译错误，而不是永远不命中的静默规则。
type Env struct {
	Scene         string             `expr:"scene" json:"scene"`
	AppID         int64              `expr:"app_id" json:"app_id"`
	UserID        int64              `expr:"user_id" json:"user_id"`
	Account       string             `expr:"account" json:"account"`
	AccountUserID int64              `expr:"account_user_id" json:"account_user_id"`
	IP            string             `expr:"ip" json:"ip"`
	DeviceID      string             `expr:"device_id" json:"device_id"`
	UA            string             `expr:"ua" json:"ua"`
	Phone         string             `expr:"phone" json:"phone"`
	PhonePrefix   string             `expr:"phone_prefix" json:"phone_prefix"`
	Email         string             `expr:"email" json:"email"`
	EmailDomain   string             `expr:"email_domain" json:"email_domain"`
	Amount        float64            `expr:"amount" json:"amount"`
	TargetUserID  int64              `expr:"target_user_id" json:"target_user_id"`
	CaptchaPassed bool               `expr:"captcha_passed" json:"captcha_passed"`
	CaptchaReady  bool               `expr:"captcha_available" json:"captcha_available"`
	LoggedIn      bool               `expr:"logged_in" json:"logged_in"`
	Hour          int                `expr:"hour" json:"hour"`
	Weekday       int                `expr:"weekday" json:"weekday"` // 1=周一 … 7=周日
	Device        DeviceEnv          `expr:"device" json:"device"`
	Client        ClientEnv          `expr:"client" json:"client"`
	Net           NetEnv             `expr:"net" json:"net"`
	Geo           GeoEnv             `expr:"geo" json:"geo"`
	List          ListEnv            `expr:"list" json:"list"`
	Extra         map[string]any     `expr:"extra" json:"extra"`
	F             map[string]float64 `expr:"F" json:"F"` // 特征
	M             map[string]float64 `expr:"M" json:"M"` // 模型分
}

// Variable 变量目录的一项（控制台上的变量提示）
type Variable struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Label string `json:"label"`
}

// Variables 表达式变量目录。TestVariablesMatchEnv 钉死它与 Env 的字段一一对应。
func Variables() []Variable {
	return []Variable{
		{"scene", "string", "场景"}, {"app_id", "int", "应用 ID"}, {"user_id", "int", "用户 ID（未登录为 0）"},
		{"account", "string", "登录名 / 邮箱 / 手机号"}, {"account_user_id", "int", "登录名对应的已有账号（校验前，不存在为 0）"}, {"ip", "string", "客户端 IP"}, {"device_id", "string", "设备 ID"},
		{"ua", "string", "User-Agent"}, {"phone", "string", "手机号"}, {"phone_prefix", "string", "手机号段（前 7 位）"},
		{"email", "string", "邮箱"}, {"email_domain", "string", "邮箱域名"}, {"amount", "float", "金额"},
		{"target_user_id", "int", "对方用户 ID"}, {"captcha_passed", "bool", "已通过图形验证码"}, {"captcha_available", "bool", "应用能出图形验证码"}, {"logged_in", "bool", "已登录"},
		{"hour", "int", "小时（0-23，服务器时区）"}, {"weekday", "int", "星期（1=周一）"},
		{"device.id", "string", "设备 ID"}, {"device.platform", "string", "平台"}, {"device.brand", "string", "品牌"},
		{"device.model", "string", "型号"}, {"device.os_version", "string", "系统版本"}, {"device.app_version", "string", "应用版本"},
		{"device.emulator", "bool", "模拟器"}, {"device.rooted", "bool", "已 Root / 越狱"}, {"device.present", "bool", "带了设备信息"},
		{"client.browser", "string", "浏览器"}, {"client.version", "string", "浏览器版本"}, {"client.os", "string", "操作系统"},
		{"client.mobile", "bool", "移动端"}, {"client.bot", "bool", "爬虫"}, {"client.headless", "bool", "无头浏览器"},
		{"client.empty", "bool", "空 UA"}, {"client.length", "int", "UA 长度"},
		{"net.country", "string", "国家或地区（ISO 代码，香港 HK、澳门 MO、台湾 TW）"}, {"net.province", "string", "省份（全称）"}, {"net.city", "string", "城市"},
		{"net.isp", "string", "运营商（移动、联通、电信、阿里……）"}, {"net.asn", "int", "ASN"}, {"net.as_name", "string", "ASN 机构名"},
		{"net.proxy", "bool", "代理（外部情报）"}, {"net.vpn", "bool", "VPN（外部情报）"},
		{"net.tor", "bool", "Tor 出口"}, {"net.datacenter", "bool", "机房出口（云主机、IDC、CDN、VPN 与代理服务）"}, {"net.score", "int", "IP 情报分"},
		{"net.ipv6", "bool", "IPv6"}, {"net.private", "bool", "内网地址"},
		{"net.subnet", "string", "网段（IPv4 /24、IPv6 /56；大陆家宽、手机、校园网的地址为空，网段里是互不相关的用户）"},
		{"net.operator", "string", "国内运营商（chinanet 电信 / cmcc 移动 / unicom 联通 / cernet 教育网 / cstnet 科技网 / drpeng 鹏博士，其余为空）"},
		{"net.mainland", "bool", "中国大陆地址"},
		{"net.shared", "bool", "共享出口（大陆家宽、手机、校园网的 IPv4，多人共用一个地址；以 IP 为主体的计数改按地址 + 设备）"},
		{"geo.located", "bool", "有落点坐标"}, {"geo.lat", "float", "落点纬度（属地的代表点）"}, {"geo.lng", "float", "落点经度"},
		{"geo.precision", "string", "落点精度（city / province / country）"}, {"geo.zones", "[]string", "落点所在的地理区域（键，如 \"cn_core\" in geo.zones）"},
		{"geo.profiled", "bool", "账号有登录地理画像"}, {"geo.logins", "int", "画像里的登录次数"}, {"geo.known_countries", "int", "画像里登录过的国家数"},
		{"geo.travel_km", "float", "与上次登录的距离（公里，已扣除定位不确定半径）"}, {"geo.gap_minutes", "float", "距上次登录的分钟数"},
		{"geo.speed_kmh", "float", "与上次登录之间的移动速度（km/h）"}, {"geo.home_km", "float", "与常住地的距离（公里）"},
		{"geo.home_radius_km", "float", "常住范围半径（公里）"}, {"geo.impossible_travel", "bool", "不可能旅行"},
		{"geo.new_country", "bool", "首次从这个国家登录"}, {"geo.new_province", "bool", "首次从这个省份登录"}, {"geo.new_city", "bool", "首次从这个城市登录"},
		{"geo.far_from_home", "bool", "远离常住地"},
		{"list.block", "bool", "命中黑名单"}, {"list.allow", "bool", "命中白名单"}, {"list.watch", "bool", "命中观察名单"},
		{"list.types", "[]string", "命中的名单类型"},
		{"extra", "map", "场景入参（extra.<字段>）"}, {"F", "map", "特征（F.<键>）"}, {"M", "map", "模型分（M.<键>）"},
	}
}

// PhonePrefix 手机号段：去掉国家码与符号后的前 7 位
func PhonePrefix(phone string) string {
	var digits strings.Builder
	for _, r := range phone {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	d := digits.String()
	if strings.HasPrefix(phone, "+86") || (len(d) == 13 && strings.HasPrefix(d, "86")) {
		d = strings.TrimPrefix(d, "86")
	}
	if len(d) < 7 {
		return d
	}
	return d[:7]
}

// EmailDomain 邮箱域名（小写）
func EmailDomain(email string) string {
	at := strings.LastIndexByte(email, '@')
	if at < 0 || at == len(email)-1 {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(email[at+1:]))
}

var headlessMarkers = []string{"headlesschrome", "phantomjs", "puppeteer", "playwright", "selenium", "webdriver", "electron/"}

var botMarkers = []string{"bot", "spider", "crawl", "curl/", "wget/", "python-requests", "python-urllib", "okhttp/", "go-http-client", "java/", "httpclient", "axios/", "node-fetch", "libwww"}

func parseClient(ua string) ClientEnv {
	out := ClientEnv{Length: len(ua), Empty: strings.TrimSpace(ua) == ""}
	if out.Empty {
		return out
	}
	parsed := uaparser.Parse(ua)
	out.Browser = parsed.Name
	out.Version = parsed.Version
	out.OS = parsed.OS
	out.Mobile = parsed.Mobile || parsed.Tablet
	out.Bot = parsed.Bot
	lower := strings.ToLower(ua)
	for _, m := range headlessMarkers {
		if strings.Contains(lower, m) {
			out.Headless = true
			break
		}
	}
	if !out.Bot {
		for _, m := range botMarkers {
			if strings.Contains(lower, m) {
				out.Bot = true
				break
			}
		}
	}
	return out
}

// Normalize 补齐派生字段：时间、网段、号段、域名
func (r *Request) Normalize() {
	if r.Now.IsZero() {
		r.Now = time.Now()
	}
	r.Scene = strings.TrimSpace(r.Scene)
	r.IP = strings.TrimSpace(r.IP)
	r.Account = strings.TrimSpace(r.Account)
	r.Email = strings.TrimSpace(r.Email)
	if r.Email == "" && strings.Contains(r.Account, "@") {
		r.Email = r.Account
	}
	if r.Device.ID == "" {
		if v, ok := r.Extra["deviceId"].(string); ok {
			r.Device.ID = v
		}
	}
	r.Geo.Country = strings.ToUpper(strings.TrimSpace(r.Geo.Country))
}

// BuildEnv 从请求装配表达式环境（特征与模型分稍后填入）
func BuildEnv(r Request) Env {
	weekday := int(r.Now.Weekday())
	if weekday == 0 {
		weekday = 7
	}
	env := Env{
		Scene: r.Scene, AppID: r.AppID, UserID: r.UserID, Account: r.Account, AccountUserID: r.AccountUserID, IP: r.IP, DeviceID: r.Device.ID,
		UA: r.UserAgent, Phone: r.Phone, PhonePrefix: PhonePrefix(r.Phone), Email: r.Email, EmailDomain: EmailDomain(r.Email),
		Amount: r.Amount, TargetUserID: r.TargetUserID, CaptchaPassed: r.CaptchaPassed, CaptchaReady: !r.CaptchaUnavailable, LoggedIn: r.UserID > 0,
		Hour: r.Now.Hour(), Weekday: weekday,
		Device: DeviceEnv{
			ID: r.Device.ID, Platform: strings.ToLower(r.Device.Platform), Brand: r.Device.Brand, Model: r.Device.Model,
			OSVersion: r.Device.OSVersion, AppVersion: r.Device.AppVersion, Emulator: r.Device.Emulator, Rooted: r.Device.Rooted,
			Present: r.Device.ID != "",
		},
		Client: parseClient(r.UserAgent),
		Net:    BuildNet(r.IP, r.Geo),
		Extra:  r.Extra,
		F:      map[string]float64{},
		M:      map[string]float64{},
	}
	if env.Extra == nil {
		env.Extra = map[string]any{}
	}
	env.Geo = BuildGeo(env.Net, r.Geo)
	return env
}

// BuildGeo 落点：调用方给了坐标（模拟器）按城市精度用它，否则取属地的代表点（netgeo）。区域与画像信号稍后填入
func BuildGeo(n NetEnv, g Geo) GeoEnv {
	out := GeoEnv{Zones: []string{}}
	if g.HasPoint() {
		out.Located, out.Lat, out.Lng, out.Precision = true, g.Lat, g.Lng, netgeo.PrecisionCity
		return out
	}
	if lat, lng, precision := netgeo.PointOf(n.Country, n.Province, n.City); precision != "" {
		out.Located, out.Lat, out.Lng, out.Precision = true, lat, lng, precision
	}
	return out
}

// GeoPlace 环境里的落点（地理策略判定用）
func GeoPlace(env *Env) geopolicy.Place {
	return geopolicy.Place{Country: env.Net.Country, Province: env.Net.Province, City: env.Net.City, ISP: env.Net.ISP, ASN: env.Net.ASN,
		ASName: env.Net.ASName, Lat: env.Geo.Lat, Lng: env.Geo.Lng, Precision: env.Geo.Precision}
}

// BuildNet 地址的网络事实：属地与 ASN 按地址离线查（调用方给了属地时用调用方的，见 Geo），
// 网络类别按 netclass，机房、Tor 与外部情报取并集
func BuildNet(ip string, geo Geo) NetEnv {
	out := NetEnv{Proxy: geo.Proxy, VPN: geo.VPN, Tor: geo.Tor, Datacenter: geo.Datacenter, Score: geo.IPScore}
	if geo.HasLocation() {
		out.Country, out.Province, out.City, out.ISP, out.ASN = geo.Country, geo.Province, geo.City, geo.ISP, geo.ASN
	}
	addr := netclass.Parse(ip)
	if !addr.IsValid() {
		return out
	}
	if !geo.HasLocation() {
		info := netgeo.Lookup(addr)
		out.Country, out.Province, out.City, out.ISP, out.ASN, out.ASName = info.Country, info.Province, info.City, info.ISP, info.ASN, info.ASName
	}
	out.IPv6 = addr.Is6()
	out.Private = addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast()
	out.Operator = string(netclass.Lookup(addr))
	out.Mainland = netclass.Mainland(addr)
	out.Shared = netclass.SharedAddr(addr)
	out.Datacenter = out.Datacenter || netclass.Hosting(addr)
	out.Tor = out.Tor || netclass.Tor(addr)
	out.Subnet = netclass.Subnet(ip)
	return out
}

// EntityValue 特征主体在本次请求里的取值（空串 = 这次请求没有这个主体，特征取默认值）
func EntityValue(env *Env, entity string) string {
	switch entity {
	case bundle.EntityUser:
		if env.UserID > 0 {
			return itoa(env.UserID)
		}
	case bundle.EntityAccount:
		return strings.ToLower(env.Account)
	case bundle.EntityDevice:
		return env.DeviceID
	case bundle.EntityIP:
		return env.IP
	case bundle.EntityIPSubnet:
		return env.Net.Subnet
	case bundle.EntityPhone:
		return env.Phone
	case bundle.EntityEmailDomain:
		return env.EmailDomain
	case bundle.EntityApp:
		return itoa(env.AppID)
	}
	return ""
}

// asMap 把环境转成 zen / OPA 用的普通对象。手写而不是 JSON 往返：这是热路径，
// 而 OPA 对 map[string]any / []any / 基本类型之外的值会再走一遍反射序列化。
func (env *Env) asMap() map[string]any {
	types := make([]any, len(env.List.Types))
	for i, t := range env.List.Types {
		types[i] = t
	}
	zones := make([]any, len(env.Geo.Zones))
	for i, z := range env.Geo.Zones {
		zones[i] = z
	}
	return map[string]any{
		"scene": env.Scene, "app_id": env.AppID, "user_id": env.UserID, "account": env.Account, "ip": env.IP,
		"device_id": env.DeviceID, "ua": env.UA, "phone": env.Phone, "phone_prefix": env.PhonePrefix, "email": env.Email,
		"email_domain": env.EmailDomain, "amount": env.Amount, "target_user_id": env.TargetUserID,
		"captcha_passed": env.CaptchaPassed, "captcha_available": env.CaptchaReady, "logged_in": env.LoggedIn, "hour": env.Hour, "weekday": env.Weekday,
		"device": map[string]any{
			"id": env.Device.ID, "platform": env.Device.Platform, "brand": env.Device.Brand, "model": env.Device.Model,
			"os_version": env.Device.OSVersion, "app_version": env.Device.AppVersion, "emulator": env.Device.Emulator,
			"rooted": env.Device.Rooted, "present": env.Device.Present,
		},
		"client": map[string]any{
			"browser": env.Client.Browser, "version": env.Client.Version, "os": env.Client.OS, "mobile": env.Client.Mobile,
			"bot": env.Client.Bot, "headless": env.Client.Headless, "empty": env.Client.Empty, "length": env.Client.Length,
		},
		"net": map[string]any{
			"country": env.Net.Country, "province": env.Net.Province, "city": env.Net.City, "isp": env.Net.ISP, "asn": env.Net.ASN,
			"as_name": env.Net.ASName, "proxy": env.Net.Proxy, "vpn": env.Net.VPN, "tor": env.Net.Tor, "datacenter": env.Net.Datacenter,
			"score": env.Net.Score, "ipv6": env.Net.IPv6, "private": env.Net.Private, "subnet": env.Net.Subnet,
			"operator": env.Net.Operator, "mainland": env.Net.Mainland, "shared": env.Net.Shared,
		},
		"geo": map[string]any{
			"located": env.Geo.Located, "lat": env.Geo.Lat, "lng": env.Geo.Lng, "precision": env.Geo.Precision, "zones": zones,
			"profiled": env.Geo.Profiled, "logins": env.Geo.Logins, "known_countries": env.Geo.KnownCountries, "travel_km": env.Geo.TravelKM,
			"gap_minutes": env.Geo.GapMinutes, "speed_kmh": env.Geo.SpeedKMH, "home_km": env.Geo.HomeKM, "home_radius_km": env.Geo.HomeRadiusKM,
			"impossible_travel": env.Geo.ImpossibleTravel, "new_country": env.Geo.NewCountry, "new_province": env.Geo.NewProvince,
			"new_city": env.Geo.NewCity, "far_from_home": env.Geo.FarFromHome,
		},
		"list":  map[string]any{"block": env.List.Block, "allow": env.List.Allow, "watch": env.List.Watch, "types": types},
		"extra": plainValue(env.Extra),
		"F":     floatMap(env.F),
		"M":     floatMap(env.M),
	}
}

func floatMap(m map[string]float64) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// plainValue 任意 JSON 解出来的值已经是基本类型；其它类型走一次 JSON 往返
func plainValue(v any) any {
	switch x := v.(type) {
	case nil, bool, string, float64, int, int64, json.Number:
		return x
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = plainValue(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = plainValue(e)
		}
		return out
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out any
	_ = json.Unmarshal(raw, &out)
	return out
}

// Fingerprint 设备指纹要素的扁平形态：事件、图谱、向量共用同一套键
func (d Device) Fingerprint() map[string]string {
	out := map[string]string{}
	put := func(k, v string) {
		if v != "" {
			out[k] = v
		}
	}
	put("platform", strings.ToLower(d.Platform))
	put("brand", d.Brand)
	put("model", d.Model)
	put("os_version", d.OSVersion)
	put("app_version", d.AppVersion)
	put("screen", d.Screen)
	put("locale", d.Locale)
	put("timezone", d.Timezone)
	if d.Emulator {
		out["emulator"] = "true"
	}
	if d.Rooted {
		out["rooted"] = "true"
	}
	for k, v := range d.Attrs {
		put("x."+k, v)
	}
	return out
}
