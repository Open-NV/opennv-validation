package repository

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/open-nv/opennv-validation/backend/internal/packs"
)

func TestReloadClientPublishesCompleteVerifiedBundle(t *testing.T) {
	documents := []packs.OutputFSMDocument{
		{Source: "packs/cisco_ios/commands/show_version.yaml", YAML: "kind: OutputFSM\n"},
		{Source: "packs/arista_eos/commands/show_version.yaml", YAML: "kind: OutputFSM\n"},
	}
	token := "reload-token-that-is-at-least-thirty-two-bytes"
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPut || request.URL.Path != "/v1/admin/definitions" {
			t.Fatalf("unexpected request %s %s", request.Method, request.URL.Path)
		}
		if request.Header.Get("Authorization") != "Bearer "+token {
			t.Fatal("missing reload authorization")
		}
		var bundle reloadBundle
		decoder := json.NewDecoder(request.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&bundle); err != nil {
			t.Fatal(err)
		}
		if !bundle.Complete || bundle.ExpectedCount != 2 || bundle.Digest != reloadDigest(documents) {
			t.Fatalf("invalid bundle: %#v", bundle)
		}
		_ = json.NewEncoder(writer).Encode(reloadResponse{
			APIVersion: "clisynth.opennv.io/v1alpha1",
			Revision:   bundle.Revision,
			Count:      bundle.ExpectedCount,
			Digest:     bundle.Digest,
		})
	}))
	defer server.Close()

	client := &ReloadClient{Name: "test executor", URL: server.URL + "/v1/admin/definitions", Token: token}
	if err := client.Push(context.Background(), "0123456789abcdef", documents); err != nil {
		t.Fatal(err)
	}
}

func TestReloadClientFailsClosedOnBadAcknowledgement(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(writer).Encode(reloadResponse{
			APIVersion: "clisynth.opennv.io/v1alpha1",
			Revision:   "wrong",
			Count:      1,
			Digest:     "sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff",
		})
	}))
	defer server.Close()
	client := &ReloadClient{
		URL:   server.URL,
		Token: "reload-token-that-is-at-least-thirty-two-bytes",
	}
	err := client.Push(context.Background(), "expected", []packs.OutputFSMDocument{{Source: "packs/cisco_ios/commands/show_version.yaml", YAML: "kind: OutputFSM\n"}})
	if err == nil {
		t.Fatal("expected mismatched acknowledgement rejection")
	}
}

func TestReloadClientRejectsWeakCredentialBeforeNetwork(t *testing.T) {
	client := &ReloadClient{URL: "http://127.0.0.1:1", Token: "short"}
	err := client.Push(context.Background(), "revision", []packs.OutputFSMDocument{{Source: "packs/cisco_ios/commands/show_version.yaml", YAML: "kind: OutputFSM\n"}})
	if err == nil {
		t.Fatal("expected weak credential rejection")
	}
}
