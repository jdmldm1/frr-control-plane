package collector

import "time"

type KernelEvent struct {
	Time      time.Time
	Kind      string
	Prefix    string
	Interface string
}
