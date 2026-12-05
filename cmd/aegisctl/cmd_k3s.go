package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/goccy/go-yaml"
)

// cmd_k3s.go：部署平台为 k3s 时的各命令（config.json 里 "platform": "k3s"，docs/k3s-deploy.md）。
//
// 节点上的约定：
//   /etc/aegis/cluster.env   唯一的配置真源（机密），同步成命名空间 aegis 里的 Secret aegis-env
//   /etc/aegis/values.yaml   运维维护的 Helm 值：域名、开关、内存上限（aegisctl 不改它）
//   /etc/aegis/release.yaml  aegisctl 维护的 Helm 值：镜像标签、副本数
//   /etc/aegis/chart         发布时从本机仓库 deploy/k3s/chart 上传
// 发布就是 helm upgrade --install --wait：数据库迁移是 chart 里的 pre-upgrade 钩子，失败则整次发布中止。

const (
	platformSwarm   = "swarm"
	platformK3s     = "k3s"
	k3sNamespace    = "aegis"
	k3sRelease      = "aegis"
	k3sChartDir     = "/etc/aegis/chart"
	k3sValuesFile   = "/etc/aegis/values.yaml"
	k3sReleaseFile  = "/etc/aegis/release.yaml"
	k3sEnvStaging   = "/etc/aegis/.aegis-env"
	k3sChartRelPath = "deploy/k3s/chart"
	k3sSetupRelPath = "deploy/k3s/node-setup.sh"
)

func (a *App) k3s() bool { return a.cfg.Platform == platformK3s }

// k3sEnvDefaults chart 里用 $(变量) 引用、cluster.env 可以不写的键：缺了就补上默认值。
// Kubernetes 遇到没定义的 $(变量) 会把字面量原样留下，连接串就错了，所以这些键必须存在。
var k3sEnvDefaults = []struct{ Key, Value string }{
	{"AEGIS_PG_DSN_PARAMS", "sslmode=disable"},
	{"AEGIS_REDIS_EXTRA_ARGS", ""},
	{"RISK_STREAM_MAX_BYTES", "3G"},
	{"RISK_PROXY_CIDRS", ""},
	{"TEMPORAL_DB_NAME", "temporal"},
	{"TEMPORAL_VISIBILITY_DB_NAME", "temporal_visibility"},
	{"TEMPORAL_UI_CORS_ORIGINS", ""},
	{"LISTEN_TOGETHER_ALLOWED_ORIGINS", "*"},
}

// k3sEnvFallbacks 缺了就取另一个键的值。业务连接的账号（chart 的 POSTGRES_DSN）没单独配时沿用库的属主，
// 配了最小权限角色 aegis_app 后（docs/database.md「连接角色」）属主只给迁移与命令行任务用（POSTGRES_MAINTENANCE_DSN）
var k3sEnvFallbacks = []struct{ Key, From string }{
	{"AEGIS_PG_APP_USER", "AEGIS_PG_USER"},
	{"AEGIS_PG_APP_PASSWORD", "AEGIS_PG_PASSWORD"},
}

// K3sSecretEnv 同步进 Secret 的内容：cluster.env 原文，再补上缺的默认键与回退键。
func K3sSecretEnv(env *EnvFile) string {
	var b strings.Builder
	b.WriteString(env.String())
	if !strings.HasSuffix(b.String(), "\n") {
		b.WriteByte('\n')
	}
	m := env.Map()
	for _, d := range k3sEnvDefaults {
		if _, ok := m[d.Key]; !ok {
			fmt.Fprintf(&b, "%s=%s\n", d.Key, d.Value)
		}
	}
	for _, f := range k3sEnvFallbacks {
		if _, ok := m[f.Key]; !ok {
			fmt.Fprintf(&b, "%s=%s\n", f.Key, m[f.From])
		}
	}
	return b.String()
}

// K3sReleaseValues aegisctl 维护的那份 Helm 值
type K3sReleaseValues struct {
	Images   map[string]K3sImageTag `yaml:"images,omitempty"`
	Replicas map[string]int         `yaml:"replicas,omitempty"`
}

// K3sImageTag 只写标签，仓库名用 chart 的默认值
type K3sImageTag struct {
	Tag string `yaml:"tag"`
}

// ParseK3sRelease 读 release.yaml；空内容是空值
func ParseK3sRelease(text string) (K3sReleaseValues, error) {
	var v K3sReleaseValues
	if strings.TrimSpace(text) != "" {
		if err := yaml.Unmarshal([]byte(text), &v); err != nil {
			return v, fmt.Errorf("%s 不是合法的 YAML：%w", k3sReleaseFile, err)
		}
	}
	if v.Images == nil {
		v.Images = map[string]K3sImageTag{}
	}
	if v.Replicas == nil {
		v.Replicas = map[string]int{}
	}
	return v, nil
}

// String 写回 release.yaml 的内容
func (v K3sReleaseValues) String() string {
	data, _ := yaml.Marshal(v)
	return "# 由 aegisctl 维护（镜像标签、副本数），手工改动会被下次发布覆盖。域名与开关在 values.yaml\n" + string(data)
}

