package execution

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/open-nv/opennv-validation/backend/internal/model"
)

type Request struct {
	APIVersion        string         `json:"apiVersion"`
	RequestID         string         `json:"requestId"`
	RunID             string         `json:"runId"`
	Mode              string         `json:"mode"`
	InventoryRevision string         `json:"inventoryRevision"`
	PackRevision      string         `json:"packRevision"`
	Devices           []model.Device `json:"devices"`
	Commands          []string       `json:"commands"`
	Concurrency       int            `json:"concurrency"`
	TimeoutSeconds    int            `json:"timeoutSeconds"`
	CredentialRef     string         `json:"credentialRef,omitempty"`
}
type Backend interface {
	Execute(context.Context, Request) ([]model.TaskResult, error)
}

type HTTP struct {
	URL    string
	Client *http.Client
	Token  string
}

func (h *HTTP) Execute(ctx context.Context, request Request) ([]model.TaskResult, error) {
	body, _ := json.Marshal(request)
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(h.URL, "/")+"/v1/execution/render", bytes.NewReader(body))
	if e != nil {
		return nil, e
	}
	req.Header.Set("Content-Type", "application/json")
	if h.Token != "" {
		req.Header.Set("Authorization", "Bearer "+h.Token)
	}
	client := h.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Minute}
	}
	resp, e := client.Do(req)
	if e != nil {
		return nil, e
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("execution backend returned %s: %s", resp.Status, strings.TrimSpace(string(raw)))
	}
	var envelope struct {
		Results []model.TaskResult `json:"results"`
	}
	if e = json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(&envelope); e != nil {
		return nil, e
	}
	return envelope.Results, nil
}

type Demo struct{}

func (Demo) Execute(_ context.Context, request Request) ([]model.TaskResult, error) {
	results := make([]model.TaskResult, 0, len(request.Devices)*len(request.Commands))
	now := time.Now().UTC()
	for _, d := range request.Devices {
		for _, command := range request.Commands {
			sum := sha256.Sum256([]byte(request.RunID + "\x00" + d.ID + "\x00" + command))
			taskID := "task_" + hex.EncodeToString(sum[:8])
			parsed := map[string]any{"hostname": d.Name, "platform": d.Platform, "version": d.OSVersion, "status": "up", "healthy": true, "neighbor_count": 2, "uptime_seconds": int(sum[0]) * 86400}
			output := fmt.Sprintf("OpenNV synthetic output\nDevice: %s\nPlatform: %s\nCommand: %s\nVersion: %s\nStatus: up\n", d.Name, d.Platform, command, d.OSVersion)
			results = append(results, model.TaskResult{RunID: request.RunID, TaskID: taskID, DeviceID: d.ID, DeviceName: d.Name, Platform: d.Platform, Command: command, State: "succeeded", Output: output, Parsed: parsed, StartedAt: now, FinishedAt: now.Add(time.Duration(5+int(sum[1])%25) * time.Millisecond), Attempt: 1, Backend: "demo", Synthetic: true})
		}
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].DeviceName == results[j].DeviceName {
			return results[i].Command < results[j].Command
		}
		return results[i].DeviceName < results[j].DeviceName
	})
	return results, nil
}
