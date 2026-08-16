package repository

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/open-nv/opennv-validation/backend/internal/packs"
)

const maxReloadResponseBytes = 1 << 20

// ReloadClient publishes one complete, content-addressed OutputFSM snapshot to
// an independent executor. CliSynth and the Nornir executor deliberately share
// this wire contract, but use separate high-entropy credentials.
type ReloadClient struct {
	Name   string
	URL    string
	Token  string
	Client *http.Client
}

type reloadBundle struct {
	APIVersion    string                    `json:"apiVersion"`
	Kind          string                    `json:"kind"`
	Revision      string                    `json:"revision"`
	Complete      bool                      `json:"complete"`
	ExpectedCount int                       `json:"expectedCount"`
	Digest        string                    `json:"digest"`
	Definitions   []packs.OutputFSMDocument `json:"definitions"`
}

type reloadResponse struct {
	APIVersion string `json:"apiVersion"`
	Revision   string `json:"revision"`
	Count      int    `json:"count"`
	Digest     string `json:"digest"`
}

func (c *ReloadClient) Push(ctx context.Context, revision string, documents []packs.OutputFSMDocument) error {
	if c == nil || strings.TrimSpace(c.URL) == "" {
		return nil
	}
	name := c.Name
	if name == "" {
		name = "definition executor"
	}
	if err := validateServiceToken(c.Token); err != nil {
		return fmt.Errorf("%s reload credential: %w", name, err)
	}
	if revision == "" || len(revision) > 256 || strings.TrimSpace(revision) != revision {
		return fmt.Errorf("%s reload revision is invalid", name)
	}
	if len(documents) == 0 || len(documents) > 100000 {
		return fmt.Errorf("%s reload requires 1-100000 definitions", name)
	}
	digest := reloadDigest(documents)
	payload, err := json.Marshal(reloadBundle{
		APIVersion:    "clisynth.opennv.io/v1alpha1",
		Kind:          "OutputFSMBundle",
		Revision:      revision,
		Complete:      true,
		ExpectedCount: len(documents),
		Digest:        digest,
		Definitions:   documents,
	})
	if err != nil {
		return fmt.Errorf("encode %s reload bundle: %w", name, err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPut, c.URL, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("build %s reload request: %w", name, err)
	}
	request.Header.Set("Authorization", "Bearer "+c.Token)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	client := c.Client
	if client == nil {
		client = &http.Client{Timeout: 90 * time.Second}
	}
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("%s reload request: %w", name, err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxReloadResponseBytes+1))
	if err != nil {
		return fmt.Errorf("read %s reload response: %w", name, err)
	}
	if len(raw) > maxReloadResponseBytes {
		return fmt.Errorf("%s reload response exceeds 1 MiB", name)
	}
	if response.StatusCode/100 != 2 {
		message := strings.TrimSpace(string(raw))
		if len(message) > 512 {
			message = message[:512]
		}
		return fmt.Errorf("%s rejected reload with %s: %s", name, response.Status, message)
	}
	var result reloadResponse
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&result); err != nil {
		return fmt.Errorf("decode %s reload response: %w", name, err)
	}
	if result.APIVersion != "clisynth.opennv.io/v1alpha1" || result.Revision != revision || result.Count != len(documents) || result.Digest != digest {
		return fmt.Errorf("%s reload acknowledgement did not match the requested snapshot", name)
	}
	return nil
}

func validateServiceToken(token string) error {
	if len(token) < 32 || len(token) > 4096 {
		return fmt.Errorf("token must contain between 32 and 4096 bytes")
	}
	for _, value := range []byte(token) {
		if value < 0x21 || value > 0x7e {
			return fmt.Errorf("token must contain visible ASCII without whitespace")
		}
	}
	return nil
}

func reloadDigest(documents []packs.OutputFSMDocument) string {
	sorted := append([]packs.OutputFSMDocument(nil), documents...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Source < sorted[j].Source })
	hash := sha256.New()
	var length [8]byte
	for _, document := range sorted {
		binary.BigEndian.PutUint64(length[:], uint64(len([]byte(document.Source))))
		_, _ = hash.Write(length[:])
		_, _ = hash.Write([]byte(document.Source))
		binary.BigEndian.PutUint64(length[:], uint64(len([]byte(document.YAML))))
		_, _ = hash.Write(length[:])
		_, _ = hash.Write([]byte(document.YAML))
	}
	return "sha256:" + hex.EncodeToString(hash.Sum(nil))
}
