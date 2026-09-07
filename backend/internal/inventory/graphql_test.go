package inventory

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/open-nv/opennv-validation/backend/internal/model"
	"github.com/open-nv/opennv-validation/backend/internal/store"
)

func TestGraphQLSync(t *testing.T) {
	t.Setenv("OPENNV_SOURCE_NETBOX_TOKEN", "test-token")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			t.Errorf("method=%s", r.Method)
		}
		if got := r.Header.Get("Authorization"); got != "Token test-token" {
			t.Errorf("Authorization=%q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"devices":[{"id":"1","name":"edge-01","platform":{"slug":"ios-xe"},"primary_ip4":{"address":"192.0.2.10/32"},"role":{"slug":"edge"},"site":{"slug":"dfw"},"status":{"value":"active"},"version":"17.9.5","cf":{"region":"central"}}]}}`))
	}))
	defer server.Close()
	memory := store.NewMemory(nil, nil)
	service := &Service{Store: memory, AllowLocalhost: true}
	source := model.InventorySource{Name: "NetBox lab", Kind: "netbox", Endpoint: server.URL, Query: "query { devices { id } }", DataPath: "data.devices", FieldMappings: map[string]string{"id": "id", "name": "name", "platform": "platform.slug", "managementAddress": "primary_ip4.address", "role": "role.slug", "site": "site.slug", "status": "status.value", "osVersion": "version"}, CustomMappings: map[string]string{"region": "cf.region"}, AuthRef: "env://NETBOX"}
	if err := service.SaveSource(context.Background(), source); err != nil {
		t.Fatal(err)
	}
	sources, _ := memory.ListInventorySources(context.Background())
	report, err := service.Sync(context.Background(), sources[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if report.Devices != 1 {
		t.Fatalf("devices=%d", report.Devices)
	}
	devices, _ := memory.ListDevices(context.Background())
	if devices[0].Platform != "cisco_iosxe" || devices[0].ManagementAddress != "192.0.2.10" || devices[0].CustomFields["region"] != "central" {
		t.Fatalf("device=%#v", devices[0])
	}
}

func TestBearerAuthenticationCanBeSelected(t *testing.T) {
	t.Setenv("OPENNV_SOURCE_GATEWAY_TOKEN", "gateway-token")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer gateway-token" {
			t.Errorf("Authorization=%q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"devices":[]}}`))
	}))
	defer server.Close()
	memory := store.NewMemory(nil, nil)
	service := &Service{Store: memory, AllowLocalhost: true}
	source := model.InventorySource{Name: "Gateway", Kind: "nautobot", Endpoint: server.URL, Query: "query { devices { id } }", DataPath: "data.devices", FieldMappings: map[string]string{"id": "id", "name": "name", "platform": "platform", "managementAddress": "ip", "role": "role", "site": "site", "status": "status"}, AuthRef: "env://GATEWAY", AuthScheme: "bearer"}
	if err := service.SaveSource(context.Background(), source); err != nil {
		t.Fatal(err)
	}
	sources, _ := memory.ListInventorySources(context.Background())
	if _, err := service.Sync(context.Background(), sources[0].ID); err != nil {
		t.Fatal(err)
	}
}

func TestRejectsInsecureRemoteEndpoint(t *testing.T) {
	memory := store.NewMemory(nil, nil)
	service := &Service{Store: memory, AllowedHosts: []string{"example.com"}}
	source := model.InventorySource{Name: "bad", Kind: "netbox", Endpoint: "http://example.com/graphql", Query: "query { devices { id } }", FieldMappings: map[string]string{"id": "id", "name": "name", "platform": "platform", "managementAddress": "ip", "role": "role", "site": "site", "status": "status"}}
	if err := service.SaveSource(context.Background(), source); err == nil {
		t.Fatal("expected endpoint rejection")
	}
}

func TestRejectsUnapprovedHostAndWriteOperation(t *testing.T) {
	memory := store.NewMemory(nil, nil)
	service := &Service{Store: memory, AllowedHosts: []string{"inventory.example.com"}}
	base := model.InventorySource{Name: "inventory", Kind: "netbox", Endpoint: "https://evil.example/graphql", Query: "query { devices { id } }", FieldMappings: map[string]string{"id": "id", "name": "name", "platform": "platform", "managementAddress": "ip", "role": "role", "site": "site", "status": "status"}}
	if err := service.SaveSource(context.Background(), base); err == nil {
		t.Fatal("expected host allowlist rejection")
	}
	base.Endpoint = "https://inventory.example.com/graphql"
	base.Query = `mutation UpdateDevice { update_device(id: "1") { id } }`
	if err := service.SaveSource(context.Background(), base); err == nil {
		t.Fatal("expected GraphQL mutation rejection")
	}
	base.Query = `query { devices(filter: "mutation is text") { id } } # subscription comment`
	if err := service.SaveSource(context.Background(), base); err != nil {
		t.Fatalf("read-only query was rejected: %v", err)
	}
}
