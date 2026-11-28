package remoteticket

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// ── 固定输入：测试向量（docs/remote-control.md#测试向量 逐字照抄，Rust 端拿它们对照）──

var (
	// vectorSeed 签名种子：字节 0x00..0x1f。
	vectorSeed = func() []byte {
		b := make([]byte, 32)
		for i := range b {
			b[i] = byte(i)
		}
		return b
	}()
	// vectorDeviceSeed 设备私钥种子：32 个 0x42。
	vectorDeviceSeed = []byte(strings.Repeat("\x42", 32))
	// vectorNodeKey 节点密钥：字节 0x01..0x20。
	vectorNodeKey = func() []byte {
		b := make([]byte, 32)
		for i := range b {
			b[i] = byte(i + 1)
		}
		return b
	}()
	// vectorNow 签发时刻 1764356800（秒）。
	vectorNow = time.Unix(1764356800, 0)
)

const (
	vectorSID   = "7f0c2a2e-6c1d-4c1e-9a43-2a9e5b0c1d10"
	vectorNonce = "00112233445566778899aabbccddeeff"
	vectorPath  = "/api/remote/node/heartbeat"
	vectorBody  = `{"kind":"relay"}`
)

// 期望值：Ed25519 签名是确定的、JSON 按字段顺序输出，整张 JWT 逐字节固定。另用 Python（cryptography + hmac）独立复算过。
const (
	wantKID       = "Vkdap1RjR0wChd9d"
	wantJWKSX     = "A6EHv_POEL4dcN0Y50vAmWfk1jCbpQ1fHdyGZBJVMbg"
	wantDevicePK  = "IVL40Zt5HSRFMkLhXy6rbLfP+ntqXtMAl5YOBpiB2xI="
	wantDevicePKH = "MJfi3uLLSjS1OEDNtwWu1xBnw29o2w4PVZw_P6BDMV8"

	wantDeviceTicket = "eyJhbGciOiJFZERTQSIsImtpZCI6IlZrZGFwMVJqUjB3Q2hkOWQiLCJ0eXAiOiJKV1QifQ." +
		"eyJpc3MiOiJhZWdpcyIsInN1YiI6IjEyMzQ1Njc4OTAxMjM0NTYiLCJhdWQiOlsidm95YWdlLXJlbmRlenZvdXMiXSwiaWF0IjoxNzY0MzU2ODAwLCJuYmYiOjE3NjQzNTY3NDAsImV4cCI6MTc2NDQwMDAwMCwianRpIjoiZGV2LXRpY2tldC0xIiwiYXBwIjoidm95YWdlIiwidHlwIjoiZGV2aWNlIiwiZGV2IjoiZGV2LWt1YnVudHUtMDEiLCJyaWQiOiIxMjM0NTY3ODkiLCJwa2giOiJNSmZpM3VMTFNqUzFPRUROdHdXdTF4Qm53MjlvMnc0UFZad19QNkJETVY4IiwicGx0IjoibGludXgifQ." +
		"cTQYAaU_vZBAwwdM5mCnhp8e76tyi5EKwZKpQB6nZNFWO_zMqfOzsLpfyXWrfNZNVCC2SkDp6muWfzkkgQ4vBA"

	wantRelayGrant = "eyJhbGciOiJFZERTQSIsImtpZCI6IlZrZGFwMVJqUjB3Q2hkOWQiLCJ0eXAiOiJKV1QifQ." +
		"eyJpc3MiOiJhZWdpcyIsInN1YiI6IiIsImF1ZCI6WyJ2b3lhZ2UtcmVsYXkiXSwiaWF0IjoxNzY0MzU2ODAwLCJuYmYiOjE3NjQzNTY3NDAsImV4cCI6MTc2NDM1NzQwMCwianRpIjoiZ3JhbnQtMSIsImFwcCI6InZveWFnZSIsInR5cCI6InJlbGF5Iiwic2lkIjoiN2YwYzJhMmUtNmMxZC00YzFlLTlhNDMtMmE5ZTViMGMxZDEwIiwibm9kZSI6InJseS1oay0xIiwia2JwcyI6ODAwMCwiY2RldiI6ImRldi13aW4tMDIiLCJ0cmlkIjoiMTIzNDU2Nzg5IiwibWF4Ijo4fQ." +
		"SDde3S3U5bPNJszglxBX_HsasD23gUM2P2EQMyijktZYs8UNOzDUSjtVTHTDzuQd4JT7p9tEacAzcooGgGJoAw"

	wantConnectSignature = "elCJ9LK8G5mG_B6TGh5yN7W4FIcs4xsme5iW4avlui1fpVqXjUk2nkgCpd9CiL-h-5YGwcirvlM20K34xlmiAw"

	wantNodeKeyText   = "AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA"
	wantTURNSecretHex = "51ffa296e0293a25925c84638e120bdb6093aa645df5b1d8c83f39e17076a643"
	wantTURNUsername  = "1764357400:7f0c2a2e-6c1d-4c1e-9a43-2a9e5b0c1d10:8000"
	wantTURNPassword  = "ieZoes090sX0gEc+mrdrFNTwMow="
	wantTURNURL       = "turn://1764357400%3A7f0c2a2e-6c1d-4c1e-9a43-2a9e5b0c1d10%3A8000:ieZoes090sX0gEc+mrdrFNTwMow=@relay.example.com:3478?transport=udp"
	wantBodyHash      = "d1ff96a6403e92f464cf440853677701ddc7aabd539bff118d579dfd7be0607a"
	wantSignature     = "nPBTWbLYzXzdwrJPVg-o-01qixflWzS-WMvWdAk9rsw"
	wantDeviceProof   = "/99Ipe8w5FXYFfNznfJCl45cGyh90uIPRltDBNzJ87JHPBUCFrXyENVM91x4Eh5Xj4u6v+/Wb3PlmPGkJLvHCA=="
)

