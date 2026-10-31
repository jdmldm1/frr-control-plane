package collector

import "time"

// KernelEvent is a routing-table or link change reported by the kernel.
type KernelEvent struct {
	Time      time.Time
	Kind      string // route-add | route-del | link-up | link-down
	Prefix    string // routes only
	Interface string
}
