package collector

import (
	"context"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"time"
)

type Runner interface {
	Run(ctx context.Context, command string) ([]byte, error)
}

type VtyshRunner struct {
	Path string
}

func (r VtyshRunner) Run(ctx context.Context, command string) ([]byte, error) {
	path := r.Path
	if path == "" {
		path = "vtysh"
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "-c", command).Output()
	if err != nil {
		return nil, fmt.Errorf("vtysh -c %q: %w", command, err)
	}
	return out, nil
}

var knownDaemons = map[string]bool{
	"zebra": true, "mgmtd": true, "staticd": true, "ospfd": true, "ospf6d": true,
	"bgpd": true, "isisd": true, "ripd": true, "ripngd": true, "bfdd": true,
	"ldpd": true, "pimd": true, "eigrpd": true, "babeld": true, "fabricd": true,
	"pathd": true, "vrrpd": true, "nhrpd": true, "sharpd": true, "pbrd": true,
}

func DetectDaemons(ctx context.Context, r Runner) ([]string, error) {
	out, err := r.Run(ctx, "show daemons")
	if err != nil {
		return nil, err
	}
	var ds []string
	for _, f := range strings.Fields(string(out)) {
		if knownDaemons[f] {
			ds = append(ds, f)
		}
	}
	sort.Strings(ds)
	return ds, nil
}
