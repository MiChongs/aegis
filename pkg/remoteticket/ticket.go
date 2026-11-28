// Package remoteticket 远程控制的凭证：设备票据、连接票据、中继放行凭证（EdDSA / Ed25519 JWT），
// 以及 TURN 临时凭据与节点请求签名的计算。契约见 Voyage 仓库 remote/docs/protocol.md 第 3、5 节，
// 服务端说明见 docs/remote-control.md。
//
// ── 谁签、谁验 ──
//
// Aegis 做所有判断（谁能连谁、是否免密、走哪条路、用哪个中继、限速多少），结论签成凭证；
// 会合服务、中继节点、被控端引擎只持有公钥（JWKS），离线验签，运行时不回头问 Aegis。
//
//	设备票据 typ=device   aud=voyage-rendezvous                 被控端登记会合服务
//	连接票据 typ=connect  aud=voyage-rendezvous, voyage-peer    控制端发起一次连接（jti = sid）
//	放行凭证 typ=relay    aud=voyage-relay                      中继节点配对
//
// 字段只增不改，验证方忽略不认识的字段。nbf = iat − 60 秒，验证方对 exp / nbf 各留 60 秒误差。
//
// ── 密钥 ──
//
// 签名钥匙是 Ed25519 种子（REMOTE_TICKET_KEYS，逗号分隔，第一把签名、其余只出现在 JWKS 里供轮换），
// 没配时从 JWT_SECRET 用 HKDF 派生（与一起听同一个做法，但盐与用途不同，两边的钥匙互不相同）。
// kid 取公钥 SHA-256 的前 12 字节（base64url），同一把钥匙在每个实例上算出的 kid 相同。
//
// 用户 ID 一律是对外的 16 位 ID（users.public_id）：凭证对持有者可读，主键不出服务端。
package remoteticket

import (
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	// Issuer 凭证签发方。
	Issuer = "aegis"

	// AudienceRendezvous 会合服务。
	AudienceRendezvous = "voyage-rendezvous"
	// AudiencePeer 被控端引擎。
	AudiencePeer = "voyage-peer"
	// AudienceRelay 中继节点。
	AudienceRelay = "voyage-relay"

	// TypeDevice 设备票据。
	TypeDevice = "device"
	// TypeConnect 连接票据。
	TypeConnect = "connect"
	// TypeRelay 中继放行凭证。
	TypeRelay = "relay"

	// DeviceTTL 设备票据有效期（到期前 1 小时由客户端换新）。
	DeviceTTL = 12 * time.Hour
	// DefaultConnectTTL 连接票据默认有效期；应用配置可调 30–300 秒。
	DefaultConnectTTL = 60 * time.Second
	// MinConnectTTL / MaxConnectTTL 连接票据有效期的上下限。
	MinConnectTTL = 30 * time.Second
	MaxConnectTTL = 300 * time.Second
	// RelayTTL 放行凭证有效期：只在配对那一刻检查，配好之后的连接不受过期影响。
	RelayTTL = 10 * time.Minute
	// DefaultMaxPairs 一张放行凭证默认最多配对几次（换线路、断线重连都要重新配对）。
	DefaultMaxPairs = 8

	// ClockSkew nbf 比 iat 早这么多；验证方对 exp / nbf 也各留这么多误差。
	ClockSkew = 60 * time.Second
)

// ErrWrongType 凭证类型不对（拿设备票据当连接票据用之类）。
var ErrWrongType = errors.New("remote ticket has the wrong typ")

// Common 三种凭证共有的字段。sub 没有 omitempty：设备没有主人时契约要求是空串。
type Common struct {
	Issuer    string           `json:"iss"`
	Subject   string           `json:"sub"`
	Audience  jwt.ClaimStrings `json:"aud"`
	IssuedAt  *jwt.NumericDate `json:"iat"`
	NotBefore *jwt.NumericDate `json:"nbf"`
	ExpiresAt *jwt.NumericDate `json:"exp"`
	ID        string           `json:"jti"`
	// App 所属应用的 appKey。
	App string `json:"app"`
	// Type device / connect / relay。
	Type string `json:"typ"`
}

