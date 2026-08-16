package demo

import (
	"fmt"
	"time"

	"github.com/open-nv/opennv-validation/backend/internal/model"
)

type platformInfo struct{ Platform, Vendor, Version, Image, Model string }

func Devices() []model.Device {
	platforms := []platformInfo{
		{"cisco_ios", "Cisco", "15.9(3)M7", "c2900-universalk9-mz.SPA.159-3.M7.bin", "ISR 2901"},
		{"cisco_iosxe", "Cisco", "17.9.5", "cat9k_iosxe.17.09.05.SPA.bin", "C9500-48Y4C"},
		{"cisco_nxos", "Cisco", "10.4(3)", "nxos64-cs.10.4.3.M.bin", "N9K-C93180YC-FX3"},
		{"cisco_iosxr", "Cisco", "7.9.2", "iosxr-k9-x64-7.9.2.iso", "NCS-5501-SE"},
		{"arista_eos", "Arista", "4.32.2F", "EOS-4.32.2F.swi", "DCS-7280CR3-32P4"},
		{"juniper_junos", "Juniper", "23.4R1-S2.1", "junos-install-mx-x86-64-23.4R1-S2.1.tgz", "MX204"},
		{"f5_tmos", "F5", "17.1.1", "BIGIP-17.1.1-0.0.4.iso", "BIG-IP i5800"},
		{"citrix_adc", "Cloud Software Group", "14.1-25.53", "build-14.1-25.53_nc_64.tgz", "NetScaler MPX 8900"},
	}
	roles := []string{"core", "edge", "distribution", "load-balancer"}
	sites := []string{"chi-dc1", "dfw-dc1", "sjc-dc1", "lab-atx"}
	out := make([]model.Device, 0, len(platforms)*4)
	for pi, p := range platforms {
		for i := 0; i < 4; i++ {
			n := pi*4 + i + 1
			name := fmt.Sprintf("%s-%02d", short(p.Platform), i+1)
			out = append(out, model.Device{ID: fmt.Sprintf("dev-%03d", n), Name: name, Platform: p.Platform, ManagementAddress: fmt.Sprintf("192.0.2.%d", n), Role: roles[(pi+i)%len(roles)], Site: sites[i], Status: "active", OSVersion: p.Version, ImageFile: p.Image, Vendor: p.Vendor, Model: p.Model, Serial: fmt.Sprintf("SYNTH-%03d", n), Tags: []string{"demo", region(i)}, CustomFields: map[string]any{"region": region(i), "asn": 65000 + pi, "synthetic": true}})
		}
	}
	return out
}
func short(p string) string {
	m := map[string]string{"cisco_ios": "ios", "cisco_iosxe": "iosxe", "cisco_nxos": "nxos", "cisco_iosxr": "iosxr", "arista_eos": "eos", "juniper_junos": "junos", "f5_tmos": "f5", "citrix_adc": "adc"}
	return m[p]
}
func region(i int) string {
	if i%2 == 0 {
		return "us-central"
	}
	return "us-west"
}

func Repositories() []model.Repository {
	now := time.Now().UTC().Add(-2 * time.Hour)
	return []model.Repository{{ID: "repo-outputfsm", Name: "outputfsm-packs", URL: "https://github.com/open-nv/outputfsm-packs", Kind: "outputfsm", Branch: "main", Revision: "demo-local", State: "synced", LastSync: &now, CreatedAt: now}, {ID: "repo-validations", Name: "validation-packs", URL: "https://github.com/open-nv/validation-packs", Kind: "validation", Branch: "main", Revision: "demo-local", State: "synced", LastSync: &now, CreatedAt: now}}
}

func Suites() []model.Suite {
	all := append([]string(nil), model.SupportedPlatforms...)
	return []model.Suite{
		{Name: "platform-health", Version: "1.0.0", Description: "Cross-platform control-plane and availability demonstration", Platforms: all, Checks: []model.Check{{ID: "command-completed", Name: "Command completed", Command: "show version", Assert: "contains", Expected: "Status: up", Severity: "critical"}, {ID: "reported-version", Name: "Software version is present", Command: "show version", Path: "version", Assert: "not_empty", Severity: "warning"}, {ID: "device-healthy", Name: "Device health flag", Command: "show version", Path: "healthy", Assert: "equals", Expected: true, Severity: "critical"}, {ID: "neighbors-present", Name: "At least one neighbor", Command: "show neighbors", Path: "neighbor_count", Assert: "starlark", Expected: 0, Script: "result = actual > expected", Severity: "warning"}}},
		{Name: "pre-change", Version: "1.0.0", Description: "Deterministic synthetic pre-change evidence suite", Platforms: all, Checks: []model.Check{{ID: "interfaces", Name: "Interface evidence", Command: "show interfaces", Assert: "contains", Expected: "synthetic", Severity: "warning"}, {ID: "routing", Name: "Routing evidence", Command: "show route", Path: "status", Assert: "equals", Expected: "up", Severity: "critical"}}},
	}
}

