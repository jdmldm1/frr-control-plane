package agent

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestRevertPlanUndoesEveryChange(t *testing.T) {
	baseline := strings.Join([]string{
		"hostname r1", "router ospf", " network 10.0.0.0/8 area 0", " passive-interface eth0", "interface eth1", " ip ospf cost 10", "line vty",
	}, "\n")
	current := strings.Join([]string{
		"hostname r1", "router ospf", " network 10.0.0.0/8 area 0", " network 192.168.0.0/16 area 1", "interface eth1", " ip ospf cost 50",
		"interface eth9", " ip address 1.1.1.1/32", "line vty",
	}, "\n")

	want := []string{
		"router ospf", " passive-interface eth0", " no network 192.168.0.0/16 area 1",
		"interface eth1", " ip ospf cost 10", " no ip ospf cost 50",
		"no interface eth9",
	}
	if got := RevertPlan(baseline, current); !reflect.DeepEqual(got, want) {
		t.Fatalf("plan:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestBaselineDriftTracksCurrentConfig(t *testing.T) {
	s := NewStore(DefaultConfig(), "r1")
	now := time.Now()
	s.trackConfig("hostname r1\nrouter ospf\n network 10.0.0.0/8 area 0", now)
	if err := s.SetBaseline(1); err != nil {
		t.Fatal(err)
	}
	if d := s.Baseline(); d.Drifted || d.BaselineID != 1 {
		t.Fatalf("fresh baseline must not drift: %+v", d)
	}

	s.trackConfig("hostname r1\nrouter ospf\n network 10.0.0.0/8 area 0\n network 172.16.0.0/12 area 0", now.Add(time.Second))
	d := s.Baseline()
	if !d.Drifted || d.CurrentID != 2 || len(d.Revert) != 2 || !strings.Contains(d.Revert[1], "no network 172.16.0.0/12") {
		t.Fatalf("drift = %+v", d)
	}
	found := false
	for _, e := range s.Events(20, "") {
		found = found || e.Type == "config-drift" && strings.Contains(e.Details, "differs from baseline v1")
	}
	if !found {
		t.Fatal("no config-drift event")
	}
	if err := s.SetBaseline(99); err == nil {
		t.Fatal("unknown version must be rejected")
	}
}
