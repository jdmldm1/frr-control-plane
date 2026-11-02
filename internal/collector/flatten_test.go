package collector

import (
	"reflect"
	"testing"

	"frr-control-plane/internal/model"
)

func TestFlatten(t *testing.T) {
	cases := []struct {
		name, json, selectKey string
		columns               []string
		rows                  [][]string
	}{
		{"array under a key", `{"neighbors":[{"neighborId":"10.8.0.2","state":"OPERATIONAL"}]}`, "",
			[]string{"neighborId", "state"}, [][]string{{"10.8.0.2", "OPERATIONAL"}}},
		{"map of maps of records", `{"eth0":{"172.21.0.12":{"interface":"eth0","neighbor":"172.21.0.12","holdTimeMax":105}},"lo":{}}`, "",
			[]string{"interface", "neighbor", "holdTimeMax"}, [][]string{{"eth0", "172.21.0.12", "105"}}},
		{"top-level array with nesting", `[{"vrid":10,"v4":{"status":"Master","addresses":["10.0.0.1","10.0.0.2"],"stats":{"adverTx":3}}}]`, "",
			[]string{"vrid", "v4.status", "v4.addresses", "v4.stats.adverTx"}, [][]string{{"10", "Master", "10.0.0.1, 10.0.0.2", "3"}}},
		{"selected key names the rows", `{"areas":{"0.0.0.0":{"nbrFull":1,"ifaces":2}},"routerId":"1.1.1.1"}`, "areas",
			[]string{"name", "nbrFull", "ifaces"}, [][]string{{"0.0.0.0", "1", "2"}}},
		{"scalars only", `{"totalGroups":0,"watermarkLimit":0}`, "",
			[]string{"totalGroups", "watermarkLimit"}, [][]string{{"0", "0"}}},
		{"vrf and address-family path", `{"red":{"ipv4Unicast":{"routerId":"1.1.1.1","peers":{"10.1.1.2":{"state":"Established","pfxRcd":4}}}}}`, "",
			[]string{"name", "state", "pfxRcd"}, [][]string{{"red / ipv4Unicast / 10.1.1.2", "Established", "4"}}},
		{"empty", `{}`, "", []string{}, [][]string{}},
	}
	for _, c := range cases {
		columns, rows, err := Flatten([]byte(c.json), c.selectKey)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if len(columns) == 0 && len(c.columns) == 0 {
			continue
		}
		if !reflect.DeepEqual(columns, c.columns) || !reflect.DeepEqual(rows, c.rows) {
			t.Errorf("%s:\n columns %v want %v\n rows    %v want %v", c.name, columns, c.columns, rows, c.rows)
		}
	}
}

func TestFlattenRejectsText(t *testing.T) {
	if _, _, err := Flatten([]byte("EIGRP neighbors for AS(1)"), ""); err == nil {
		t.Fatal("plain text is not JSON")
	}
}

func TestFlattenRealEVPNOutput(t *testing.T) {
	columns, rows, err := Flatten(read(t, "evpn-vni.json"), "")
	if err != nil || len(rows) != 1 || columns[0] != "vni" || rows[0][0] != "10" {
		t.Fatalf("vni: columns=%v rows=%v err=%v", columns, rows, err)
	}
	if rows[0][len(rows[0])-1] != "10.9.9.2" {
		t.Fatalf("remote VTEPs should be listed: %v", rows[0])
	}

	columns, rows, err = Flatten(read(t, "evpn-summary.json"), "peers")
	if err != nil || len(rows) != 1 || columns[0] != "name" || rows[0][0] != "10.9.9.2" {
		t.Fatalf("peers: columns=%v rows=%v err=%v", columns, rows, err)
	}
}

func TestOSPFNeighborsInVRFBecomeSessions(t *testing.T) {
	source := tableSource{protocol: "OSPF", skipPrefix: "default /", session: &model.SessionShape{State: "nbrState", Up: []string{"Full*"}}}
	table, ok := buildTable(source, read(t, "ospf-vrf-neighbors.json"))
	if !ok {
		t.Fatal("no table")
	}
	sessions := table.Sessions()
	if len(sessions) != 1 || sessions[0].State != "Full/DR" || !sessions[0].Up {
		t.Fatalf("sessions = %+v", sessions)
	}
	if !stateIsUp("Full/DR") || stateIsUp("2-Way/DROther") {
		t.Fatal("Full* must match every Full state and nothing else")
	}
}

func stateIsUp(state string) bool {
	table := model.Table{Columns: []string{"s"}, Rows: [][]string{{state}}, Session: &model.SessionShape{State: "s", Up: []string{"Full*"}}}
	return table.Sessions()[0].Up
}
