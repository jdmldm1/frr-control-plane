//go:build !linux

package collector

import (
	"context"
	"errors"
)

func WatchKernel(ctx context.Context, emit func(KernelEvent)) error {
	return errors.ErrUnsupported
}
