package metrics

import (
	"context"
	"errors"
	"fmt"
	"github.com/gitlayzer/storage-autoresize-controller/internal/observability"
	core "k8s.io/api/core/v1"
	"sync"
	"time"
)

// Only these fixed diagnostics may be persisted on a user-visible PVC.
type waitReason string

func (reason waitReason) Error() string { return string(reason) }

const (
	ErrIdentityUncertain  waitReason = "historical metrics predate this PVC; verify volume identity before acknowledging its current UID"
	noMount               waitReason = "no running Pod is mounting this PVC; mount it in a running workload"
	ambiguousMount        waitReason = "mount identity is ambiguous; verify that the consumer Pod was created after the PVC and started after the PV"
	kubeletUnavailable    waitReason = "cannot read kubelet statistics; ask an administrator to check node connectivity, the serving CA and nodes/stats access"
	identitiesUnreadable  waitReason = "cannot read volume identities; ask an administrator to check Kubernetes access to Pods, Nodes, PVCs and PVs"
	prometheusUnavailable waitReason = "cannot read Prometheus volume statistics; ask an administrator to check the metrics endpoint, credentials and query settings"
	invalidInodes         waitReason = "inode statistics are missing or invalid; check CSI inode reporting or disable the inode trigger if space monitoring is sufficient"
	inconsistentSamples   waitReason = "volume samples are stale or inconsistent; check collection times and sources"
	invalidStatistics     waitReason = "volume statistics are missing or invalid; check CSI volume statistics for the mounted PVC"
)

func WaitMessage(err error) string {
	var reason waitReason
	if errors.As(err, &reason) {
		return reason.Error()
	}
	return "waiting for complete, fresh, consistent volume statistics"
}

// Provider shares one batch snapshot across PVC reconciles. Expired/error data is never reused.
type Provider struct {
	Client     *Client
	TTL        time.Duration
	mu         sync.Mutex
	snapshot   Snapshot
	at         time.Time
	identities map[string]bool
}

func (p *Provider) Volume(ctx context.Context, pvc *core.PersistentVolumeClaim, inodes bool) (Volume, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.identities == nil {
		p.identities = map[string]bool{}
	}
	uid := string(pvc.UID)
	if uid == "" {
		return Volume{}, fmt.Errorf("missing PVC identity")
	}
	if pvc.Annotations["resize.sealos.io/metrics-identity"] != uid {
		safe, known := p.identities[uid]
		if !known {
			var e error
			safe, e = p.Client.IdentitySafe(ctx, pvc.Namespace, pvc.Name, pvc.CreationTimestamp.Time)
			if e != nil {
				return Volume{}, prometheusUnavailable
			}
			if len(p.identities) >= 10000 {
				p.identities = map[string]bool{}
			}
			p.identities[uid] = safe
		}
		if !safe {
			return Volume{}, ErrIdentityUncertain
		}
	}
	if time.Since(p.at) >= p.TTL || p.at.IsZero() {
		end := observability.Operation(ctx, "metrics_query")
		s, e := p.Client.Snapshot(ctx)
		end(e)
		if e != nil {
			return Volume{}, prometheusUnavailable
		}
		p.snapshot = s
		p.at = time.Now()
	}
	s := p.snapshot
	s.now = time.Now()
	return s.Volume(pvc.Namespace, pvc.Name, inodes, pvc.CreationTimestamp.Time)
}
