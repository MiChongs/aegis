package remote

import (
	"crypto/rand"
	"math/big"
	"strings"
)

// 设备码：9 位数字，按应用唯一、终身不变，界面上写作「123 456 789」。首次登记时随机分配：
// 首位非 0，避开读起来容易混淆、也容易被当成「靓号」去碰的号——三连同号（豹子）、四位顺子、
// 同一个数字出现太多次、两位一组的反复（ABABAB）。换公钥不换设备码。

// RemoteIDLength 设备码位数。
const RemoteIDLength = 9

// NormalizeRemoteID 用户输入的设备码：去掉空格与连字符，必须是 9 位数字、首位非 0。
func NormalizeRemoteID(input string) (string, bool) {
	var b strings.Builder
	for _, r := range input {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == ' ':
		default:
			return "", false
		}
	}
	code := b.String()
	if len(code) != RemoteIDLength || code[0] == '0' {
		return "", false
	}
	return code, true
}

// FormatRemoteID 三位一组展示。
func FormatRemoteID(code string) string {
	if len(code) != RemoteIDLength {
		return code
	}
	return code[0:3] + " " + code[3:6] + " " + code[6:9]
}

// AcceptableRemoteID 随机出来的设备码能不能用。
func AcceptableRemoteID(code string) bool {
	if len(code) != RemoteIDLength || code[0] < '1' || code[0] > '9' {
		return false
	}
	var counts [10]int
	for i := 0; i < len(code); i++ {
		c := code[i]
		if c < '0' || c > '9' {
			return false
		}
		counts[c-'0']++
		if counts[c-'0'] > 3 {
			return false // 同一个数字至多出现 3 次
		}
		if i >= 2 && code[i] == code[i-1] && code[i] == code[i-2] {
			return false // 豹子：三连同号
		}
		if i >= 3 {
			d1, d2, d3 := int(code[i-2])-int(code[i-3]), int(code[i-1])-int(code[i-2]), int(code[i])-int(code[i-1])
			if (d1 == 1 && d2 == 1 && d3 == 1) || (d1 == -1 && d2 == -1 && d3 == -1) {
				return false // 四位顺子（升或降）
			}
		}
		if i >= 5 && code[i] == code[i-2] && code[i-2] == code[i-4] && code[i-1] == code[i-3] && code[i-3] == code[i-5] {
			return false // ABABAB
		}
	}
	return true
}

// GenerateRemoteID 随机一个能用的设备码（是否已被占用由调用方按唯一约束重试）。
func GenerateRemoteID() (string, error) {
	low := big.NewInt(100_000_000)
	span := big.NewInt(900_000_000)
	for {
		n, err := rand.Int(rand.Reader, span)
		if err != nil {
			return "", err
		}
		code := n.Add(n, low).String()
		if AcceptableRemoteID(code) {
			return code, nil
		}
	}
}