// k3sReplicaKeys 可以 scale 的服务 → chart 的 replicas 键
var k3sReplicaKeys = map[string]string{
	"aegis-api": "api", "aegis-worker": "worker", "aegis-console": "console", "listen-together": "listenTogether",
}

// ─────────────────────────── 上传 ───────────────────────────

// TarDir 把本机目录打成 tar.gz（路径用 /，文件 644、目录 755）
func TarDir(root string) ([]byte, error) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil || rel == "." {
			return err
		}
		name := filepath.ToSlash(rel)
		if d.IsDir() {
			return tw.WriteHeader(&tar.Header{Name: name + "/", Mode: 0o755, Typeflag: tar.TypeDir})
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(data))}); err != nil {
			return err
		}
		_, err = tw.Write(data)
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// upload 把 data 经 ssh 标准输入交给远端命令 cmd（cmd 里不能有机密：它出现在远端进程参数里）
func (a *App) upload(ctx context.Context, data io.Reader, cmd string) error {
	var errb bytes.Buffer
	if err := a.ex.Run(ctx, Remote{Host: a.manager(), Script: cmd, Stdin: data, Stdout: io.Discard, Stderr: &errb}); err != nil {
		return &RemoteError{Host: a.manager(), Err: err, Stderr: errb.String()}
	}
	return nil
}

// uploadChart 本机仓库的 chart 整个替换到节点上
func (a *App) uploadChart(ctx context.Context) error {
	repo, err := a.repo()
	if err != nil {
		return err
	}
	data, err := TarDir(filepath.Join(repo, filepath.FromSlash(k3sChartRelPath)))
	if err != nil {
		return fmt.Errorf("打包 %s：%w", k3sChartRelPath, err)
	}
	return a.upload(ctx, bytes.NewReader(data),
		fmt.Sprintf("set -e; tmp=$(mktemp -d); tar -xzf - -C \"$tmp\"; rm -rf %[1]s; install -d -m 755 %[2]s; mv \"$tmp\" %[1]s; chmod 755 %[1]s", k3sChartDir, path.Dir(k3sChartDir)))
}

