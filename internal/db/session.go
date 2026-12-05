package db

import "strings"

// 会话污染：语句在连接上留下会话级状态，连接归还后会带给下一个借用者。
//
// 池化连接是轮流借给不同请求的。一条 `SET statement_timeout = 0`、一把会话级 advisory lock、一次 LISTEN、
// 一张临时表，都会跟着这条连接回到池里：下一个请求要么莫名其妙地没有超时保护，要么撞上别人没放的锁，
// 要么拿到一份被 DISCARD 清掉的预备语句缓存。事务内的 `SET LOCAL`、`pg_advisory_xact_lock` 随事务结束失效，不算。
//
// Monitor 在每条语句开始时调用 sessionStateChange；返回非空的连接归还时直接销毁，由池补一条干净的新连接。
// 判定只看语句开头的关键字和几个函数名，误判的代价是多建一次连接，漏判的代价是状态串到别的请求里，所以宁可多判。

// sessionStateChange 语句会留下的会话级状态（空串 = 不会）
func sessionStateChange(sql string) string {
	head := leadingKeyword(sql)
	switch head {
	case "set":
		rest := strings.TrimLeft(sql[keywordEnd(sql):], " \t\r\n")
		switch {
		case hasPrefixFold(rest, "local "), hasPrefixFold(rest, "local\t"), hasPrefixFold(rest, "transaction"),
			hasPrefixFold(rest, "constraints"):
			return ""
		}
		return "SET"
	case "discard":
		return "DISCARD"
	case "listen":
		return "LISTEN"
	case "prepare":
		return "PREPARE"
	case "deallocate":
		return "DEALLOCATE"
	case "load":
		return "LOAD"
	case "create":
		rest := strings.TrimLeft(sql[keywordEnd(sql):], " \t\r\n")
		if hasPrefixFold(rest, "temp") || hasPrefixFold(rest, "local temp") || hasPrefixFold(rest, "global temp") {
			return "CREATE TEMP"
		}
	case "declare":
		if containsFold(sql, "with hold") {
			return "DECLARE WITH HOLD"
		}
	}
	// 函数形式的会话状态：会话级 advisory lock（_xact_ 版本随事务释放）与 set_config(..., false)
	if strings.IndexByte(sql, '(') >= 0 {
		if containsFold(sql, "pg_advisory_lock") || containsFold(sql, "pg_try_advisory_lock") {
			return "advisory lock"
		}
		if containsFold(sql, "set_config") {
			return "set_config"
		}
	}
	return ""
}

// leadingKeyword 跳过开头的空白与注释，返回第一个关键字（小写）
func leadingKeyword(sql string) string {
	start := skipNoise(sql)
	end := start
	for end < len(sql) && isWordByte(sql[end]) {
		end++
	}
	return strings.ToLower(sql[start:end])
}

// keywordEnd 第一个关键字结束的位置
func keywordEnd(sql string) int {
	end := skipNoise(sql)
	for end < len(sql) && isWordByte(sql[end]) {
		end++
	}
	return end
}

// skipNoise 跳过空白、行注释与块注释
func skipNoise(sql string) int {
	i := 0
	for i < len(sql) {
		switch {
		case sql[i] == ' ' || sql[i] == '\t' || sql[i] == '\n' || sql[i] == '\r' || sql[i] == '(':
			i++
		case strings.HasPrefix(sql[i:], "--"):
			nl := strings.IndexByte(sql[i:], '\n')
			if nl < 0 {
				return len(sql)
			}
			i += nl + 1
		case strings.HasPrefix(sql[i:], "/*"):
			end := strings.Index(sql[i+2:], "*/")
			if end < 0 {
				return len(sql)
			}
			i += end + 4
		default:
			return i
		}
	}
	return i
}

func isWordByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b == '_'
}

func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

// containsFold 不分大小写的子串查找；needle 必须是小写 ASCII
func containsFold(s, needle string) bool {
	n := len(needle)
	if n == 0 {
		return true
	}
	first := needle[0]
	upper := first - 'a' + 'A'
	for i := 0; i+n <= len(s); i++ {
		if c := s[i]; c != first && c != upper {
			continue
		}
		if strings.EqualFold(s[i:i+n], needle) {
			return true
		}
	}
	return false
}
