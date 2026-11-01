//go:build !linux

package collector

import (
	"context"
	"errors"
	"frr-control-plane/internal/model"
)

func Trace(ctx context.Context, src, dst string, port, flows, maxHops int) ([]model.TraceFlow, error) {
	return nil, errors.ErrUnsupported
}
