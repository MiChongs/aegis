# k3s 部署

Aegis 统一栈跑在 k3s 上，用 Helm chart 描述（`deploy/k3s/chart`），由 `aegisctl` 发布。
Docker Swarm 那一套（`deploy/swarm`、`docs/distributed-deploy.md`）仍可用，`aegisctl` 按 config.json 的 `platform` 选择。

```mermaid
flowchart LR
    C[客户端] -->|443| O[OpenResty（1Panel）<br/>终结 TLS]
    O -->|HTTP| T[Traefik<br/>10.43.200.80]
    T --> API[aegis-api ×2]
    T -->|/listen-together| LT[一起听]
    T --> CON[控制台 ×2]
    API --> PG[(Postgres)]
    API --> R[(Redis)]
    API --> N[(NATS)]
    W[aegis-worker ×2] --> PG
    API --> RISK[风控平台]
```

## 节点上的文件

| 路径 | 内容 | 谁维护 |
|---|---|---|
| `/etc/aegis/cluster.env` | 唯一的配置真源（机密），每次发布同步成 Secret `aegis-env` | `aegisctl config` |
| `/etc/aegis/values.yaml` | Helm 值：域名、开关（risk、music…）、内存上限 | 运维手工 |
| `/etc/aegis/release.yaml` | Helm 值：镜像标签、副本数 | `aegisctl deploy / scale` |
| `/etc/aegis/chart` | 发布时从本机仓库上传的 chart | `aegisctl deploy` |
| `/srv/aegis/...` | 有状态数据（hostPath），目录布局与 Swarm 时期相同 | `aegisctl init` 建目录 |
| `/opt/1panel/www/conf.d/aegis-k3s.conf` | OpenResty 站点（`deploy/k3s/openresty/aegis.conf`） | 手工 |
| `/opt/1panel/www/aegis-ssl/<域名>/` | 证书与私钥 | 手工或 1Panel |

## 本机配置

```json
{"manager": "root@<节点地址>", "platform": "k3s", "nodeIp": "<节点公网地址>", "repoDir": "D:/NodejsProjects/userSystem/aegis"}
```

与 Swarm 现网并存时，k3s 用另一份配置：`aegisctl --config %AppData%\aegisctl\k3s.json <命令>`。

## 第一次部署

1. 节点装好 Docker，把 cluster.env 放到 `/etc/aegis/cluster.env`（从旧环境复制时改下面「境内节点」一节的几项）。
2. `aegisctl init`：执行 `deploy/k3s/node-setup.sh`（k3s、镜像加速、Traefik 固定地址、Helm、私有仓库 127.0.0.1:5000、ufw 放行集群网段），
   建数据目录与 NATS 配置，没有 values.yaml 时写一份起始值。
3. 在节点上执行 `deploy/k3s/mirror-images.sh`：第三方镜像经境内加速拉下来、推进私有仓库。
4. 填好 `/etc/aegis/values.yaml` 的域名与开关。
5. `aegisctl build --ref <提交>`：源码经 `git archive` 上传到节点，在节点上构建、推进私有仓库。
6. `aegisctl deploy --tag sha-xxxxxxx`：同步 Secret、上传 chart、`helm upgrade --install --wait`。首次安装时迁移在 Postgres 起来后（post-install）执行。
7. 装 OpenResty 站点与证书（`deploy/k3s/openresty/`），`openresty -t` 后 reload。

## 日常发布

```
aegisctl build server console --ref <提交>
aegisctl deploy --tag sha-xxxxxxx --dry-run      # 看计划：哪些 chart 键换成新标签
aegisctl deploy --tag sha-xxxxxxx
```

- `--images` 选镜像（server、console、lt、risk、cep、music、deep），默认是私有仓库里带这个标签的全部镜像。
- 迁移是 pre-upgrade 钩子：新镜像迁移成功了才滚动更新 API 与 Worker，失败则整次发布中止、什么都不变。
- API、Worker 是 StatefulSet：每个 Pod 一个数据卷（bbolt、Bleve 带文件锁），滚动时一个一个先停后起，副本数至少 2；
  Pod 名（aegis-api-0）就是节点 ID。
- cluster.env 改了：下次发布同步 Secret，校验和变了的服务滚动重启。chart 用 `$(变量)` 引用、cluster.env 可以不写的键，
  发布时补默认值（`k3sEnvDefaults`）。
- 回滚：`aegisctl history` 看 Helm 修订号，`aegisctl rollback [修订号]`；release.yaml 跟着改回去。
- 其余：`status`、`logs <服务> -f`、`exec <服务> -- sh`、`scale aegis-api=3`、`backup [--to 目录]`、`doctor`、`down`。

## 境内节点

节点在境内时：Docker Hub、GitHub 不通或很慢，境外整体很慢；境内源很快。

