package modelcatalog

import (
	"encoding/json"
	"testing"
)

func TestAICatalogCachePrices(t *testing.T) {
	primary, err := ParseModelsDev([]byte(`{"openai":{"id":"openai","models":{"m":{"id":"m","cost":{"input":1,"cache_read":0}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	router, _, err := ParseOpenRouter([]byte(`{"data":[{"id":"vendor/m","pricing":{"prompt":"0.000002","input_cache_read":"0","input_cache_write":"invalid"}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	lite, err := ParseLiteLLM([]byte(`{"deepseek/deepseek-chat":{"litellm_provider":"deepseek","mode":"chat","input_cost_per_token":2e-6,"cache_read_input_token_cost":0,"cache_creation_input_token_cost":2.5e-6}}`))
	if err != nil {
		t.Fatal(err)
	}
	entries := Merge(Inputs{ModelsDev: primary, OpenRouter: router, LiteLLM: lite})
	if len(entries) != 3 {
		t.Fatal(entries)
	}
	for _, entry := range entries {
		raw, err := json.Marshal(entry.Cost)
		if err != nil {
			t.Fatal(err)
		}
		var cost Cost
		if err := json.Unmarshal(raw, &cost); err != nil {
			t.Fatal(err)
		}
		if cost.CacheRead == nil || *cost.CacheRead != 0 {
			t.Fatalf("应保留零价 %s", raw)
		}
		if entry.Provider == "deepseek" {
			if cost.CacheWrite == nil || *cost.CacheWrite != 2.5 {
				t.Fatalf("写入价 %s", raw)
			}
		} else if cost.CacheWrite != nil {
			t.Fatalf("缺价时沿用输入价 %s", raw)
		}
	}
}