// GetExpirationTime 实现 jwt.Claims。
func (c Common) GetExpirationTime() (*jwt.NumericDate, error) { return c.ExpiresAt, nil }

// GetIssuedAt 实现 jwt.Claims。
func (c Common) GetIssuedAt() (*jwt.NumericDate, error) { return c.IssuedAt, nil }

// GetNotBefore 实现 jwt.Claims。
func (c Common) GetNotBefore() (*jwt.NumericDate, error) { return c.NotBefore, nil }

// GetIssuer 实现 jwt.Claims。
func (c Common) GetIssuer() (string, error) { return c.Issuer, nil }

// GetSubject 实现 jwt.Claims。
func (c Common) GetSubject() (string, error) { return c.Subject, nil }

// GetAudience 实现 jwt.Claims。
func (c Common) GetAudience() (jwt.ClaimStrings, error) { return c.Audience, nil }

// stamp 填共有字段：时间、签发方、受众、类型。
func (c *Common) stamp(typ string, audience []string, now time.Time, ttl time.Duration, jti string) time.Time {
	expires := now.Add(ttl)
	c.Issuer = Issuer
	c.Type = typ
	c.Audience = append(jwt.ClaimStrings(nil), audience...)
	c.IssuedAt = jwt.NewNumericDate(now)
	c.NotBefore = jwt.NewNumericDate(now.Add(-ClockSkew))
	c.ExpiresAt = jwt.NewNumericDate(expires)
	c.ID = jti
	return c.ExpiresAt.Time
}

// DeviceClaims 设备票据（被控端登记会合服务用）。
type DeviceClaims struct {
	Common
	// Device 设备号（应用自己的设备号，与云服务设备中心同一个号）。
	Device string `json:"dev"`
	// RemoteID 设备码（9 位数字）。
	RemoteID string `json:"rid"`
	// PKHash base64url(SHA-256(pk))，无填充；会合服务据此核对登记的公钥。
	PKHash string `json:"pkh"`
	// Platform windows / linux / macos。
	Platform string `json:"plt"`
}

// RelayRef 连接票据里选定的中继节点。
type RelayRef struct {
	Node  string `json:"node"`
	Addr  string `json:"addr"`
	WS    string `json:"ws"`
	Grant string `json:"grant"`
}

// ConnectClaims 连接票据（控制端发起一次连接用，jti = sid）。
type ConnectClaims struct {
	Common
	// Session 会话（同 jti）。
	Session string `json:"sid"`
	// ControllerDevice / ControllerRemoteID 控制端设备号与设备码（没登记过被控能力时设备码为空）。
	ControllerDevice   string `json:"cdev"`
	ControllerRemoteID string `json:"crid"`
	// TargetDevice / TargetRemoteID 被控端设备号与设备码。
	TargetDevice   string `json:"tdev"`
	TargetRemoteID string `json:"trid"`
	// Own 控制者就是被控端的主人（同账号）。
	Own bool `json:"own"`
	// Passwordless 被控端可免密放行（= Own 且被控端允许同账号免密）。
	Passwordless bool `json:"pwl"`
	// Route auto / p2p / relay。
	Route string `json:"route"`
	// Kind desktop / file / terminal / camera / port_forward。
	Kind string `json:"kind"`
	// Permissions 允许的权限，被控端取与本机设置的交集。
	Permissions []string `json:"perm"`
	// Nickname / Avatar / Number 控制者昵称、头像、远航号码（被控端展示，防冒充）。
	Nickname string `json:"nick"`
	Avatar   string `json:"avt"`
	Number   string `json:"num"`
	// AccountAgeDays 控制者账号注册天数（被控端防诈骗提示用）。
	AccountAgeDays int `json:"age"`
	// Relay 选定的中继节点；route=p2p 时没有。
	Relay *RelayRef `json:"rly,omitempty"`
	// BandwidthKbps 本次中继限速（kbit/s，0 = 不限），只用于展示，真正执行的是放行凭证里的值。
	BandwidthKbps int64 `json:"bw"`
	// ICE 本次会话的 ICE 服务器（同 4.3 回复的 iceServers，含本会话的 TURN 临时凭据）；route=p2p 时没有。
	// 会合服务把它转给被控端（PunchHole.voyage_ice_servers），被控端的仅中继 WebRTC 应答用它。
	ICE []string `json:"ice,omitempty"`
}