// uploadSource 构建用的源码：本机 git archive 指定提交，经 ssh 解到节点的 /srv/aegis/src（不在节点上连 GitHub）
func (a *App) uploadSource(ctx context.Context, ref string) (string, error) {
	repo, err := a.repo()
	if err != nil {
		return "", err
	}
	git := func(args ...string) *exec.Cmd {
		return exec.Command("git", append([]string{"-c", "safe.directory=*", "-C", repo}, args...)...)
	}
	out, err := git("rev-parse", "--verify", ref+"^{commit}").Output()
	if err != nil {
		return "", fmt.Errorf("本机仓库里找不到提交 %q：%w", ref, err)
	}
	sha := strings.TrimSpace(string(out))
	// 先打成本机临时文件再上传：边打包边经 ssh 推送时，Windows 上管道两头互相等待会卡住不动
	tmp, err := os.CreateTemp("", "aegisctl-src-*.tar.gz")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	var gitErr bytes.Buffer
	archive := git("archive", "--format=tar.gz", sha)
	archive.Stdout, archive.Stderr = tmp, &gitErr
	if err := archive.Run(); err != nil {
		return "", fmt.Errorf("git archive 失败：%w %s", err, gitErr.String())
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	if err := a.upload(ctx, tmp, fmt.Sprintf(
		"set -e; rm -rf %[1]s.new; install -d -m 755 %[1]s.new; tar -xzf - -C %[1]s.new; rm -rf %[1]s; mv %[1]s.new %[1]s", remoteSrcDir)); err != nil {
		return "", err
	}
	return sha, nil
}

// ─────────────────────────── 发布 ───────────────────────────

// k3sReadRelease 读节点上的 release.yaml（没有时是空值）
func (a *App) k3sReadRelease(ctx context.Context) (K3sReleaseValues, error) {
	out, err := a.capture(ctx, fmt.Sprintf("cat %s 2>/dev/null || true", k3sReleaseFile))
	if err != nil {
		return K3sReleaseValues{}, err
	}
	return ParseK3sRelease(out)
}

// k3sSyncSecret cluster.env → Secret aegis-env，返回内容的 sha256（滚动重启用）
func (a *App) k3sSyncSecret(ctx context.Context, env *EnvFile) (string, error) {
	content := K3sSecretEnv(env)
	sum := sha256.Sum256([]byte(content))
	script := WriteFileScript(k3sEnvStaging, []byte(content), "600")
	script += fmt.Sprintf("kubectl -n %[1]s create secret generic aegis-env --from-env-file=%[2]s --dry-run=client -o yaml | kubectl apply -f - >/dev/null\nrm -f %[2]s\n", k3sNamespace, k3sEnvStaging)
	// 另两份应用的机密（文件存在才同步）
	for _, extra := range []struct{ file, secret string }{{"/etc/aegis/website.env", "website-env"}, {"/etc/aegis/devplatform.env", "devplatform-env"}} {
		script += fmt.Sprintf("if [ -f %[1]s ]; then kubectl -n %[2]s create secret generic %[3]s --from-env-file=%[1]s --dry-run=client -o yaml | kubectl apply -f - >/dev/null; fi\n", extra.file, k3sNamespace, extra.secret)
	}
	if _, err := a.capture(ctx, script); err != nil {
		return "", fmt.Errorf("同步 Secret 失败（cluster.env 里有 kubectl 不认的行？）：%w", err)
	}
	return hex.EncodeToString(sum[:8]), nil
}

// k3sHelmUpgrade 上传 chart、同步 Secret、写 release.yaml，然后 helm upgrade --install --wait
func (a *App) k3sHelmUpgrade(ctx context.Context, env *EnvFile, rel K3sReleaseValues, timeout time.Duration) error {
	a.step("上传 chart")
	if err := a.uploadChart(ctx); err != nil {
		return err
	}
	a.step("同步 cluster.env → Secret aegis-env")
	checksum, err := a.k3sSyncSecret(ctx, env)
	if err != nil {
		return err
	}
	if _, err := a.capture(ctx, WriteFileScript(k3sReleaseFile, []byte(rel.String()), "600")); err != nil {
		return err
	}
	a.step("helm upgrade（先跑数据库迁移，成功后滚动更新；最长 %s）", timeout)
	cmd := ShellJoin("helm", "upgrade", "--install", k3sRelease, k3sChartDir, "-n", k3sNamespace,
		"-f", k3sValuesFile, "-f", k3sReleaseFile, "--set", "envChecksum="+checksum,
		"--wait", "--wait-for-jobs", "--timeout", timeout.String(), "--history-max", "30")
	script := fmt.Sprintf("touch %s\n%s\n", k3sValuesFile, cmd)
	if err := a.ex.Run(ctx, Remote{Host: a.manager(), Script: script, Stdout: a.out, Stderr: a.out}); err != nil {
		a.warnf("没有就绪的 Pod：")
		_ = a.ex.Run(ctx, Remote{Host: a.manager(), Script: fmt.Sprintf("kubectl -n %s get pods --no-headers | grep -vE 'Running|Completed' || true", k3sNamespace), Stdout: a.out, Stderr: a.out})
		return fmt.Errorf("发布失败：%w（看日志 aegisctl logs <服务>；回到上一版 aegisctl rollback）", err)
	}
	return nil
}

// K3sPlanTags 这次发布要改的标签：每个选中镜像的全部 chart 键改成 tag。返回新值与「键：旧 → 新」的说明
func K3sPlanTags(rel K3sReleaseValues, images []ImageSpec, tag string) (K3sReleaseValues, []string) {
	next := K3sReleaseValues{Images: map[string]K3sImageTag{}, Replicas: map[string]int{}}
	for k, v := range rel.Images {
		next.Images[k] = v
	}
	for k, v := range rel.Replicas {
		next.Replicas[k] = v
	}
	var lines []string
	for _, im := range images {
		for _, key := range im.ChartKeys {
			old := rel.Images[key].Tag
			next.Images[key] = K3sImageTag{Tag: tag}
			if old != tag {
				lines = append(lines, fmt.Sprintf("%-16s %s → %s", key, firstNonEmpty(old, "（无）"), tag))
			}
		}
	}
	sort.Strings(lines)
	return next, lines
}

func (a *App) k3sDeploy(ctx context.Context, args []string) error {
	fs := newFlagSet("deploy")
	tag := fs.String("tag", "", "镜像标签（默认本机 HEAD 的 sha-<7 位>）")
	only := fs.String("images", "", "只发布这些镜像（逗号分隔：server、console、lt、risk、cep、music、deep）；默认私有仓库里有这个标签的全部镜像")
	timeout := fs.Duration("timeout", 15*time.Minute, "等待就绪的最长时间")
	dryRun := fs.Bool("dry-run", false, "只显示计划")
	forceUnlock := fs.Bool("force-unlock", false, "上一次发布异常退出、锁没释放时用")
	if _, err := parseFlags(fs, args); err != nil {
		return err
	}
	if *tag == "" {
		repo, err := a.repo()
		if err != nil {
			return err
		}
		head, err := localGitHead(repo)
		if err != nil {
			return err
		}
		*tag = TagForCommit(head)
	}
	if !tagPattern.MatchString(*tag) {
		return usagef("标签不合法：%q", *tag)
	}
	envFile, _, err := a.remoteEnv(ctx)
	if err != nil {
		return err
	}
	registry := strings.TrimSuffix(envFile.Map()["AEGIS_REGISTRY"], "/")
	if registry == "" {
		return fmt.Errorf("cluster.env 里没有 AEGIS_REGISTRY")
	}
	candidates, err := ResolveImages(splitList(*only))
	if err != nil {
		return err
	}
	exists, err := a.checkImages(ctx, registry, *tag, candidates)
	if err != nil {
		return err
	}
	var selected []ImageSpec
	for _, im := range candidates {
		switch {
		case exists[im.Name]:
			selected = append(selected, im)
		case *only != "":
			return fmt.Errorf("私有仓库里没有 %s/%s:%s（先 aegisctl build %s）", registry, im.Name, *tag, im.Alias[0])
		}
	}
	if len(selected) == 0 {
		return fmt.Errorf("私有仓库里没有任何镜像带标签 %s（先 aegisctl build）", *tag)
	}
	rel, err := a.k3sReadRelease(ctx)
	if err != nil {
		return err
	}
	next, changes := K3sPlanTags(rel, selected, *tag)
	a.step("发布计划（标签 %s）", *tag)
	if len(changes) == 0 {
		a.infof("  镜像标签没有变化（仍会同步 Secret 并重跑迁移钩子）")
	}
	for _, l := range changes {
		a.infof("  %s", l)
	}
	if *dryRun {
		a.infof("（--dry-run：未做任何改动）")
		return nil
	}
	if err := a.lock(ctx, *forceUnlock); err != nil {
		return err
	}
	defer a.unlock(ctx)
	started := a.now()
	tags := map[string]string{}
	for k, v := range next.Images {
		tags[k] = v.Tag
	}
	err = a.k3sHelmUpgrade(ctx, envFile, next, *timeout)
	entry := HistoryEntry{Action: "deploy", Tag: *tag, Tags: tags, Result: "ok", Duration: a.now().Sub(started).Round(time.Second).String()}
	if err != nil {
		entry.Result, entry.Message = "failed", err.Error()
		a.appendHistory(ctx, entry)
		return err
	}
	a.appendHistory(ctx, entry)
	a.infof("%s 用时 %s", a.pal.Green("发布完成。"), entry.Duration)
	return nil
}

// k3sMigrate 只重跑一遍发布（标签不变）：迁移钩子会用当前镜像再执行一次
func (a *App) k3sMigrate(ctx context.Context, args []string) error {
	fs := newFlagSet("migrate")
	timeout := fs.Duration("timeout", 15*time.Minute, "等待就绪的最长时间")
	if _, err := parseFlags(fs, args); err != nil {
		return err
	}
	envFile, _, err := a.remoteEnv(ctx)
	if err != nil {
		return err
	}
	rel, err := a.k3sReadRelease(ctx)
	if err != nil {
		return err
	}
	if err := a.lock(ctx, false); err != nil {
		return err
	}
	defer a.unlock(ctx)
	return a.k3sHelmUpgrade(ctx, envFile, rel, *timeout)
}

func (a *App) k3sScale(ctx context.Context, args []string) error {
	fs := newFlagSet("scale")
	timeout := fs.Duration("timeout", 10*time.Minute, "等待就绪的最长时间")
	pos, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	want, err := ParseScale(pos)
	if err != nil {
		return err
	}
	envFile, _, err := a.remoteEnv(ctx)
	if err != nil {
		return err
	}
	rel, err := a.k3sReadRelease(ctx)
	if err != nil {
		return err
	}
	for svc, n := range want {
		key, ok := k3sReplicaKeys[svc]
		if !ok {
			return usagef("%s 不能扩缩（可以：aegis-api、aegis-worker、aegis-console、listen-together）", svc)
		}
		if (svc == "aegis-api" || svc == "aegis-worker") && n < 2 {
			return usagef("%s 至少 2 个副本：滚动更新时一个一个先停后起", svc)
		}
		rel.Replicas[key] = n
	}
	if err := a.lock(ctx, false); err != nil {
		return err
	}
	defer a.unlock(ctx)
	return a.k3sHelmUpgrade(ctx, envFile, rel, *timeout)
}

func (a *App) k3sRollback(ctx context.Context, args []string) error {
	fs := newFlagSet("rollback")
	timeout := fs.Duration("timeout", 15*time.Minute, "等待就绪的最长时间")
	pos, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	cmd := []string{"helm", "rollback", k3sRelease}
	if len(pos) > 0 {
		if _, err := strconv.Atoi(pos[0]); err != nil {
			return usagef("k3s 上 rollback 的参数是 Helm 修订号（aegisctl history 查看），不填回到上一版")
		}
		cmd = append(cmd, pos[0])
	}
	cmd = append(cmd, "-n", k3sNamespace, "--wait", "--timeout", timeout.String())
	if err := a.lock(ctx, false); err != nil {
		return err
	}
	defer a.unlock(ctx)
	if err := a.ex.Run(ctx, Remote{Host: a.manager(), Script: ShellJoin(cmd...), Stdout: a.out, Stderr: a.out}); err != nil {
		return err
	}
	// 回滚只回到旧修订的清单与值，release.yaml 要跟着改回去，否则下次发布又带上新标签
	return a.k3sSyncReleaseFromHelm(ctx)
}

// k3sSyncReleaseFromHelm 回滚后把 release.yaml 改成当前修订实际用的标签与副本数
func (a *App) k3sSyncReleaseFromHelm(ctx context.Context) error {
	out, err := a.capture(ctx, fmt.Sprintf("helm get values %s -n %s -o yaml", k3sRelease, k3sNamespace))
	if err != nil {
		return err
	}
	var all struct {
		Images   map[string]struct{ Tag string } `yaml:"images"`
		Replicas map[string]int                  `yaml:"replicas"`
	}
	if err := yaml.Unmarshal([]byte(out), &all); err != nil {
		return fmt.Errorf("读不懂 helm get values 的输出：%w", err)
	}
	rel := K3sReleaseValues{Images: map[string]K3sImageTag{}, Replicas: all.Replicas}
	for k, v := range all.Images {
		if v.Tag != "" {
			rel.Images[k] = K3sImageTag{Tag: v.Tag}
		}
	}
	_, err = a.capture(ctx, WriteFileScript(k3sReleaseFile, []byte(rel.String()), "600"))
	if err == nil {
		a.infof("%s release.yaml 已改成当前修订的标签", a.pal.Green("已回滚。"))
	}
	return err
}

// ─────────────────────────── 查看与运维 ───────────────────────────

func (a *App) k3sRun(ctx context.Context, script string, tty bool) error {
	return a.ex.Run(ctx, Remote{Host: a.manager(), Script: script, Stdout: a.out, Stderr: a.errOut, TTY: tty, Stdin: nilIfTTY(tty)})
}

func (a *App) k3sHistory(ctx context.Context, _ []string) error {
	return a.k3sRun(ctx, ShellJoin("helm", "history", k3sRelease, "-n", k3sNamespace, "--max", "30"), false)
}

func (a *App) k3sStatus(ctx context.Context, args []string) error {
	fs := newFlagSet("status")
	watch := fs.Bool("watch", false, "持续刷新")
	interval := fs.Duration("interval", 5*time.Second, "刷新间隔")
	if _, err := parseFlags(fs, args); err != nil {
		return err
	}
	script := fmt.Sprintf(`helm status %[1]s -n %[2]s --show-resources=false 2>/dev/null | sed -n '1,6p'
echo
kubectl -n %[2]s get deploy,statefulset -o custom-columns='名称:.metadata.name,就绪:.status.readyReplicas,期望:.spec.replicas,镜像:.spec.template.spec.containers[0].image'
echo
bad=$(kubectl -n %[2]s get pods --no-headers | grep -vE ' (Running|Completed) ' || true)
if [ -n "$bad" ]; then echo "没有就绪的 Pod："; echo "$bad"; else echo "全部 Pod 运行中"; fi
`, k3sRelease, k3sNamespace)
	for {
		if err := a.k3sRun(ctx, script, false); err != nil {
			return err
		}
		if !*watch {
			return nil
		}
		if err := sleepCtx(ctx, *interval); err != nil {
			return nil
		}
		fmt.Fprintln(a.out, strings.Repeat("─", 60))
	}
}

func (a *App) k3sLogs(ctx context.Context, args []string) error {
	fs := newFlagSet("logs")
	follow := fs.Bool("f", false, "持续跟随")
	since := fs.String("since", "10m", "从多久以前开始")
	tail := fs.Int("tail", 200, "每个 Pod 最多多少行")
	pos, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usagef("用法：aegisctl logs <服务> [-f] [--since 10m] [--tail 200]")
	}
	cmd := []string{"kubectl", "-n", k3sNamespace, "logs", "-l", "app.kubernetes.io/name=" + pos[0],
		"--all-containers", "--prefix", "--max-log-requests", "20", "--since", *since, "--tail", strconv.Itoa(*tail)}
	if *follow {
		cmd = append(cmd, "-f")
	}
	return a.k3sRun(ctx, ShellJoin(cmd...), *follow)
}

