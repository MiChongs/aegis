package postgres

import (
	"strings"
	"testing"

	ticketdomain "aegis/internal/domain/ticket"
)

func TestTicketIDKeyword(t *testing.T) {
	cases := []struct {
		in string
		id int64
		ok bool
	}{
		{"476", 476, true},
		{"#476", 476, true},
		{"#0", 0, false},
		{"-3", 0, false},
		{"TK20261129000476", 0, false},
		{"#闪退", 0, false},
		{"音乐 476", 0, false},
	}
	for _, c := range cases {
		id, ok := ticketIDKeyword(c.in)
		if id != c.id || ok != c.ok {
			t.Errorf("ticketIDKeyword(%q) = (%d, %v), want (%d, %v)", c.in, id, ok, c.id, c.ok)
		}
	}
}

func TestTicketKeywordMatchesIDAndText(t *testing.T) {
	var args []any
	clauses := ticketFilterClauses(ticketdomain.ListQuery{Keyword: "#476", IncludeClosed: true}, ticketdomain.Scope{All: true}, &args)
	joined := strings.Join(clauses, " AND ")
	if !strings.Contains(joined, "t.id = $") {
		t.Fatalf("编号关键词没有按 id 匹配：%s", joined)
	}
	foundID, foundLike := false, false
	for _, arg := range args {
		switch v := arg.(type) {
		case int64:
			foundID = foundID || v == 476
		case string:
			foundLike = foundLike || v == "%476%"
		}
	}
	if !foundID || !foundLike {
		t.Fatalf("参数里应有 id 476 与去掉 # 的模糊匹配：%v", args)
	}
	if order := ticketOrderBy(ticketdomain.ListQuery{Keyword: "476"}, 0); !strings.HasPrefix(order, "ORDER BY (t.id = 476) DESC, ") {
		t.Fatalf("编号完全相同的应排最前：%s", order)
	}
}
