//go:build !linux

package collector

import (
	"context"
	"errors"

	"frr-metrics/internal/model"
)

// Trace needs Linux raw sockets.
func Trace(ctx context.Context, src, dst string, port, flows, maxHops int) ([]model.TraceFlow, error) {
	return nil, errors.ErrUnsupported
}