func (a *App) k3sExec(ctx context.Context, args []string) error {
	pos, err := parseFlags(newFlagSet("exec"), args)
	if err != nil {
		return err
	}
	if len(pos) < 3 || pos[1] != "--" {
		return usagef("用法：aegisctl exec <服务> -- <命令 ...>")
	}
	pod, err := a.capture(ctx, fmt.Sprintf("kubectl -n %s get pods -l %s --field-selector=status.phase=Running -o jsonpath='{.items[0].metadata.name}'",
		k3sNamespace, ShellQuote("app.kubernetes.io/name="+pos[0])))
	if err != nil {
		return err
	}
	if strings.TrimSpace(pod) == "" {
		return fmt.Errorf("%s 没有运行中的 Pod", pos[0])
	}
	cmd := append([]string{"kubectl", "-n", k3sNamespace, "exec", "-it", strings.TrimSpace(pod), "--"}, pos[2:]...)
	return a.k3sRun(ctx, ShellJoin(cmd...), true)
}

func (a *App) k3sDown(ctx context.Context, args []string) error {
	fs := newFlagSet("down")
	yes := fs.Bool("yes", false, "不再确认")
	if _, err := parseFlags(fs, args); err != nil {
		return err
	}
	if !*yes && !a.confirm("卸载 Helm 发布 aegis（数据目录与数据卷保留）？") {
		return fmt.Errorf("已取消")
	}
	return a.k3sRun(ctx, ShellJoin("helm", "uninstall", k3sRelease, "-n", k3sNamespace, "--wait"), false)
}

