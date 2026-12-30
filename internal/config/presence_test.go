package config

import (
	"testing"
	"time"

	"github.com/spf13/viper"
)

func TestPresenceConfigDefaultsAndBounds(t *testing.T) {
	cfg := loadPresenceConfig(viper.New())
	if !cfg.HTTPEnabled || cfg.HTTPWindow != 5*time.Minute || cfg.TouchInterval() != time.Minute {
		t.Fatalf("默认值不符：%+v", cfg)
	}
	for value, want := range map[string]time.Duration{"1s": time.Minute, "3h": 30 * time.Minute, "2m": 2 * time.Minute, "bad": 5 * time.Minute} {
		v := viper.New()
		v.Set("PRESENCE_HTTP_WINDOW", value)
		if got := loadPresenceConfig(v).HTTPWindow; got != want {
			t.Errorf("%s 应为 %s，得到 %s", value, want, got)
		}
	}
}