- 镜像：`registries.yaml` 与 Docker 的 `registry-mirrors`（`/etc/docker/daemon.json`）依次用
  docker.m.daocloud.io、dockerproxy.net、docker.1panel.live（2026-12 湖北电信实测）。这几家晚间常只有几百 KB/s 或连接重置，
  华为云 SWR 的同步仓库 `swr.cn-north-4.myhuaweicloud.com/ddn-k8s/docker.io/<仓库>:<标签>` 快得多（几十 MB/s），
  只是镜像不全（缺 `flink:2.3.0-java21`、`risingwavelabs/risingwave`）。
  构建前先把 Dockerfile 用到的基础镜像从 SWR 拉下来并 `docker tag` 回 Docker Hub 原名，构建就不再从加速地址下载。
  自家镜像在节点上构建；第三方镜像用 `mirror-images.sh` 推进私有仓库（默认从 SWR 拉，SWR 没有的用 `DOCKER_MIRROR=docker.1panel.live` 再执行）。
- cluster.env：`AEGIS_REGISTRY=127.0.0.1:5000`、`AEGIS_CONSOLE_API_BACKEND=http://aegis-api:8088`（集群内服务名），
  构建时的各类下载都走境内源：

  | 键 | 值 | 用在 |
  |---|---|---|
  | `AEGIS_BUILD_GOPROXY` | `https://goproxy.cn,direct` | 全部 Go 镜像 |
  | `AEGIS_BUILD_ALPINE_MIRROR` | `mirrors.aliyun.com` | server、一起听、music |
  | `AEGIS_BUILD_DEBIAN_MIRROR` | `mirrors.aliyun.com` | risk、music-deep |
  | `AEGIS_BUILD_NPM_REGISTRY` | `https://registry.npmmirror.com` | 控制台（npm 与 bun） |
  | `AEGIS_BUILD_PIP_INDEX_URL` | `https://mirrors.aliyun.com/pypi/simple/` | music-deep 安装 uv |
  | `AEGIS_BUILD_PYPI_MIRROR` | `https://mirrors.aliyun.com/pypi` | music-deep 锁文件里的 PyPI 包 |
  | `AEGIS_BUILD_TORCH_CPU_MIRROR` | `https://mirrors.aliyun.com/pytorch-wheels/cpu` | music-deep 的 torch |
  | `AEGIS_BUILD_MAVEN_MIRROR` | `https://maven.aliyun.com/repository/public` | risk-cep |

- 节点上的构建由 setsid 启动，脱离 SSH 会话；日志与退出码在 `/srv/aegis/build-logs/<镜像>-<标签>.log` 与 `.exit`，
  SSH 断开后 aegisctl 按已收到的字节数续读日志。
- `TRUSTED_PROXIES` 与 `RISK_PROXY_CIDRS` 要包含节点自己的公网地址：OpenResty 经 kube-proxy 访问 Traefik，Traefik 看到的上一跳是节点地址，
  不信任它就取不到客户端真实 IP。

## 从 Swarm 迁过来（2026-12，香港 → 湖北）

只迁 Postgres 的用户与业务数据；日志、追踪、投递记录、指标这类表只迁表结构（清单在 `deploy/k3s/data-migrate.sh` 的 `LOG_TABLES`）。
风控的 ClickHouse、Milvus、Nebula，以及 Redis、NATS 在新节点上从空开始。用户上传的文件在 Cloudflare R2，不用搬。

1. 旧节点停掉应用服务（数据库留着），执行 `data-migrate.sh dump`。
2. 把 `/srv/aegis/backups/k3s-migrate` 传到新节点（境外直连很慢时经运维本机中转），`sha256sum -c SHA256SUMS`。
3. 在第一次 `aegisctl deploy` 之前，新节点上执行 `data-migrate.sh restore`：它用与 chart 相同的镜像、相同的数据目录起一个临时 Postgres 容器恢复，
   恢复完停掉；然后 `aegisctl deploy`，chart 里的 Postgres 接着用这份数据（先装 chart 的话迁移钩子会在空库里建表，恢复就撞上了）。
4. 库侧参数：`deploy/docker/postgres/tuning.sql` 用 `ALTER SYSTEM` 写进数据目录的 `postgresql.auto.conf`，逻辑备份恢复不会带过来
   （漏了就是默认的 `max_connections=100`，56 核节点上 API 与 Worker 的连接池加上 Temporal 很快占满）。首次部署后执行一次：
   `kubectl -n aegis exec -i deploy/postgres -- psql -U <用户> -d postgres < deploy/docker/postgres/tuning.sql`，
   再 `kubectl -n aegis rollout restart deploy/postgres`。
   Postgres 是 Recreate 策略：改 `memory.postgres` 时新 Pod 要等旧 Pod 停掉才调度，节点装不下就一直 Pending、库一直不可用。
   调大前先用 `kubectl describe node` 看 Allocated resources 的内存请求还剩多少。
5. 证书：旧 Traefik 的 acme.json 里有现成的 Let's Encrypt 证书，可以先搬过来用，到期前在 1Panel 里改为自动续期。
6. 改 DNS 指向新节点。