// k3sBackup 全部库的 pg_dumpall（zstd 压缩）存到节点的备份目录，可选再下载到本机
func (a *App) k3sBackup(ctx context.Context, args []string) error {
	fs := newFlagSet("backup")
	to := fs.String("to", "", "再下载一份到本机目录")
	keep := fs.Int("keep", 14, "节点上保留最近几份")
	if _, err := parseFlags(fs, args); err != nil {
		return err
	}
	envFile, _, err := a.remoteEnv(ctx)
	if err != nil {
		return err
	}
	env := envFile.Map()
	base := firstNonEmpty(env["AEGIS_BACKUP_DIR"], "/srv/aegis/backups")
	if !validBackupBase(base) {
		return fmt.Errorf("备份目录不合法：%q", base)
	}
	name := "pg-" + a.now().Format("20060102-150405") + ".sql.zst"
	file := base + "/" + name
	a.step("备份 Postgres 到 %s:%s", a.manager(), file)
	script := fmt.Sprintf(`set -o pipefail
install -d -m 700 %[1]s
pod=$(kubectl -n %[2]s get pods -l app.kubernetes.io/name=postgres -o jsonpath='{.items[0].metadata.name}')
kubectl -n %[2]s exec "$pod" -- pg_dumpall -U %[3]s | zstd -q -T0 -6 -o %[4]s
chmod 600 %[4]s
ls -lh %[4]s | awk '{print "  " $5}'
%[5]s`, ShellQuote(base), k3sNamespace, ShellQuote(env["AEGIS_PG_USER"]), ShellQuote(file), PruneBackupsScript(base+"/pg-*.sql.zst", *keep))
	out, err := a.capture(ctx, script)
	if err != nil {
		return err
	}
	printIndented(a, out, "")
	if *to != "" {
		if err := os.MkdirAll(*to, 0o700); err != nil {
			return err
		}
		f, err := os.OpenFile(filepath.Join(*to, name), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return err
		}
		defer f.Close()
		if err := a.ex.Run(ctx, Remote{Host: a.manager(), Script: "cat " + ShellQuote(file), Stdout: f, Stderr: a.errOut}); err != nil {
			return err
		}
		a.infof("  已下载到 %s", filepath.Join(*to, name))
	}
	return nil
}

