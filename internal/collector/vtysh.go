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
	Command []string
}

func NewVtyshRunner(command, socketDir string) VtyshRunner {
	argv := strings.Fields(command)
	if len(argv) == 0 {
		argv = []string{"vtysh"}
	}
	if socketDir != "" {
		argv = append(argv, "--vty_socket", socketDir)
	}
	return VtyshRunner{Command: argv}
}

func (r VtyshRunner) Run(ctx context.Context, command string) ([]byte, error) {
	argv := r.Command
	if len(argv) == 0 {
		argv = []string{"vtysh"}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// nosemgrep: go.lang.security.audit.dangerous-exec-command.dangerous-exec-command - argv is the operator's -vtysh flag; commands are fixed show commands
	out, err := exec.CommandContext(ctx, argv[0], append(argv[1:], "-c", command)...).Output() // #nosec G204 -- argv comes from the operator's -vtysh flag; commands are fixed show commands
	if err != nil {
		return nil, fmt.Errorf("%s -c %q: %w", strings.Join(argv, " "), command, err)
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
