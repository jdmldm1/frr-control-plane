//go:build !linux

package collector

import (
	"context"
	"errors"
)

// WatchKernel needs Linux netlink; elsewhere convergence falls back to polling.
func WatchKernel(ctx context.Context, emit func(KernelEvent)) error {
	return errors.ErrUnsupported
}