// RelayClaims 中继放行凭证（中继节点配对用）。
type RelayClaims struct {
	Common
	Session string `json:"sid"`
	// Node 只能在这个节点上用。
	Node string `json:"node"`
	// Kbps 每个方向的限速，kbit/s；0 = 不限。
	Kbps int64 `json:"kbps"`
	// ControllerDevice / TargetRemoteID 双方，记录用。
	ControllerDevice string `json:"cdev"`
	TargetRemoteID   string `json:"trid"`
	// MaxPairs 本凭证最多配对几次。
	MaxPairs int `json:"max"`
}

// ── 钥匙 ──

// Key 一把 Ed25519 签名钥匙。
type Key struct {
	ID      string
	Private ed25519.PrivateKey
	Public  ed25519.PublicKey
}

// KeyFromSeed 由 32 字节种子得到钥匙；kid 取公钥 SHA-256 的前 12 字节（base64url）。
func KeyFromSeed(seed []byte) (Key, error) {
	if len(seed) != ed25519.SeedSize {
		return Key{}, fmt.Errorf("ed25519 seed must be %d bytes, got %d", ed25519.SeedSize, len(seed))
	}
	private := ed25519.NewKeyFromSeed(seed)
	public := private.Public().(ed25519.PublicKey)
	return Key{ID: KeyID(public), Private: private, Public: public}, nil
}

// KeyID 公钥的 kid。
func KeyID(public ed25519.PublicKey) string {
	sum := sha256.Sum256(public)
	return base64.RawURLEncoding.EncodeToString(sum[:12])
}

// ParseSeeds 解析配置里的种子列表（逗号分隔，标准或 URL 安全 base64 均可，有无填充均可），第一把用于签名。
func ParseSeeds(raw string) ([]Key, error) {
	var keys []Key
	for _, item := range strings.Split(raw, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		seed, err := DecodeBase64(item)
		if err != nil {
			return nil, fmt.Errorf("remote ticket key is not base64: %w", err)
		}
		key, err := KeyFromSeed(seed)
		if err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, nil
}

// DeriveSeed 没有单独配置钥匙时，从主服务已有的密钥派生（HKDF-SHA256）。
// 多实例部署无需额外配置即得到同一把钥匙；盐与用途和一起听不同，两边的钥匙互不相同。
func DeriveSeed(secret string) ([]byte, error) {
	if strings.TrimSpace(secret) == "" {
		return nil, errors.New("remote ticket: no secret to derive from")
	}
	return hkdf.Key(sha256.New, []byte(secret), []byte("aegis-remote-control"), "ticket-signing-v1", ed25519.SeedSize)
}

// DecodeBase64 标准或 URL 安全 base64，有无填充均可。
func DecodeBase64(value string) ([]byte, error) {
	value = strings.TrimRight(strings.TrimSpace(value), "=")
	if strings.ContainsAny(value, "-_") {
		return base64.RawURLEncoding.DecodeString(value)
	}
	return base64.RawStdEncoding.DecodeString(value)
}

// ── 签发 ──

// Signer 签发凭证（Aegis 用）。
type Signer struct {
	active Key
	all    []Key
}

// NewSigner keys[0] 签名，其余只出现在 JWKS 里供轮换期验证。
func NewSigner(keys []Key) (*Signer, error) {
	if len(keys) == 0 {
		return nil, errors.New("remote ticket: no signing key")
	}
	return &Signer{active: keys[0], all: append([]Key(nil), keys...)}, nil
}

// KeyID 当前签名钥匙的 kid。
func (s *Signer) KeyID() string { return s.active.ID }

// Keys 全部钥匙的公钥表（kid → 公钥），验签用。
func (s *Signer) Keys() map[string]ed25519.PublicKey {
	out := make(map[string]ed25519.PublicKey, len(s.all))
	for _, key := range s.all {
		out[key.ID] = key.Public
	}
	return out
}

func (s *Signer) sign(claims jwt.Claims) (string, error) {
	token := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims)
	token.Header["kid"] = s.active.ID
	return token.SignedString(s.active.Private)
}

