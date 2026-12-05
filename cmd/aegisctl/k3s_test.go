package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestK3sSecretEnvFillsReferencedDefaults(t *testing.T) {
	env, problems := ParseEnv("# 注释\nAEGIS_PG_USER=aegis\nAEGIS_PG_DSN_PARAMS=sslmode=require\nRISK_PROXY_CIDRS=10.0.0.0/8\n")
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	out := K3sSecretEnv(env)
	if !strings.Contains(out, "AEGIS_PG_DSN_PARAMS=sslmode=require\n") || strings.Count(out, "AEGIS_PG_DSN_PARAMS=") != 1 {
		t.Fatalf("已有的键不能被默认值覆盖或重复：\n%s", out)
	}
	for _, want := range []string{"AEGIS_REDIS_EXTRA_ARGS=\n", "RISK_STREAM_MAX_BYTES=3G\n", "TEMPORAL_DB_NAME=temporal\n", "LISTEN_TOGETHER_ALLOWED_ORIGINS=*\n"} {
		if !strings.Contains(out, want) {
			t.Fatalf("缺的键要补默认值 %q：\n%s", want, out)
		}
	}
	if strings.Count(out, "RISK_PROXY_CIDRS=") != 1 {
		t.Fatalf("RISK_PROXY_CIDRS 不应重复：\n%s", out)
	}
	// 业务连接账号没单独配：沿用属主
	if !strings.Contains(out, "AEGIS_PG_APP_USER=aegis\n") || !strings.Contains(out, "AEGIS_PG_APP_PASSWORD=\n") {
		t.Fatalf("业务连接账号应回退到属主：\n%s", out)
	}
}

func TestK3sSecretEnvKeepsAppRole(t *testing.T) {
	env, problems := ParseEnv("AEGIS_PG_USER=owner\nAEGIS_PG_PASSWORD=ownerpw\nAEGIS_PG_APP_USER=aegis_app\nAEGIS_PG_APP_PASSWORD=apppw\n")
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	out := K3sSecretEnv(env)
	if strings.Count(out, "AEGIS_PG_APP_USER=") != 1 || !strings.Contains(out, "AEGIS_PG_APP_USER=aegis_app\n") ||
		strings.Count(out, "AEGIS_PG_APP_PASSWORD=") != 1 || !strings.Contains(out, "AEGIS_PG_APP_PASSWORD=apppw\n") {
		t.Fatalf("配了业务角色就用它，不该被属主覆盖或重复：\n%s", out)
	}
}

func TestK3sReleaseRoundTrip(t *testing.T) {
	empty, err := ParseK3sRelease("")
	if err != nil || empty.Images == nil || empty.Replicas == nil {
		t.Fatalf("空内容应是可写的空值：%+v %v", empty, err)
	}
	v := K3sReleaseValues{Images: map[string]K3sImageTag{"server": {Tag: "sha-1"}}, Replicas: map[string]int{"api": 3}}
	back, err := ParseK3sRelease(v.String())
	if err != nil {
		t.Fatal(err)
	}
	if back.Images["server"].Tag != "sha-1" || back.Replicas["api"] != 3 {
		t.Fatalf("写回再读不一致：%+v", back)
	}
	if _, err := ParseK3sRelease("images: [oops"); err == nil {
		t.Fatal("非法 YAML 要报错")
	}
}

func TestK3sPlanTagsUpdatesAllChartKeys(t *testing.T) {
	rel := K3sReleaseValues{Images: map[string]K3sImageTag{"server": {Tag: "sha-old"}, "riskIngest": {Tag: "sha-ing"}, "console": {Tag: "sha-c"}}, Replicas: map[string]int{"api": 2}}
	risk, _ := ResolveImages([]string{"risk", "server"})
	next, lines := K3sPlanTags(rel, risk, "sha-new")
	if next.Images["risk"].Tag != "sha-new" || next.Images["riskIngest"].Tag != "sha-new" || next.Images["server"].Tag != "sha-new" {
		t.Fatalf("选中镜像的全部 chart 键都要换标签：%+v", next.Images)
	}
	if next.Images["console"].Tag != "sha-c" || next.Replicas["api"] != 2 {
		t.Fatalf("没选中的标签与副本数保持原样：%+v", next)
	}
	if rel.Images["server"].Tag != "sha-old" {
		t.Fatal("不能改动传入的旧值")
	}
	if len(lines) != 3 {
		t.Fatalf("应列出 3 处变化，得到 %v", lines)
	}
	_, unchanged := K3sPlanTags(next, risk, "sha-new")
	if len(unchanged) != 0 {
		t.Fatalf("标签没变时不应列出变化：%v", unchanged)
	}
}

func TestEveryImageHasChartKeys(t *testing.T) {
	for _, im := range Images {
		if len(im.ChartKeys) == 0 {
			t.Errorf("%s 没有 ChartKeys：k3s 发布时找不到它在 chart 里的位置", im.Name)
		}
	}
}

func TestTarDirKeepsRelativeSlashPaths(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "templates"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Chart.yaml"), []byte("name: aegis\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "templates", "app.yaml"), []byte("kind: Job\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	data, err := TarDir(root)
	if err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	got := map[string]string{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(tr)
		got[h.Name] = string(body)
	}
	if got["Chart.yaml"] != "name: aegis\n" || got["templates/app.yaml"] != "kind: Job\n" {
		t.Fatalf("打包内容不对：%v", got)
	}
	if _, ok := got["templates/"]; !ok {
		t.Fatalf("目录项要带上：%v", got)
	}
}
