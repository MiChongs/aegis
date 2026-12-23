package admin

import (
	"slices"
	"testing"

	"aegis/services/risk/internal/graph"
	"aegis/services/risk/internal/lists"
)

func TestScopeGraph(t *testing.T) {
	node := func(id string) graph.Node { return graph.Node{ID: id} }
	link := func(a, b string) graph.Link { return graph.Link{Source: a, Target: b} }
	g := &graph.Subgraph{Center: "u:1:10", Nodes: []graph.Node{node("u:1:10"), node("d:shared"), node("u:2:20"), node("ph:other"), node("u:1:11"), node("a:2:bob")},
		Links: []graph.Link{link("u:1:10", "d:shared"), link("u:2:20", "d:shared"), link("u:2:20", "ph:other"), link("u:1:11", "d:shared"), link("d:shared", "a:2:bob")}}
	out := scopeGraph(g, 1)
	var ids []string
	for _, n := range out.Nodes {
		ids = append(ids, n.ID)
	}
	if want := []string{"u:1:10", "d:shared", "u:1:11"}; !slices.Equal(ids, want) {
		t.Fatalf("节点 %v，应为 %v（别的应用的账号与只经它们连过来的对象都要去掉）", ids, want)
	}
	if len(out.Links) != 2 {
		t.Fatalf("连线 %v", out.Links)
	}
	if len(g.Nodes) != 6 {
		t.Fatal("不能改动原图")
	}
	if scopeGraph(g, 2) != nil {
		t.Fatal("中心是别的应用的账号时不返回")
	}
	if scopeGraph(&graph.Subgraph{Center: "d:x", Nodes: []graph.Node{node("d:x"), node("u:2:20")}, Links: []graph.Link{link("u:2:20", "d:x")}}, 1) != nil {
		t.Fatal("本应用没人用过的设备不返回")
	}
}

func TestDisposeLimitedToApp(t *testing.T) {
	in := disposeInput{AppID: 9, Level: "platform"}
	in.limitTo(0)
	if in.AppID != 9 || in.scoped {
		t.Fatal("平台作用域不改")
	}
	in.limitTo(3)
	if in.AppID != 3 || !in.scoped {
		t.Fatalf("应用作用域没有生效：%+v", in)
	}
}

func TestOwnEntries(t *testing.T) {
	got := ownEntries([]lists.Entry{{AppID: 0}, {AppID: 1}, {AppID: 2}}, 1)
	if len(got) != 2 {
		t.Fatalf("应留下全平台与本应用的：%v", got)
	}
}