func Snapshots() []model.Snapshot {
	return []model.Snapshot{{ID: "demo-v1", Source: "Built-in demo inventory", Revision: "sha256:synthetic-demo-v1", DeviceCount: len(Devices()), Quality: "reconciled", CreatedAt: time.Now().UTC().Add(-18 * time.Hour)}}
}

func CommandCatalog() map[string][]string {
	return map[string][]string{
		"cisco_ios":     {"show version", "show inventory", "show interfaces", "show ip interface brief", "show interfaces status", "show ip route", "show ip ospf neighbor", "show ip bgp summary", "show cdp neighbors detail", "show lldp neighbors detail", "show spanning-tree", "show etherchannel summary", "show vlan brief", "show mac address-table", "show processes cpu sorted", "show processes memory sorted", "show environment all", "show logging", "show clock", "show running-config | include hostname"},
		"cisco_iosxe":   {"show version", "show inventory", "show interfaces", "show ip interface brief", "show interfaces status", "show ip route", "show ip ospf neighbor", "show bgp ipv4 unicast summary", "show cdp neighbors detail", "show lldp neighbors detail", "show spanning-tree", "show etherchannel summary", "show vlan brief", "show mac address-table", "show processes cpu sorted", "show processes memory sorted", "show environment all", "show platform", "show clock", "show install summary"},
		"cisco_nxos":    {"show version", "show inventory", "show interface", "show interface brief", "show interface status", "show ip route", "show ip ospf neighbors", "show bgp ipv4 unicast summary", "show cdp neighbors detail", "show lldp neighbors detail", "show spanning-tree summary", "show port-channel summary", "show vlan brief", "show mac address-table", "show processes cpu sort", "show processes memory", "show environment", "show module", "show clock", "show vpc brief"},
		"cisco_iosxr":   {"show version", "show inventory", "show interfaces", "show interfaces brief", "show ipv4 interface brief", "show route", "show ospf neighbor", "show bgp summary", "show lldp neighbors detail", "show platform", "show redundancy", "show bundle", "show ethernet tags", "show l2vpn bridge-domain brief", "show processes cpu", "show processes memory", "show environment all", "show logging last 50", "show clock", "show install active summary"},
		"arista_eos":    {"show version", "show inventory", "show interfaces", "show interfaces status", "show ip interface brief", "show ip route summary", "show ip ospf neighbor", "show ip bgp summary", "show lldp neighbors detail", "show spanning-tree", "show port-channel summary", "show vlan", "show mac address-table", "show processes top once", "show memory", "show environment all", "show modules", "show clock", "show reload cause", "show mlag"},
		"juniper_junos": {"show version", "show chassis hardware", "show interfaces extensive", "show interfaces terse", "show route summary", "show ospf neighbor", "show bgp summary", "show lldp neighbors detail", "show spanning-tree bridge", "show lacp interfaces", "show vlans", "show ethernet-switching table", "show system processes extensive", "show system memory", "show chassis environment", "show chassis alarms", "show system alarms", "show log messages | last 50", "show system uptime", "show virtual-chassis"},
		"f5_tmos":       {"show sys version", "show sys hardware", "show net interface", "show net vlan", "show net route", "show net arp", "show net lldp-neighbors", "show ltm virtual", "show ltm pool", "show ltm pool members", "show ltm node", "show ltm monitor", "show ltm persistence", "show ltm snat", "show cm device", "show cm failover-status", "show sys cpu", "show sys memory", "show sys clock", "show sys software"},
		"citrix_adc":    {"show ns version", "show hardware", "show interface", "show vlan", "show route", "show arp", "show lldp neighbors", "show lb vserver", "show serviceGroup", "show service", "show server", "show lb monitor", "show ns ip", "show ha node", "show ha status", "show ns runningConfig", "stat cpu", "stat memory", "show ns license", "show ns time"},
	}
}
