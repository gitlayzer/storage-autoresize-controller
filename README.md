# Storage Autoresize Controller

一个独立运行的 Kubernetes PVC 自动扩容控制器。它根据已挂载文件系统的剩余空间和 inode 统计更新 PVC 的存储申请，由 CSI 完成实际扩容。指标可来自 kubelet、Prometheus 或 VictoriaMetrics。

本仓库从 Storage Manager 的自动扩容模块拆出。Go 程序和 Helm Chart 可以单独构建和部署，无需安装 Storage Manager 前后端。

## 版本镜像

推送到 `main` 时，GitHub Actions 运行 `go vet`，并试构建 `linux/amd64` 和 `linux/arm64` 镜像。推送 `v` 开头的版本 tag 时，Actions 构建这两个架构并用 Git tag 作为镜像标签发布到 GHCR。发布的镜像地址为 `ghcr.io/gitlayzer/storage-autoresize-controller:v0.0.1`。

私有镜像需要用有包读取权限的凭据拉取。使用 Helm 部署时，将安装命令中的 `IMAGE` 设为该 GHCR 地址，并为集群配置相应的镜像拉取权限。

## 构建镜像

本机构建和回归使用 Go 1.27.4。

```sh
make verify
make test-race
```

将下列 `IMAGE` 替换为集群可拉取且你有推送权限的镜像地址。选择与节点架构匹配的构建平台。

```sh
IMAGE=registry.example.com/storage-autoresize-controller:v0.0.1
docker buildx build --platform linux/amd64,linux/arm64 --tag "$IMAGE" --push .
```

只在本地构建时运行 `docker build -t storage-autoresize-controller:dev .`。在 kind 中可以用 `kind load docker-image storage-autoresize-controller:dev` 导入镜像，再将安装命令的 `image` 设为该标签。

## Helm 部署

安装前确认目标 StorageClass 设置了 `allowVolumeExpansion: true`，CSI 驱动支持卷扩容并能提供文件系统统计。每个集群只启用一套自动扩容控制器。如果集群已有 Storage Manager 自动扩容 subchart，先停用该控制器再安装本 Chart。

用上一步的 `IMAGE` 安装。下例只监控已有的 `demo` namespace。省略 `controller.namespaces` 时会监控所有 namespace。

```sh
helm upgrade --install storage-autoresize-controller ./charts/storage-autoresize-controller \
  --namespace storage-autoresize-system --create-namespace \
  --set-string "image=$IMAGE" \
  --set 'controller.namespaces={demo}' \
  --wait
```

使用同一个 release 名称和 namespace 更新配置。运行 `helm uninstall storage-autoresize-controller -n storage-autoresize-system` 可移除控制器。PVC、扩容策略和已请求的容量会保留，CSI 继续处理已经提交的请求。

## 指标来源

以下示例是独立 Chart 的 values，可通过 `-f values.yaml` 传入安装命令。

### kubelet

默认读取 kubelet 的 HTTPS `/stats/summary`。控制器需要能访问节点 kubelet 端口，kubelet 需要允许其 ServiceAccount 读取 `nodes/stats`，服务证书需要能通过 CA 和节点名或内网 IP 的校验。

默认使用 Kubernetes 客户端配置的 CA。若 kubelet 使用独立签发的服务证书，在控制器的 release namespace 创建包含 `ca.crt` 键的 ConfigMap，再指定其名称。

```yaml
controller:
  metricsSource: kubelet
  kubeletCAConfigMap: kubelet-serving-ca
```

### Prometheus 或 VictoriaMetrics

```yaml
controller:
  metricsSource: prometheus
  metricsURL: http://vmselect.monitoring.svc.cluster.local:8481/select/0/prometheus
  singleCluster: true
```

将 `metricsURL` 改为实际查询服务的基地址。VictoriaMetrics 集群版保留 `/select/<tenant>/prometheus`，控制器会追加 `/api/v1/query`。只有在查询端点仅返回一个集群的数据时才使用 `singleCluster: true`。对于共享端点，设置 `singleCluster: false`，并在 `metricsSelector` 中加入与实际标签一致的 `cluster`、`cluster_id` 或 `kubernetes_cluster` 等值匹配。

默认选择器为 `job="kubelet",metrics_path="/metrics"`。采集序列须有 `namespace`、`persistentvolumeclaim` 和 `instance` 标签，并包含 `kubelet_volume_stats_capacity_bytes` 和 `kubelet_volume_stats_available_bytes`。要按 inode 触发，还需采集 `kubelet_volume_stats_inodes` 和 `kubelet_volume_stats_inodes_free`。控制器默认拒绝超过 2 分钟的样本，同一卷参与判断的样本时间差最多 30 秒。

需要自定义 CA 或 Bearer 认证时，通过 `controller.metricsSecret` 挂载 release namespace 中已有的 Secret，并设置 `controller.metricsCAFile` 或 `controller.metricsTokenFile` 指向 `/etc/metrics-auth/` 下对应的文件。Bearer 认证要求指标端点使用 HTTPS。

## 为 PVC 启用扩容

以下示例假设 `demo/data` 已绑定、已挂载，使用支持扩容的 `my-expandable-class`，当前申请小于 `10Gi`。

```sh
kubectl annotate storageclass my-expandable-class resize.sealos.io/enabled=true
kubectl annotate pvc data -n demo \
  resize.sealos.io/storage_limit=10Gi \
  resize.sealos.io/threshold=15% \
  resize.sealos.io/inodes-threshold=0% \
  resize.sealos.io/increase=1Gi \
  resize.sealos.io/cooldown=5m
```

| PVC 注解后缀（统一使用 `resize.sealos.io/` 前缀） | 用途 | 默认值 |
| --- | --- | --- |
| `storage_limit` | 此卷可自动申请到的容量上限。写入这个注解即启用策略。 | 必填 |
| `threshold` | 剩余容量严格低于这个百分比或容量时触发。填 `0%` 关闭空间触发。 | `10%` |
| `inodes-threshold` | 剩余 inode 比例严格低于这个百分比时触发。填 `0%` 关闭 inode 触发。 | `10%` |
| `increase` | 每次增加的百分比或固定容量，必须大于零。 | `10%` |
| `cooldown` | 两次扩容之间的最小等待时间，使用 Go 时长格式。 | `5m` |

空间和 inode 触发至少保留一项。计算时以 PVC 当前申请量与指标容量中的较大者为基数，加上增量后向上对齐到 Gi，再受上限限制。平台可以通过 `controller.maxVolumeSize` 约束单卷上限。每次实际申请仍须通过 namespace 配额检查，设置上限不会预留配额。

查看 `kubectl describe pvc data -n demo` 中的事件和 `resize.sealos.io/` 状态。卷未挂载、指标过期、无法确认卷身份、配额不足或上次扩容尚未完成时，控制器会等待。移除 PVC 的 `resize.sealos.io/storage_limit` 注解可停止后续自动扩容。

## 源码与许可

本仓库基于 [Storage Manager 的 `035bf20` 控制器源码](https://github.com/gitlayzer/storage-manager/tree/035bf20105257a7cc557a98c799639cc576d8dfd/controllers/autoresize)，其前身为 [Sealos Storage Autoresize Controller](https://github.com/sealos-apps/storage-autoresize-controller)。独立仓库调整了 Go 模块路径、测试入口及镜像配置入口。

源码使用 [Apache License 2.0](LICENSE)，来源与版权信息见 [NOTICE](NOTICE)。