// IssueDevice 签一张设备票据；时间、iss、aud、typ 由这里填，claims.ID 为空时 jti 随机。
func (s *Signer) IssueDevice(claims DeviceClaims, now time.Time, ttl time.Duration) (string, time.Time, error) {
	if ttl <= 0 {
		ttl = DeviceTTL
	}
	expires := claims.stamp(TypeDevice, []string{AudienceRendezvous}, now, ttl, orNewID(claims.ID))
	raw, err := s.sign(claims)
	return raw, expires, err
}

// IssueConnect 签一张连接票据；jti = claims.Session（必填）。
func (s *Signer) IssueConnect(claims ConnectClaims, now time.Time, ttl time.Duration) (string, time.Time, error) {
	if strings.TrimSpace(claims.Session) == "" {
		return "", time.Time{}, errors.New("remote ticket: connect ticket needs a session")
	}
	ttl = ClampConnectTTL(ttl)
	if claims.Permissions == nil {
		claims.Permissions = []string{}
	}
	expires := claims.stamp(TypeConnect, []string{AudienceRendezvous, AudiencePeer}, now, ttl, claims.Session)
	raw, err := s.sign(claims)
	return raw, expires, err
}

// IssueRelay 签一张中继放行凭证（claims.ID 为空时 jti 随机）。
func (s *Signer) IssueRelay(claims RelayClaims, now time.Time, ttl time.Duration) (string, time.Time, error) {
	if strings.TrimSpace(claims.Session) == "" || strings.TrimSpace(claims.Node) == "" {
		return "", time.Time{}, errors.New("remote ticket: relay grant needs a session and a node")
	}
	if ttl <= 0 {
		ttl = RelayTTL
	}
	if claims.MaxPairs <= 0 {
		claims.MaxPairs = DefaultMaxPairs
	}
	expires := claims.stamp(TypeRelay, []string{AudienceRelay}, now, ttl, orNewID(claims.ID))
	raw, err := s.sign(claims)
	return raw, expires, err
}

// ClampConnectTTL 连接票据有效期夹在 30–300 秒，0 取默认 60 秒。
func ClampConnectTTL(ttl time.Duration) time.Duration {
	switch {
	case ttl <= 0:
		return DefaultConnectTTL
	case ttl < MinConnectTTL:
		return MinConnectTTL
	case ttl > MaxConnectTTL:
		return MaxConnectTTL
	}
	return ttl
}

func orNewID(id string) string {
	if strings.TrimSpace(id) != "" {
		return id
	}
	return NewID()
}

// NewID 随机 UUID（v4），会话号与 jti 用。
func NewID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// ── JWKS ──

// JWK 一把公钥的 JWK 表示（RFC 8037 OKP）。
type JWK struct {
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	Alg string `json:"alg"`
}

// JWKS 公钥集合。
type JWKS struct {
	Keys []JWK `json:"keys"`
}

// JWKS 全部公钥（含轮换中的旧钥）。
func (s *Signer) JWKS() JWKS { return KeysJWKS(s.all) }

// KeysJWKS 把钥匙列表编成 JWKS。
func KeysJWKS(keys []Key) JWKS {
	out := JWKS{Keys: make([]JWK, 0, len(keys))}
	for _, key := range keys {
		out.Keys = append(out.Keys, JWK{
			Kty: "OKP", Crv: "Ed25519", X: base64.RawURLEncoding.EncodeToString(key.Public),
			Kid: key.ID, Use: "sig", Alg: "EdDSA",
		})
	}
	return out
}

// ParseJWKS 解析 JWKS 文本里的 Ed25519 公钥（其它类型的钥匙忽略）。
func ParseJWKS(raw []byte) (map[string]ed25519.PublicKey, error) {
	var doc JWKS
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	out := make(map[string]ed25519.PublicKey, len(doc.Keys))
	for _, key := range doc.Keys {
		if key.Kty != "OKP" || key.Crv != "Ed25519" || key.Kid == "" {
			continue
		}
		x, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(key.X, "="))
		if err != nil || len(x) != ed25519.PublicKeySize {
			continue
		}
		out[key.Kid] = ed25519.PublicKey(x)
	}
	if len(out) == 0 {
		return nil, errors.New("jwks has no Ed25519 key")
	}
	return out, nil
}

