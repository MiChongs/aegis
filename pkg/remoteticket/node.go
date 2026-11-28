package remoteticket

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ── 节点密钥与请求签名（protocol.md 第 5 节）──
//
// 节点密钥 nodeKey 是 32 字节随机数，以 base64url（无填充）交给部署方，只显示一次，Aegis 加密保存。
// 下面所有 HMAC 的密钥都是 **base64url 解码后的 32 个字节**，不是那串文本。
//
// 每个节点请求带四个头：
//
//	X-Remote-Node       节点编号，如 rly-hk-1
//	X-Remote-Timestamp  秒；与服务端相差超过 300 秒拒绝
//	X-Remote-Nonce      16 字节随机 hex；300 秒内不得重复
//	X-Remote-Signature  base64url(HMAC-SHA256(nodeKey, METHOD + "\n" + PATH + "\n" + TIMESTAMP + "\n" + NONCE + "\n" + hex(SHA-256(body))))

const (
	// NodeKeySize 节点密钥字节数。
	NodeKeySize = 32
	// NodeClockWindow 节点请求时间戳与服务端允许相差多少；nonce 也在这段时间里不得重复。
	NodeClockWindow = 300 * time.Second

	// HeaderNode / HeaderTimestamp / HeaderNonce / HeaderSignature 节点请求头。
	HeaderNode      = "X-Remote-Node"
	HeaderTimestamp = "X-Remote-Timestamp"
	HeaderNonce     = "X-Remote-Nonce"
	HeaderSignature = "X-Remote-Signature"

	// turnSecretLabel TURN 密钥的派生标签。
	turnSecretLabel = "voyage-turn-v1"
)

// GenerateNodeKey 新的节点密钥：原始字节与交给部署方的 base64url 文本。
func GenerateNodeKey() ([]byte, string, error) {
	raw := make([]byte, NodeKeySize)
	if _, err := rand.Read(raw); err != nil {
		return nil, "", err
	}
	return raw, base64.RawURLEncoding.EncodeToString(raw), nil
}

// ParseNodeKey 解析节点密钥文本（base64url 或标准 base64，有无填充均可），必须正好 32 字节。
func ParseNodeKey(text string) ([]byte, error) {
	raw, err := DecodeBase64(text)
	if err != nil {
		return nil, fmt.Errorf("node key is not base64: %w", err)
	}
	if len(raw) != NodeKeySize {
		return nil, fmt.Errorf("node key must be %d bytes, got %d", NodeKeySize, len(raw))
	}
	return raw, nil
}

// BodyHash hex(SHA-256(body))。
func BodyHash(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// CanonicalRequest 待签名的字符串。method 转大写；path 是请求路径（不含查询串）。
func CanonicalRequest(method, path string, timestamp int64, nonce string, body []byte) string {
	return strings.ToUpper(method) + "\n" + path + "\n" + strconv.FormatInt(timestamp, 10) + "\n" + nonce + "\n" + BodyHash(body)
}

// SignRequest 节点请求签名：base64url(HMAC-SHA256(nodeKey, canonical))，无填充。
func SignRequest(nodeKey []byte, method, path string, timestamp int64, nonce string, body []byte) string {
	mac := hmac.New(sha256.New, nodeKey)
	mac.Write([]byte(CanonicalRequest(method, path, timestamp, nonce, body)))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// VerifyRequest 常数时间比较签名；签名有无填充均可。
func VerifyRequest(nodeKey []byte, method, path string, timestamp int64, nonce string, body []byte, signature string) bool {
	got, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(strings.TrimSpace(signature), "="))
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, nodeKey)
	mac.Write([]byte(CanonicalRequest(method, path, timestamp, nonce, body)))
	return hmac.Equal(got, mac.Sum(nil))
}

// ValidNonce nonce 必须是 16 字节随机数的 hex（32 个十六进制字符）。
func ValidNonce(nonce string) bool {
	if len(nonce) != 32 {
		return false
	}
	_, err := hex.DecodeString(nonce)
	return err == nil
}

// TimestampFresh 节点时间戳是否在窗口内。
func TimestampFresh(timestamp int64, now time.Time) bool {
	diff := now.Unix() - timestamp
	if diff < 0 {
		diff = -diff
	}
	return diff <= int64(NodeClockWindow/time.Second)
}

// ── TURN 临时凭据（protocol.md 3.4，与 coturn 的 REST 约定相同）──