func (a *App) k3sDoctor(ctx context.Context, _ []string) error {
	script := fmt.Sprintf(`ok() { echo "✓ $*"; }; bad() { echo "✗ $*"; fail=1; }; fail=0
kubectl get nodes --no-headers 2>/dev/null | awk '{print $1, $2}' | while read -r n s; do [ "$s" = Ready ] && echo "✓ 节点 $n 就绪" || echo "✗ 节点 $n：$s"; done
[ -f %[1]s ] && ok "cluster.env 存在" || bad "没有 %[1]s（aegisctl init）"
[ -f %[2]s ] && ok "values.yaml 存在" || bad "没有 %[2]s（aegisctl init）"
curl -sf http://127.0.0.1:5000/v2/ > /dev/null && ok "私有仓库 127.0.0.1:5000 可用" || bad "私有仓库不可用（docker ps 看 aegis-registry）"
kubectl -n kube-system get svc traefik -o jsonpath='{.spec.clusterIP}' 2>/dev/null | grep -q . && ok "Traefik $(kubectl -n kube-system get svc traefik -o jsonpath='{.spec.clusterIP}')" || bad "集群里没有 Traefik"
kubectl -n %[3]s get secret aegis-env > /dev/null 2>&1 && ok "Secret aegis-env 存在" || bad "没有 Secret aegis-env（aegisctl deploy 会同步）"
helm status %[4]s -n %[3]s > /dev/null 2>&1 && ok "Helm 发布：$(helm status %[4]s -n %[3]s -o json | python3 -c 'import json,sys; d=json.load(sys.stdin); print("第", d["version"], "版", d["info"]["status"])')" || bad "还没有 Helm 发布（aegisctl deploy）"
n=$(kubectl -n %[3]s get pods --no-headers 2>/dev/null | grep -vcE ' (Running|Completed) ' || true)
[ "$n" = 0 ] && ok "Pod 全部正常" || bad "$n 个 Pod 不正常（aegisctl status）"
use=$(df --output=pcent /srv/aegis 2>/dev/null | tail -1 | tr -dc 0-9); [ "${use:-0}" -lt 85 ] && ok "磁盘 /srv/aegis 已用 ${use}%%" || bad "磁盘 /srv/aegis 已用 ${use}%%"
exit $fail
`, remoteEnvFile, k3sValuesFile, k3sNamespace, k3sRelease)
	return a.k3sRun(ctx, script, false)
}

// ─────────────────────────── 初始化与节点 ───────────────────────────

