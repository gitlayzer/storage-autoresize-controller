# Storage Autoresize Controller

独立的 Kubernetes PVC 自动扩容控制器，在剩余空间或剩余 inode 低于设定阈值时自动申请扩容。

- 支持 kubelet、Prometheus 和 VictoriaMetrics 指标。
- 可按 PVC 配置触发阈值、单次增量、容量上限和冷却时间。
- 可限定监控的 namespace，扩容前检查存储配额。