// TURNSecret 节点的 TURN 密钥：HMAC-SHA256(nodeKey, "voyage-turn-v1")，Aegis 与节点各自算出。
func TURNSecret(nodeKey []byte) []byte {
	mac := hmac.New(sha256.New, nodeKey)
	mac.Write([]byte(turnSecretLabel))
	return mac.Sum(nil)
}

// TURNUsername "<exp 秒>:<sid>:<kbps>"。sid 不能含冒号（会话号是 UUID，没有冒号）；含冒号时报错。
func TURNUsername(expires time.Time, sid string, kbps int64) string {
	if strings.Contains(sid, ":") {
		panic("remoteticket: TURN username sid must not contain ':'")
	}
	return strconv.FormatInt(expires.Unix(), 10) + ":" + sid + ":" + strconv.FormatInt(kbps, 10)
}

// TURNPassword base64(HMAC-SHA1(turnSecret, username))，标准 base64（带填充）。
func TURNPassword(turnSecret []byte, username string) string {
	mac := hmac.New(sha1.New, turnSecret)
	mac.Write([]byte(username))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// TURNLongTermKey RFC 5389 长期凭据的消息完整性密钥：hex(MD5(username ":" realm ":" password))。
// 这是中继节点 TURN 服务端内部用的，Aegis 不需要；放在这里只为测试向量逐字对照。
func TURNLongTermKey(username, realm, password string) string {
	sum := md5.Sum([]byte(username + ":" + realm + ":" + password))
	return hex.EncodeToString(sum[:])
}

// TURNURL 下发给引擎 ICE 配置的地址：scheme://<username>:<password>@<host:port>?transport=<udp|tcp>，
// 用户名与密码按 URL 用户信息的规则编码（用户名里的冒号写成 %3A，密码里的 / 写成 %2F）。
func TURNURL(scheme, username, password, hostport, transport string) string {
	u := url.URL{Scheme: scheme, User: url.UserPassword(username, password), Host: hostport}
	if transport != "" {
		u.RawQuery = "transport=" + transport
	}
	return u.String()
}

// ── 设备持钥证明（protocol.md 4.1 proof）──
//
// 设备号会出现在连接票据里（tdev / cdev），对端看得到，所以单凭设备号不能证明「请求来自这台设备」。
// 改绑主人这类动作要求设备用自己的 Ed25519 私钥对下面这串签名：
//
//	"voyage-remote-device-v1\n" + appKey + "\n" + deviceId + "\n" + 标准 base64(pk)（带填充）+ "\n" + ts（毫秒）
//
// ts 与服务端相差不超过 300 秒。

const deviceProofLabel = "voyage-remote-device-v1"

// ErrProofInvalid 持钥证明不对或过期。
var ErrProofInvalid = errors.New("device proof is invalid or stale")

// DeviceProofMessage 设备持钥证明的待签名串。
func DeviceProofMessage(appKey, deviceID string, pk ed25519.PublicKey, tsMillis int64) []byte {
	return []byte(deviceProofLabel + "\n" + appKey + "\n" + deviceID + "\n" + base64.StdEncoding.EncodeToString(pk) +
		"\n" + strconv.FormatInt(tsMillis, 10))
}

// SignDeviceProof 设备侧签名（测试与参考实现用；正式由引擎签）。
func SignDeviceProof(private ed25519.PrivateKey, appKey, deviceID string, tsMillis int64) string {
	pk := private.Public().(ed25519.PublicKey)
	return base64.StdEncoding.EncodeToString(ed25519.Sign(private, DeviceProofMessage(appKey, deviceID, pk, tsMillis)))
}

// VerifyDeviceProof 校验设备持钥证明：签名对、ts 在窗口内。
func VerifyDeviceProof(pk ed25519.PublicKey, appKey, deviceID string, tsMillis int64, signature string, now time.Time) error {
	diff := now.UnixMilli() - tsMillis
	if diff < 0 {
		diff = -diff
	}
	if tsMillis <= 0 || diff > NodeClockWindow.Milliseconds() {
		return ErrProofInvalid
	}
	sig, err := DecodeBase64(signature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return ErrProofInvalid
	}
	if !ed25519.Verify(pk, DeviceProofMessage(appKey, deviceID, pk, tsMillis), sig) {
		return ErrProofInvalid
	}
	return nil
}

// ConstantTimeEqual 常数时间比较两段文本（节点编号、摘要之类）。
func ConstantTimeEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