// k3sValuesStarter 第一次 init 时写的 values.yaml（之后由运维维护，aegisctl 不改）
const k3sValuesStarter = `# 运维维护的 Helm 值（覆盖 deploy/k3s/chart/values.yaml）：域名、开关、内存上限。
# 镜像标签与副本数由 aegisctl 写在 release.yaml，不要写在这里。改完执行 aegisctl migrate 让它生效。
domains:
  api: []
  console: []
enable:
  risk: true
  music: true
  listenTogether: true
  temporalUi: true
`

func (a *App) k3sInit(ctx context.Context, args []string) error {
	fs := newFlagSet("init")
	nodeIP := fs.String("node-ip", "", "节点公网地址（默认取 config.json 的 nodeIp）")
	dryRun := fs.Bool("dry-run", false, "只显示将要做的事")
	if _, err := parseFlags(fs, args); err != nil {
		return err
	}
	ip := firstNonEmpty(*nodeIP, a.cfg.NodeIP)
	if ip == "" {
		return usagef("要给 --node-ip（节点公网地址），或写在 config.json 的 nodeIp")
	}
	envFile, _, err := a.remoteEnv(ctx)
	if err != nil {
		return fmt.Errorf("%w\n（k3s 节点的 cluster.env 从现网复制后按 docs/k3s-deploy.md 改好再 init）", err)
	}
	env := envFile.Map()
	repo, err := a.repo()
	if err != nil {
		return err
	}
	setup, err := os.ReadFile(filepath.Join(repo, filepath.FromSlash(k3sSetupRelPath)))
	if err != nil {
		return err
	}
	var dirs []DirSpec
	for _, l := range StatefulLabels {
		dirs = append(dirs, DirsForLabel(l, env)...)
	}
	dirs = append(dirs, DirSpec{Path: firstNonEmpty(env["AEGIS_BACKUP_DIR"], "/srv/aegis/backups"), Mode: "700"})
	if *dryRun {
		a.infof("将在 %s 上：执行 %s（NODE_IP=%s），准备 %d 个数据目录与 NATS 配置，没有 values.yaml 时写一份起始值", a.manager(), k3sSetupRelPath, ip, len(dirs))
		return nil
	}
	a.step("准备节点（k3s、镜像加速、Traefik、Helm、私有仓库）")
	setupScript := strings.ReplaceAll(string(setup), "\r\n", "\n")
	if err := a.upload(ctx, strings.NewReader(setupScript), "cat > /root/aegis-node-setup.sh && chmod 700 /root/aegis-node-setup.sh"); err != nil {
		return err
	}
	if err := a.k3sRun(ctx, "NODE_IP="+ShellQuote(ip)+" bash /root/aegis-node-setup.sh", false); err != nil {
		return err
	}
	a.step("数据目录与 NATS 配置")
	script := PrepareDirsScript(dirs)
	conf := firstNonEmpty(env["AEGIS_NATS_CONF"], "/srv/aegis/nats/nats-server.conf")
	script += fmt.Sprintf("if [ ! -f %s ]; then\n%secho \"新建 %s\"\nfi\n", ShellQuote(conf), WriteFileScript(conf, []byte(NatsConfig(env["AEGIS_NATS_USER"], env["AEGIS_NATS_PASSWORD"])), "600"), conf)
	script += fmt.Sprintf("if [ ! -f %s ]; then\n%secho \"新建 %s（填上域名后发布）\"\nfi\n", k3sValuesFile, WriteFileScript(k3sValuesFile, []byte(k3sValuesStarter), "644"), k3sValuesFile)
	out, err := a.capture(ctx, script)
	if err != nil {
		return err
	}
	printIndented(a, out, "  都已存在")
	a.infof("%s 下一步：aegisctl build，然后 aegisctl deploy", a.pal.Green("节点已就绪。"))
	return nil
}

// k3sNodeJoin 把另一台机器作为 k3s agent 加进来（有状态服务仍钉在 values.yaml 的 dataNode 上）
func (a *App) k3sNodeJoin(ctx context.Context, args []string) error {
	fs := newFlagSet("node join")
	ip := fs.String("node-ip", "", "新节点的地址（k3s --node-ip）")
	pos, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 || *ip == "" {
		return usagef("用法：aegisctl node join <ssh 主机> --node-ip <地址>")
	}
	token, err := a.capture(ctx, "cat /var/lib/rancher/k3s/server/node-token")
	if err != nil {
		return err
	}
	server := firstNonEmpty(a.cfg.NodeIP, a.manager())
	script := fmt.Sprintf("curl -sfL https://rancher-mirror.rancher.cn/k3s/k3s-install.sh | INSTALL_K3S_MIRROR=cn K3S_URL=%s K3S_TOKEN=%s INSTALL_K3S_EXEC=%s sh -\n",
		ShellQuote("https://"+server+":6443"), ShellQuote(strings.TrimSpace(token)), ShellQuote("agent --node-ip "+*ip))
	// 令牌是机密：脚本经标准输入传过去
	return a.ex.Run(ctx, Remote{Host: pos[0], Script: script, Stdout: a.out, Stderr: a.errOut})
}

