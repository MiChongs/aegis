#!/usr/bin/env bash
# 准备 k3s 节点（docs/k3s-deploy.md）：由 `aegisctl init` 上传到节点、以 root 执行；可重复执行。
#
#   - k3s（国内镜像源安装；系统组件镜像走阿里云镜像仓库；关掉自带的 ServiceLB）
#   - 节点拉镜像的加速与私有仓库（/etc/rancher/k3s/registries.yaml）
#   - 集群内 Traefik：只开 HTTP 入口，服务地址固定为 10.43.200.80，只给本机的 OpenResty 转发
#   - Helm（华为云镜像）
#   - 私有镜像仓库：Docker 跑的 registry:2，只监听 127.0.0.1:5000，数据在 /srv/aegis/registry
#   - ufw 放行集群内的 Pod 与 Service 网段
#
# 出错就地终止，不做降级。
set -euo pipefail

K3S_VERSION="${K3S_VERSION:-v1.37.3+k3s1}"
HELM_VERSION="${HELM_VERSION:-v3.19.0}"
TRAEFIK_CLUSTER_IP="${TRAEFIK_CLUSTER_IP:-10.43.200.80}"
REGISTRY_DIR="${REGISTRY_DIR:-/srv/aegis/registry}"
# 节点本机地址：OpenResty 从这里经 kube-proxy 访问 Traefik，Traefik 要信任它带来的 X-Forwarded-*
NODE_IP="${NODE_IP:?需要 NODE_IP（节点公网地址）}"

[ "$(id -u)" = 0 ] || { echo "要以 root 执行" >&2; exit 1; }
command -v docker > /dev/null || { echo "节点上要先装 Docker（私有镜像仓库与构建用）" >&2; exit 1; }

echo "▶ 防火墙：放行 Pod 网段 10.42.0.0/16 与 Service 网段 10.43.0.0/16"
if command -v ufw > /dev/null && ufw status | grep -q "Status: active"; then
  ufw allow from 10.42.0.0/16 to any comment 'k3s pods' > /dev/null
  ufw allow from 10.43.0.0/16 to any comment 'k3s services' > /dev/null
fi

echo "▶ 镜像加速与私有仓库"
mkdir -p /etc/rancher/k3s
cat > /etc/rancher/k3s/registries.yaml <<'EOF'
# 由 deploy/k3s/node-setup.sh 生成。境内拉不到 Docker Hub：走镜像加速；私有仓库走 HTTP 本机地址。
mirrors:
  "127.0.0.1:5000":
    endpoint: ["http://127.0.0.1:5000"]
  # 2026-12-04 晚在湖北电信节点实测：daocloud 约 1.6 MB/s、dockerproxy.net 约 0.9 MB/s、1panel.live 约 0.2 MB/s；
  # 各家速度随时段起伏，排在前面的失败时 containerd 才换下一个
  docker.io:
    endpoint: ["https://docker.m.daocloud.io", "https://dockerproxy.net", "https://docker.1panel.live"]
  quay.io:
    endpoint: ["https://quay.m.daocloud.io"]
EOF

echo "▶ 集群内 Traefik 的配置"
mkdir -p /var/lib/rancher/k3s/server/manifests
cat > /var/lib/rancher/k3s/server/manifests/traefik-config.yaml <<EOF
# 由 deploy/k3s/node-setup.sh 生成。OpenResty 在最外层终结 TLS，这里只要 HTTP 入口。
apiVersion: helm.cattle.io/v1
kind: HelmChartConfig
metadata:
  name: traefik
  namespace: kube-system
spec:
  valuesContent: |-
    service:
      type: ClusterIP
      spec:
        clusterIP: ${TRAEFIK_CLUSTER_IP}
    ports:
      web:
        forwardedHeaders:
          trustedIPs: ["127.0.0.1/32", "10.42.0.0/16", "${NODE_IP}/32"]
      websecure:
        expose:
          default: false
    providers:
      kubernetesCRD:
        allowCrossNamespace: false
EOF

echo "▶ k3s ${K3S_VERSION}"
# 启动参数写在配置文件里：改了之后重启 k3s 即可，不用重装。系统组件镜像（rancher/*）经上面的 docker.io 镜像加速拉取
config=$(cat <<EOF
# 由 deploy/k3s/node-setup.sh 生成
node-ip: ${NODE_IP}
write-kubeconfig-mode: "600"
disable:
  - servicelb
EOF
)
config_changed=false
if [ "$(cat /etc/rancher/k3s/config.yaml 2> /dev/null)" != "$config" ]; then
  printf '%s\n' "$config" > /etc/rancher/k3s/config.yaml
  config_changed=true
fi
if ! command -v k3s > /dev/null || ! k3s --version | grep -qF "${K3S_VERSION}"; then
  curl -sfL https://rancher-mirror.rancher.cn/k3s/k3s-install.sh | \
    INSTALL_K3S_MIRROR=cn INSTALL_K3S_VERSION="${K3S_VERSION}" INSTALL_K3S_EXEC="server" sh -
elif [ "$config_changed" = true ]; then
  systemctl restart k3s
fi
for i in $(seq 1 60); do
  k3s kubectl get nodes 2> /dev/null | grep -q " Ready" && break
  sleep 5
done
k3s kubectl get nodes | grep -q " Ready" || { echo "k3s 节点没有就绪" >&2; exit 1; }
mkdir -p /root/.kube
cp /etc/rancher/k3s/k3s.yaml /root/.kube/config
chmod 600 /root/.kube/config

echo "▶ Helm ${HELM_VERSION}"
if ! command -v helm > /dev/null || ! helm version --short | grep -qF "${HELM_VERSION}"; then
  tmp=$(mktemp -d)
  curl -sfL "https://mirrors.huaweicloud.com/helm/${HELM_VERSION}/helm-${HELM_VERSION}-linux-amd64.tar.gz" | tar -xz -C "$tmp"
  install -m 755 "$tmp/linux-amd64/helm" /usr/local/bin/helm
  rm -rf "$tmp"
fi

echo "▶ 私有镜像仓库 127.0.0.1:5000"
mkdir -p "${REGISTRY_DIR}"
if ! docker ps --format '{{.Names}}' | grep -qx aegis-registry; then
  docker rm -f aegis-registry > /dev/null 2>&1 || true
  docker run -d --name aegis-registry --restart always \
    -p 127.0.0.1:5000:5000 -v "${REGISTRY_DIR}:/var/lib/registry" \
    -e REGISTRY_STORAGE_DELETE_ENABLED=true registry:2.8.3 > /dev/null
fi

echo "▶ 命名空间 aegis"
k3s kubectl get namespace aegis > /dev/null 2>&1 || k3s kubectl create namespace aegis > /dev/null

echo "完成"