func vectorSigner(t *testing.T) *Signer {
	t.Helper()
	key, err := KeyFromSeed(vectorSeed)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := NewSigner([]Key{key})
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

func vectorDevicePK() ed25519.PublicKey {
	return ed25519.NewKeyFromSeed(vectorDeviceSeed).Public().(ed25519.PublicKey)
}

func vectorDevice(t *testing.T, signer *Signer) string {
	t.Helper()
	raw, _, err := signer.IssueDevice(DeviceClaims{
		Common: Common{Subject: "1234567890123456", App: "voyage", ID: "dev-ticket-1"},
		Device: "dev-kubuntu-01", RemoteID: "123456789", PKHash: PKHash(vectorDevicePK()), Platform: "linux",
	}, vectorNow, DeviceTTL)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func vectorRelay(t *testing.T, signer *Signer) string {
	t.Helper()
	raw, _, err := signer.IssueRelay(RelayClaims{
		Common:  Common{App: "voyage", ID: "grant-1"},
		Session: vectorSID, Node: "rly-hk-1", Kbps: 8000, ControllerDevice: "dev-win-02", TargetRemoteID: "123456789", MaxPairs: 8,
	}, vectorNow, RelayTTL)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func vectorConnect(t *testing.T, signer *Signer, grant string) string {
	t.Helper()
	raw, _, err := signer.IssueConnect(ConnectClaims{
		Common:  Common{Subject: "6543210987654321", App: "voyage"},
		Session: vectorSID, ControllerDevice: "dev-win-02", ControllerRemoteID: "",
		TargetDevice: "dev-kubuntu-01", TargetRemoteID: "123456789",
		Own: false, Passwordless: false, Route: "auto", Kind: "desktop",
		Permissions: []string{"keyboard", "clipboard", "file"},
		Nickname:    "小明", Avatar: "https://example.com/a.png", Number: "88888", AccountAgeDays: 400,
		Relay:         &RelayRef{Node: "rly-hk-1", Addr: "relay.example.com:21117", WS: "wss://relay.example.com/ws/relay", Grant: grant},
		BandwidthKbps: 8000,
		ICE:           []string{"stun:relay.example.com:3478", wantTURNURL},
	}, vectorNow, DefaultConnectTTL)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestVectorsKeysAndJWKS(t *testing.T) {
	signer := vectorSigner(t)
	if signer.KeyID() != wantKID {
		t.Fatalf("kid = %s, want %s", signer.KeyID(), wantKID)
	}
	jwks := signer.JWKS()
	if len(jwks.Keys) != 1 || jwks.Keys[0].X != wantJWKSX || jwks.Keys[0].Kid != wantKID ||
		jwks.Keys[0].Kty != "OKP" || jwks.Keys[0].Crv != "Ed25519" || jwks.Keys[0].Alg != "EdDSA" || jwks.Keys[0].Use != "sig" {
		t.Fatalf("unexpected jwks %+v", jwks)
	}
	if got := base64.StdEncoding.EncodeToString(vectorDevicePK()); got != wantDevicePK {
		t.Fatalf("device pk = %s", got)
	}
	if got := PKHash(vectorDevicePK()); got != wantDevicePKH {
		t.Fatalf("pkh = %s", got)
	}
}

func TestVectorsTicketsAreByteExact(t *testing.T) {
	signer := vectorSigner(t)
	if got := vectorDevice(t, signer); got != wantDeviceTicket {
		t.Fatalf("device ticket drifted:\n%s", got)
	}
	grant := vectorRelay(t, signer)
	if grant != wantRelayGrant {
		t.Fatalf("relay grant drifted:\n%s", grant)
	}
	connect := vectorConnect(t, signer, grant)
	if parts := strings.Split(connect, "."); len(parts) != 3 || parts[2] != wantConnectSignature {
		t.Fatalf("connect ticket drifted:\n%s", connect)
	}
}

func TestVectorsVerifyThroughPublishedJWKS(t *testing.T) {
	signer := vectorSigner(t)
	raw, err := json.Marshal(signer.JWKS())
	if err != nil {
		t.Fatal(err)
	}
	keys, err := ParseJWKS(raw)
	if err != nil {
		t.Fatal(err)
	}
	at := VerifyOptions{Now: vectorNow.Add(time.Second)}

	device, err := VerifyDevice(wantDeviceTicket, keys, at)
	if err != nil {
		t.Fatal(err)
	}
	if device.Subject != "1234567890123456" || device.RemoteID != "123456789" || device.Device != "dev-kubuntu-01" ||
		device.PKHash != wantDevicePKH || device.Platform != "linux" || device.App != "voyage" {
		t.Fatalf("device claims %+v", device)
	}

	relay, err := VerifyRelay(wantRelayGrant, keys, "rly-hk-1", at)
	if err != nil {
		t.Fatal(err)
	}
	if relay.Session != vectorSID || relay.Kbps != 8000 || relay.MaxPairs != 8 || relay.TargetRemoteID != "123456789" {
		t.Fatalf("relay claims %+v", relay)
	}
	if _, err := VerifyRelay(wantRelayGrant, keys, "rly-sg-1", at); err == nil {
		t.Fatal("a grant for another node must be rejected")
	}

	connect := vectorConnect(t, signer, wantRelayGrant)
	for _, audience := range []string{AudienceRendezvous, AudiencePeer} {
		claims, err := VerifyConnect(connect, keys, audience, at)
		if err != nil {
			t.Fatalf("%s: %v", audience, err)
		}
		if claims.Session != vectorSID || claims.TargetRemoteID != "123456789" || claims.Relay == nil ||
			claims.Relay.Grant != wantRelayGrant || claims.Number != "88888" || claims.AccountAgeDays != 400 ||
			len(claims.Permissions) != 3 || claims.Own || claims.Passwordless || len(claims.ICE) != 2 || claims.ICE[1] != wantTURNURL {
			t.Fatalf("connect claims %+v", claims)
		}
	}
	if _, err := VerifyConnect(connect, keys, AudienceRelay, at); err == nil {
		t.Fatal("a connect ticket is not for the relay")
	}
}

func TestVerifyRejectsWrongTypeAudienceTimeAndTampering(t *testing.T) {
	signer := vectorSigner(t)
	keys := signer.Keys()

	// 设备票据冒充连接票据：aud 不含 voyage-peer，typ 也不对
	if _, err := VerifyConnect(wantDeviceTicket, keys, AudienceRendezvous, VerifyOptions{Now: vectorNow}); !errors.Is(err, ErrWrongType) {
		t.Fatalf("device ticket as connect ticket: %v", err)
	}
	// 过期：exp + 60 秒误差之后
	if _, err := VerifyRelay(wantRelayGrant, keys, "", VerifyOptions{Now: vectorNow.Add(RelayTTL + ClockSkew + time.Second)}); err == nil {
		t.Fatal("expired grant must be rejected")
	}
	// 误差之内仍然有效
	if _, err := VerifyRelay(wantRelayGrant, keys, "", VerifyOptions{Now: vectorNow.Add(RelayTTL + ClockSkew - time.Second)}); err != nil {
		t.Fatalf("grant within the skew must pass: %v", err)
	}
	// 尚未生效：nbf = iat − 60，再留 60 秒误差
	if _, err := VerifyDevice(wantDeviceTicket, keys, VerifyOptions{Now: vectorNow.Add(-2*ClockSkew - time.Second)}); err == nil {
		t.Fatal("not-yet-valid ticket must be rejected")
	}
	// 改一个字节的载荷
	parts := strings.Split(wantDeviceTicket, ".")
	payload, _ := base64.RawURLEncoding.DecodeString(parts[1])
	tampered := strings.Replace(string(payload), `"rid":"123456789"`, `"rid":"123456780"`, 1)
	forged := parts[0] + "." + base64.RawURLEncoding.EncodeToString([]byte(tampered)) + "." + parts[2]
	if _, err := VerifyDevice(forged, keys, VerifyOptions{Now: vectorNow}); err == nil {
		t.Fatal("tampered ticket must be rejected")
	}
	// 别的钥匙签的
	other, _ := KeyFromSeed(make([]byte, 32))
	foreign, _ := NewSigner([]Key{other})
	raw, _, _ := foreign.IssueDevice(DeviceClaims{Common: Common{App: "voyage"}, RemoteID: "123456789"}, vectorNow, DeviceTTL)
	if _, err := VerifyDevice(raw, keys, VerifyOptions{Now: vectorNow}); err == nil {
		t.Fatal("ticket signed by an unknown key must be rejected")
	}
	// alg 只认 EdDSA：把头部换成 HS256 / none
	for _, alg := range []string{"HS256", "none"} {
		header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"` + alg + `","kid":"` + wantKID + `","typ":"JWT"}`))
		if _, err := VerifyDevice(header+"."+parts[1]+"."+parts[2], keys, VerifyOptions{Now: vectorNow}); err == nil {
			t.Fatalf("alg %s must be rejected", alg)
		}
	}
}

func TestRotationKeepsOldKeyVerifiable(t *testing.T) {
	oldKey, _ := KeyFromSeed(vectorSeed)
	newSeed := make([]byte, 32)
	newSeed[0] = 9
	newKey, _ := KeyFromSeed(newSeed)
	old, _ := NewSigner([]Key{oldKey})
	rotated, _ := NewSigner([]Key{newKey, oldKey})
	if len(rotated.JWKS().Keys) != 2 || rotated.KeyID() == old.KeyID() {
		t.Fatalf("rotation jwks %+v", rotated.JWKS())
	}
	if _, err := VerifyDevice(vectorDevice(t, old), rotated.Keys(), VerifyOptions{Now: vectorNow}); err != nil {
		t.Fatalf("old key must still verify during rotation: %v", err)
	}
}

func TestIssueFillsCommonFields(t *testing.T) {
	signer := vectorSigner(t)
	raw, expires, err := signer.IssueConnect(ConnectClaims{Session: vectorSID, Common: Common{App: "voyage"}}, vectorNow, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !expires.Equal(vectorNow.Add(MinConnectTTL)) {
		t.Fatalf("connect ttl must be clamped to 30s, got %v", expires.Sub(vectorNow))
	}
	claims, err := VerifyConnect(raw, signer.Keys(), AudiencePeer, VerifyOptions{Now: vectorNow})
	if err != nil {
		t.Fatal(err)
	}
	if claims.ID != vectorSID || claims.Issuer != Issuer || claims.Type != TypeConnect || claims.Permissions == nil ||
		claims.NotBefore.Unix() != vectorNow.Unix()-60 || claims.IssuedAt.Unix() != vectorNow.Unix() {
		t.Fatalf("common fields %+v", claims)
	}
	if ClampConnectTTL(0) != DefaultConnectTTL || ClampConnectTTL(time.Hour) != MaxConnectTTL {
		t.Fatal("connect ttl clamp")
	}
	if _, _, err := signer.IssueConnect(ConnectClaims{}, vectorNow, 0); err == nil {
		t.Fatal("connect ticket without a session must fail")
	}
	if _, _, err := signer.IssueRelay(RelayClaims{Session: vectorSID}, vectorNow, 0); err == nil {
		t.Fatal("relay grant without a node must fail")
	}
	a, _, _ := signer.IssueDevice(DeviceClaims{RemoteID: "1"}, vectorNow, 0)
	b, _, _ := signer.IssueDevice(DeviceClaims{RemoteID: "1"}, vectorNow, 0)
	if a == b {
		t.Fatal("random jti must differ between two device tickets")
	}
}

func TestSeedsAndDerivation(t *testing.T) {
	keys, err := ParseSeeds("AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=, AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8")
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 || keys[0].ID != wantKID || keys[1].ID != wantKID {
		t.Fatalf("std and raw base64 of the same seed must give the same key: %+v", keys)
	}
	if _, err := ParseSeeds("short"); err == nil {
		t.Fatal("a short seed must be rejected")
	}
	a, err := DeriveSeed("jwt-secret")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := DeriveSeed("jwt-secret")
	if string(a) != string(b) || len(a) != 32 {
		t.Fatal("derivation must be deterministic and 32 bytes")
	}
	if _, err := DeriveSeed(" "); err == nil {
		t.Fatal("deriving from an empty secret must fail")
	}
}

func TestVectorsTURN(t *testing.T) {
	key, err := ParseNodeKey(wantNodeKeyText)
	if err != nil || string(key) != string(vectorNodeKey) {
		t.Fatalf("node key parse: %v", err)
	}
	secret := TURNSecret(vectorNodeKey)
	if got := hexString(secret); got != wantTURNSecretHex {
		t.Fatalf("turn secret = %s", got)
	}
	username := TURNUsername(vectorNow.Add(RelayTTL), vectorSID, 8000)
	if username != wantTURNUsername {
		t.Fatalf("turn username = %s", username)
	}
	password := TURNPassword(secret, username)
	if password != wantTURNPassword {
		t.Fatalf("turn password = %s", password)
	}
	link := TURNURL("turn", username, password, "relay.example.com:3478", "udp")
	if link != wantTURNURL {
		t.Fatalf("turn url = %s", link)
	}
	parsed, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	gotPassword, _ := parsed.User.Password()
	if parsed.User.Username() != username || gotPassword != password || parsed.Query().Get("transport") != "udp" {
		t.Fatalf("turn url must round-trip, got %q / %q", parsed.User.Username(), gotPassword)
	}
}

func TestVectorsNodeSignature(t *testing.T) {
	body := []byte(vectorBody)
	if BodyHash(body) != wantBodyHash {
		t.Fatalf("body hash = %s", BodyHash(body))
	}
	sig := SignRequest(vectorNodeKey, "post", vectorPath, 1764356800, vectorNonce, body)
	if sig != wantSignature {
		t.Fatalf("signature = %s", sig)
	}
	if !VerifyRequest(vectorNodeKey, "POST", vectorPath, 1764356800, vectorNonce, body, wantSignature) {
		t.Fatal("signature must verify")
	}
	if !VerifyRequest(vectorNodeKey, "POST", vectorPath, 1764356800, vectorNonce, body, wantSignature+"=") {
		t.Fatal("padding must be tolerated")
	}
	for name, mutate := range map[string]func() bool{
		"body": func() bool {
			return VerifyRequest(vectorNodeKey, "POST", vectorPath, 1764356800, vectorNonce, []byte(`{"kind":"rendezvous"}`), wantSignature)
		},
		"path": func() bool {
			return VerifyRequest(vectorNodeKey, "POST", "/api/remote/node/events", 1764356800, vectorNonce, body, wantSignature)
		},
		"timestamp": func() bool {
			return VerifyRequest(vectorNodeKey, "POST", vectorPath, 1764356801, vectorNonce, body, wantSignature)
		},
		"nonce": func() bool {
			return VerifyRequest(vectorNodeKey, "POST", vectorPath, 1764356800, "ffeeddccbbaa99887766554433221100", body, wantSignature)
		},
		"key": func() bool {
			return VerifyRequest(make([]byte, 32), "POST", vectorPath, 1764356800, vectorNonce, body, wantSignature)
		},
		"garbage": func() bool {
			return VerifyRequest(vectorNodeKey, "POST", vectorPath, 1764356800, vectorNonce, body, "!!")
		},
	} {
		if mutate() {
			t.Errorf("changing the %s must break the signature", name)
		}
	}
	if !ValidNonce(vectorNonce) || ValidNonce("abc") || ValidNonce(strings.Repeat("z", 32)) {
		t.Fatal("nonce validation")
	}
	if !TimestampFresh(1764356800, vectorNow.Add(300*time.Second)) || TimestampFresh(1764356800, vectorNow.Add(301*time.Second)) ||
		TimestampFresh(1764356800, vectorNow.Add(-301*time.Second)) {
		t.Fatal("timestamp window")
	}
	raw, text, err := GenerateNodeKey()
	if err != nil || len(raw) != NodeKeySize || strings.ContainsAny(text, "+/=") {
		t.Fatalf("generated key %q: %v", text, err)
	}
	if again, err := ParseNodeKey(text); err != nil || string(again) != string(raw) {
		t.Fatal("generated key must parse back")
	}
	if _, err := ParseNodeKey("AQID"); err == nil {
		t.Fatal("short node key must be rejected")
	}
}

// 节点同事（remote/relay、remote/server）给的向量：节点密钥是 ASCII 串，签名、TURN 密钥与密码、realm 下的长期凭据。
func TestVectorsFromNodeImplementations(t *testing.T) {
	key := []byte("voyage-node-key-0123456789abcdef")
	if len(key) != NodeKeySize {
		t.Fatal("node key must be 32 bytes")
	}
	if got := SignRequest(key, "POST", "/api/remote/node/heartbeat", 1764356800, vectorNonce, []byte(`{"kind":"rendezvous"}`)); got != "2y2r4w4-S--e8-e20cljciLC2jVFpNmdgXwMRXUR8kA" {
		t.Fatalf("node signature = %s", got)
	}
	secret := TURNSecret(key)
	if got := hexString(secret); got != "c3e4e145fffaddf1c885bebc1fdb1f6369c7439b4ed456d62f265b33d8065cfb" {
		t.Fatalf("turn secret = %s", got)
	}
	username := "1764400000:4f0a9c1e-3b2d-4a55-9f00-1234abcd5678:8000"
	if got := TURNUsername(time.Unix(1764400000, 0), "4f0a9c1e-3b2d-4a55-9f00-1234abcd5678", 8000); got != username {
		t.Fatalf("turn username = %s", got)
	}
	password := TURNPassword(secret, username)
	if password != "yPrgnVJ/dXLljC+Zk4HNt1PEdLw=" {
		t.Fatalf("turn password = %s", password)
	}
	if got := TURNLongTermKey(username, "voyage", password); got != "e764fb8de4779c159da2c024fc4362b3" {
		t.Fatalf("long-term key = %s", got)
	}
}

func TestTURNUsernameRejectsColonInSID(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("a sid with a colon must be rejected")
		}
	}()
	TURNUsername(vectorNow, "a:b", 0)
}

func TestVectorsDeviceProof(t *testing.T) {
	private := ed25519.NewKeyFromSeed(vectorDeviceSeed)
	sig := SignDeviceProof(private, "voyage", "dev-kubuntu-01", 1764356800000)
	if sig != wantDeviceProof {
		t.Fatalf("device proof = %s", sig)
	}
	pk := vectorDevicePK()
	if err := VerifyDeviceProof(pk, "voyage", "dev-kubuntu-01", 1764356800000, wantDeviceProof, vectorNow); err != nil {
		t.Fatal(err)
	}
	if err := VerifyDeviceProof(pk, "voyage", "dev-other", 1764356800000, wantDeviceProof, vectorNow); err == nil {
		t.Fatal("proof for another device must fail")
	}
	if err := VerifyDeviceProof(pk, "voyage", "dev-kubuntu-01", 1764356800000, wantDeviceProof, vectorNow.Add(301*time.Second)); err == nil {
		t.Fatal("stale proof must fail")
	}
	otherPK := ed25519.NewKeyFromSeed(make([]byte, 32)).Public().(ed25519.PublicKey)
	if err := VerifyDeviceProof(otherPK, "voyage", "dev-kubuntu-01", 1764356800000, wantDeviceProof, vectorNow); err == nil {
		t.Fatal("proof must be bound to the device key")
	}
	if _, err := ParsePublicKey(wantDevicePK); err != nil {
		t.Fatal(err)
	}
	if _, err := ParsePublicKey("AQID"); err == nil {
		t.Fatal("short public key must be rejected")
	}
}

// TestPrintVectors 打印测试向量（REMOTE_TICKET_PRINT_VECTORS=1 时），用来更新上面的期望值与文档。
func TestPrintVectors(t *testing.T) {
	if os.Getenv("REMOTE_TICKET_PRINT_VECTORS") == "" {
		t.Skip("REMOTE_TICKET_PRINT_VECTORS 未设置")
	}
	signer := vectorSigner(t)
	jwks, _ := json.Marshal(signer.JWKS())
	t.Logf("kid=%s", signer.KeyID())
	t.Logf("jwks=%s", jwks)
	t.Logf("devicePK=%s", base64.StdEncoding.EncodeToString(vectorDevicePK()))
	t.Logf("devicePKH=%s", PKHash(vectorDevicePK()))
	t.Logf("deviceTicket=%s", vectorDevice(t, signer))
	grant := vectorRelay(t, signer)
	t.Logf("relayGrant=%s", grant)
	t.Logf("connectTicket=%s", vectorConnect(t, signer, grant))
	secret := TURNSecret(vectorNodeKey)
	username := TURNUsername(vectorNow.Add(RelayTTL), vectorSID, 8000)
	password := TURNPassword(secret, username)
	t.Logf("nodeKey=%s", base64.RawURLEncoding.EncodeToString(vectorNodeKey))
	t.Logf("turnSecret=%s", hexString(secret))
	t.Logf("turnUsername=%s", username)
	t.Logf("turnPassword=%s", password)
	t.Logf("turnURL=%s", TURNURL("turn", username, password, "relay.example.com:3478", "udp"))
	body := []byte(vectorBody)
	t.Logf("bodyHash=%s", BodyHash(body))
	t.Logf("canonical=%q", CanonicalRequest("POST", vectorPath, 1764356800, vectorNonce, body))
	t.Logf("signature=%s", SignRequest(vectorNodeKey, "POST", vectorPath, 1764356800, vectorNonce, body))
	t.Logf("deviceProof=%s", SignDeviceProof(ed25519.NewKeyFromSeed(vectorDeviceSeed), "voyage", "dev-kubuntu-01", 1764356800000))
}

func hexString(b []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 0, len(b)*2)
	for _, c := range b {
		out = append(out, digits[c>>4], digits[c&0x0f])
	}
	return string(out)
}