// ── 验证（验证方的参考实现；Aegis 自己验旧凭证、测试与测试向量都用它）──

// VerifyOptions 验证参数。Now 为零时用当前时间；Leeway 为零时用 ClockSkew。
type VerifyOptions struct {
	Now    time.Time
	Leeway time.Duration
}

func (o VerifyOptions) parserOptions(audience string) []jwt.ParserOption {
	leeway := o.Leeway
	if leeway <= 0 {
		leeway = ClockSkew
	}
	opts := []jwt.ParserOption{
		jwt.WithValidMethods([]string{jwt.SigningMethodEdDSA.Alg()}),
		jwt.WithIssuer(Issuer),
		jwt.WithAudience(audience),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(leeway),
	}
	if !o.Now.IsZero() {
		now := o.Now
		opts = append(opts, jwt.WithTimeFunc(func() time.Time { return now }))
	}
	return opts
}

// keyfunc 按 kid 取公钥；alg 只认 EdDSA（由 WithValidMethods 保证）。
func keyfunc(keys map[string]ed25519.PublicKey) jwt.Keyfunc {
	return func(token *jwt.Token) (any, error) {
		kid, _ := token.Header["kid"].(string)
		key, ok := keys[kid]
		if !ok {
			return nil, fmt.Errorf("unknown remote ticket key %q", kid)
		}
		return key, nil
	}
}

func verify(raw string, keys map[string]ed25519.PublicKey, audience, typ string, claims jwt.Claims, typeOf func() string, opts VerifyOptions) error {
	if _, err := jwt.ParseWithClaims(raw, claims, keyfunc(keys), opts.parserOptions(audience)...); err != nil {
		return err
	}
	if typeOf() != typ {
		return ErrWrongType
	}
	return nil
}

// VerifyDevice 验一张设备票据（aud 含 voyage-rendezvous、typ=device）。
func VerifyDevice(raw string, keys map[string]ed25519.PublicKey, opts VerifyOptions) (*DeviceClaims, error) {
	claims := &DeviceClaims{}
	if err := verify(raw, keys, AudienceRendezvous, TypeDevice, claims, func() string { return claims.Type }, opts); err != nil {
		return nil, err
	}
	return claims, nil
}

// VerifyConnect 验一张连接票据；audience 取 voyage-rendezvous 或 voyage-peer（验证方是谁就填谁）。
func VerifyConnect(raw string, keys map[string]ed25519.PublicKey, audience string, opts VerifyOptions) (*ConnectClaims, error) {
	claims := &ConnectClaims{}
	if err := verify(raw, keys, audience, TypeConnect, claims, func() string { return claims.Type }, opts); err != nil {
		return nil, err
	}
	if claims.Session == "" || claims.Session != claims.ID {
		return nil, errors.New("remote ticket: connect ticket sid must equal jti")
	}
	return claims, nil
}

// VerifyRelay 验一张放行凭证；node 非空时还要求凭证是给这个节点的。
func VerifyRelay(raw string, keys map[string]ed25519.PublicKey, node string, opts VerifyOptions) (*RelayClaims, error) {
	claims := &RelayClaims{}
	if err := verify(raw, keys, AudienceRelay, TypeRelay, claims, func() string { return claims.Type }, opts); err != nil {
		return nil, err
	}
	if node != "" && claims.Node != node {
		return nil, errors.New("remote ticket: relay grant is for another node")
	}
	return claims, nil
}

// ── 设备公钥 ──

// ParsePublicKey 解析设备公钥（base64，32 字节）。
func ParsePublicKey(value string) (ed25519.PublicKey, error) {
	raw, err := DecodeBase64(value)
	if err != nil {
		return nil, fmt.Errorf("device public key is not base64: %w", err)
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("device public key must be %d bytes, got %d", ed25519.PublicKeySize, len(raw))
	}
	return ed25519.PublicKey(raw), nil
}

// PKHash 设备票据里的 pkh：base64url(SHA-256(pk))，无填充。
func PKHash(pk []byte) string {
	sum := sha256.Sum256(pk)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