// k3sNodeLs 节点与每个节点上的 Pod 数
func (a *App) k3sNodeLs(ctx context.Context) error {
	return a.k3sRun(ctx, fmt.Sprintf("kubectl get nodes -o wide\necho\nkubectl -n %s get pods -o wide --no-headers | awk '{print $7}' | sort | uniq -c | awk '{print \"  \" $2 \"：\" $1 \" 个 Pod\"}'", k3sNamespace), false)
}

// k3sBuild 在节点上构建：源码从本机上传，推进节点本机的私有仓库
func (a *App) k3sBuild(ctx context.Context, images []ImageSpec, ref, tag string, extraTags []string) error {
	envFile, _, err := a.remoteEnv(ctx)
	if err != nil {
		return err
	}
	env := envFile.Map()
	registry := strings.TrimSuffix(env["AEGIS_REGISTRY"], "/")
	if registry == "" {
		return fmt.Errorf("cluster.env 里没有 AEGIS_REGISTRY")
	}
	a.step("上传 %s 的源码到 %s:%s", ref, a.manager(), remoteSrcDir)
	sha, err := a.uploadSource(ctx, ref)
	if err != nil {
		return err
	}
	if tag == "" {
		tag = TagForCommit(sha)
	}
	if !tagPattern.MatchString(tag) {
		return usagef("标签不合法：%q", tag)
	}
	a.infof("  提交 %s，标签 %s", sha, tag)
	for _, im := range images {
		a.step("构建 %s/%s:%s", registry, im.Name, tag)
		if err := a.k3sDetachedBuild(ctx, im.Name+"-"+tag, BuildCommand(im, registry, tag, env, extraTags)); err != nil {
			return fmt.Errorf("构建 %s 失败：%w", im.Name, err)
		}
	}
	a.infof("%s 已推送 %d 个镜像，标签 %s。发布：aegisctl deploy --tag %s", a.pal.Green("完成。"), len(images), tag, tag)
	return nil
}

// k3sBuildLogDir 节点上构建日志与退出码的目录
const k3sBuildLogDir = "/srv/aegis/build-logs"

// k3sBuildFollowRetries SSH 断开后重新跟随构建日志的次数
const k3sBuildFollowRetries = 30

// k3sDetachedBuild 在节点上脱离 SSH 会话运行构建命令，再跟随它的日志直到结束。
// 构建进程由 setsid 启动，SSH 断开不影响它；跟随按已收到的字节数续传，断线重连后不重复输出。
func (a *App) k3sDetachedBuild(ctx context.Context, name, command string) error {
	base := k3sBuildLogDir + "/" + name
	log, exit, run := ShellQuote(base+".log"), ShellQuote(base+".exit"), ShellQuote(base+".sh")
	start := "set -e\nmkdir -p " + ShellQuote(k3sBuildLogDir) + "\nrm -f " + log + " " + exit + "\n" +
		"cat > " + run + " <<'AEGIS_BUILD'\ncd " + ShellQuote(remoteSrcDir) + "\nexport DOCKER_BUILDKIT=1\n" + command + "\nAEGIS_BUILD\n" +
		": > " + log + "\n" +
		"setsid nohup sh -c 'sh " + base + ".sh > " + base + ".log 2>&1; echo $? > " + base + ".exit' < /dev/null > /dev/null 2>&1 &\n"
	if err := a.ex.Run(ctx, Remote{Host: a.manager(), Script: start, Stdout: a.out, Stderr: a.out}); err != nil {
		return fmt.Errorf("启动构建：%w", err)
	}
	counter := &countingWriter{w: a.out}
	for attempt := 0; ; attempt++ {
		follow := "tail -c +" + strconv.FormatInt(counter.n+1, 10) + " -f " + log + " & T=$!\n" +
			"while [ ! -f " + exit + " ]; do sleep 2; done\nsleep 1\nkill $T 2>/dev/null\nexit $(cat " + exit + ")\n"
		err := a.ex.Run(ctx, Remote{Host: a.manager(), Script: follow, Stdout: counter, Stderr: a.out})
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var code bytes.Buffer
		probe := "cat " + exit + " 2>/dev/null || echo running"
		if perr := a.ex.Run(ctx, Remote{Host: a.manager(), Script: probe, Stdout: &code, Stderr: a.out}); perr == nil {
			if s := strings.TrimSpace(code.String()); s != "running" {
				if s == "0" {
					return nil
				}
				return fmt.Errorf("退出码 %s，完整日志在节点的 %s.log", s, base)
			}
		}
		if attempt >= k3sBuildFollowRetries {
			return fmt.Errorf("跟随构建日志失败：%w（构建仍在节点上运行，日志在 %s.log）", err, base)
		}
		a.infof("  连接中断，重新跟随构建日志（第 %d 次）", attempt+1)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
}

// countingWriter 记录已写出的字节数
type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}
