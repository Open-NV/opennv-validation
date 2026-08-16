package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/open-nv/opennv-validation/backend/internal/demo"
	"github.com/open-nv/opennv-validation/backend/internal/execution"
	"github.com/open-nv/opennv-validation/backend/internal/service"
	"github.com/open-nv/opennv-validation/backend/internal/store"
)

func testServer() (*httptest.Server, *store.Memory) {
	m := store.NewMemory(demo.Devices(), demo.Repositories())
	svc := &service.Service{Store: m, Real: execution.Demo{}, Emulated: execution.Demo{}, Suites: demo.Suites(), Snapshots: demo.Snapshots()}
	return httptest.NewServer((&Server{Service: svc, Catalog: demo.CommandCatalog(), Version: "test", DemoMode: true}).Handler()), m
}

func TestBearerAuthenticationAndRoles(t *testing.T) {
	m := store.NewMemory(demo.Devices(), demo.Repositories())
	svc := &service.Service{Store: m, Real: execution.Demo{}, Emulated: execution.Demo{}, Suites: demo.Suites(), Snapshots: demo.Snapshots()}
	server := httptest.NewServer((&Server{Service: svc, Catalog: demo.CommandCatalog(), Version: "test", ViewerToken: "viewer", OperatorToken: "operator", AdminToken: strings.Repeat("a", 32)}).Handler())
	defer server.Close()

	request := func(method, path, token, body string) *http.Response {
		req, err := http.NewRequest(method, server.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	resp := request(http.MethodGet, "/v1/platforms", "", "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous status=%d", resp.StatusCode)
	}
	resp.Body.Close()
	resp = request(http.MethodGet, "/v1/platforms", "viewer", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("viewer status=%d", resp.StatusCode)
	}
	resp.Body.Close()
	resp = request(http.MethodPost, "/v1/runs", "viewer", `{}`)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer mutation status=%d", resp.StatusCode)
	}
	resp.Body.Close()
	resp = request(http.MethodPost, "/v1/repositories", "operator", `{}`)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("operator admin status=%d", resp.StatusCode)
	}
	resp.Body.Close()
	resp = request(http.MethodPost, "/v1/repositories", strings.Repeat("a", 32), `{}`)
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("admin route status=%d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestDemoModeDisablesAdministrativeIntegrations(t *testing.T) {
	ts, _ := testServer()
	defer ts.Close()
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/inventory-sources", strings.NewReader(`{}`))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status=%d", resp.StatusCode)
	}
}
func TestAPIFlow(t *testing.T) {
	ts, m := testServer()
	defer ts.Close()
	resp, err := http.Get(ts.URL + "/v1/platforms")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("platforms: %v %v", resp, err)
	}
	resp.Body.Close()
	body := bytes.NewBufferString(`{"kind":"commands","mode":"emulated","selector":{"field":"platform","op":"eq","value":"arista_eos"},"commands":["show version"]}`)
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/runs", body)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "api-test")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 202 {
		t.Fatalf("create: status=%v err=%v", resp.Status, err)
	}
	var run struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&run)
	resp.Body.Close()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		got, _ := m.GetRun(context.Background(), run.ID)
		if got.State == "completed" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("run timeout")
}
func TestUnknownFieldsFail(t *testing.T) {
	ts, _ := testServer()
	defer ts.Close()
	body := bytes.NewBufferString(`{"kind":"commands","mode":"emulated","wat":true}`)
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/runs", body)
	req.Header.Set("Idempotency-Key", "bad")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 400 {
		t.Fatalf("status=%d", resp.StatusCode)
	}
}
