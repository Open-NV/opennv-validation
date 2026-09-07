package inventory

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/open-nv/opennv-validation/backend/internal/model"
	"github.com/open-nv/opennv-validation/backend/internal/store"
)

var refPattern = regexp.MustCompile(`^env://([A-Za-z][A-Za-z0-9_]{0,63})$`)
var writeOperationPattern = regexp.MustCompile(`(?i)\b(mutation|subscription)\b`)
var requiredMappings = []string{"id", "name", "platform", "managementAddress", "role", "site", "status"}

type Service struct {
	Store          store.Store
	Client         *http.Client
	AllowedHosts   []string
	AllowLocalhost bool
}

func (s *Service) SaveSource(ctx context.Context, source model.InventorySource) error {
	if source.ID == "" {
		source.ID = "source-" + shortHash(source.Name+source.Endpoint)
	}
	if source.Name == "" {
		return fmt.Errorf("source name is required")
	}
	if source.Kind != "nautobot" && source.Kind != "netbox" {
		return fmt.Errorf("source kind must be nautobot or netbox")
	}
	if err := s.validateEndpoint(source.Endpoint); err != nil {
		return err
	}
	if len(source.Query) == 0 || len(source.Query) > 100000 {
		return fmt.Errorf("GraphQL query must be 1-100000 bytes")
	}
	if writeOperationPattern.MatchString(stripGraphQLLiterals(source.Query)) {
		return fmt.Errorf("GraphQL inventory source must be a read-only query")
	}
	if source.DataPath == "" {
		source.DataPath = "data.devices"
	}
	for _, key := range requiredMappings {
		if source.FieldMappings[key] == "" {
			return fmt.Errorf("field mapping %q is required", key)
		}
	}
	if source.AuthRef != "" && !refPattern.MatchString(source.AuthRef) {
		return fmt.Errorf("authRef must use env://NAME")
	}
	if source.AuthScheme == "" {
		source.AuthScheme = "token"
	}
	if source.AuthScheme != "token" && source.AuthScheme != "bearer" {
		return fmt.Errorf("authScheme must be token or bearer")
	}
	if source.CreatedAt.IsZero() {
		source.CreatedAt = time.Now().UTC()
	}
	if source.State == "" {
		source.State = "configured"
	}
	return s.Store.SaveInventorySource(ctx, source)
}

func (s *Service) Sync(ctx context.Context, id string) (model.InventorySyncReport, error) {
	source, err := s.Store.GetInventorySource(ctx, id)
	if err != nil {
		return model.InventorySyncReport{}, err
	}
	if err = s.validateEndpoint(source.Endpoint); err != nil {
		return s.fail(ctx, source, err)
	}
	body, _ := json.Marshal(map[string]any{"query": source.Query, "variables": source.Variables})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, source.Endpoint, bytes.NewReader(body))
	if err != nil {
		return model.InventorySyncReport{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if source.AuthRef != "" {
		token, err := resolveToken(source.AuthRef)
		if err != nil {
			return model.InventorySyncReport{}, err
		}
		scheme := "Token"
		if source.AuthScheme == "bearer" {
			scheme = "Bearer"
		}
		req.Header.Set("Authorization", scheme+" "+token)
	}
	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: 2 * time.Minute}
	} else {
		clone := *client
		client = &clone
	}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return fmt.Errorf("too many GraphQL redirects")
		}
		if err := s.validateEndpoint(req.URL.String()); err != nil {
			return fmt.Errorf("unsafe GraphQL redirect: %w", err)
		}
		return nil
	}
	resp, err := client.Do(req)
	if err != nil {
		return s.fail(ctx, source, fmt.Errorf("GraphQL request: %w", err))
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return s.fail(ctx, source, fmt.Errorf("GraphQL returned %s: %s", resp.Status, strings.TrimSpace(string(raw))))
	}
	var envelope map[string]any
	decoder := json.NewDecoder(io.LimitReader(resp.Body, 64<<20))
	decoder.UseNumber()
	if err = decoder.Decode(&envelope); err != nil {
		return s.fail(ctx, source, fmt.Errorf("decode GraphQL response: %w", err))
	}
	if rawErrors, ok := envelope["errors"].([]any); ok && len(rawErrors) > 0 {
		return s.fail(ctx, source, fmt.Errorf("GraphQL response contains %d errors", len(rawErrors)))
	}
	rawDevices, ok := lookup(envelope, source.DataPath)
	if !ok {
		return s.fail(ctx, source, fmt.Errorf("dataPath %q not found", source.DataPath))
	}
	rows, ok := rawDevices.([]any)
	if !ok {
		return s.fail(ctx, source, fmt.Errorf("dataPath %q is not a list", source.DataPath))
	}
	if len(rows) > 500000 {
		return s.fail(ctx, source, fmt.Errorf("source returned more than 500000 devices"))
	}
	devices := make([]model.Device, 0, len(rows))
	names := map[string]bool{}
	ids := map[string]bool{}
	warnings := []string{}
	for index, row := range rows {
		object, ok := row.(map[string]any)
		if !ok {
			return s.fail(ctx, source, fmt.Errorf("device %d is not an object", index))
		}
		device, mapWarnings, err := normalize(object, source)
		if err != nil {
			return s.fail(ctx, source, fmt.Errorf("device %d: %w", index, err))
		}
		if ids[device.ID] || names[strings.ToLower(device.Name)] {
			return s.fail(ctx, source, fmt.Errorf("duplicate device id or name at index %d", index))
		}
		ids[device.ID] = true
		names[strings.ToLower(device.Name)] = true
		warnings = append(warnings, mapWarnings...)
		devices = append(devices, device)
	}
	sort.Slice(devices, func(i, j int) bool { return devices[i].Name < devices[j].Name })
	now := time.Now().UTC()
	digest, _ := json.Marshal(devices)
	sum := sha256.Sum256(digest)
	snapshotID := "inv_" + hex.EncodeToString(sum[:12])
	snapshot := model.Snapshot{ID: snapshotID, Source: source.Name, Revision: "sha256:" + hex.EncodeToString(sum[:]), DeviceCount: len(devices), Quality: "reconciled", CreatedAt: now}
	if err = s.Store.SaveSnapshot(ctx, snapshot, devices); err != nil {
		return s.fail(ctx, source, err)
	}
	if err = s.Store.ReplaceDevices(ctx, devices); err != nil {
		return s.fail(ctx, source, err)
	}
	source.State = "synced"
	source.LastSync = &now
	source.LastError = ""
	_ = s.Store.SaveInventorySource(ctx, source)
	return model.InventorySyncReport{SourceID: source.ID, SnapshotID: snapshotID, Devices: len(devices), Warnings: unique(warnings), SyncedAt: now}, nil
}

func (s *Service) fail(ctx context.Context, source model.InventorySource, err error) (model.InventorySyncReport, error) {
	source.State = "error"
	source.LastError = err.Error()
	_ = s.Store.SaveInventorySource(ctx, source)
	return model.InventorySyncReport{}, err
}
func (s *Service) validateEndpoint(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return fmt.Errorf("invalid source endpoint")
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	local := host == "localhost" || host == "127.0.0.1" || host == "::1"
	if u.Scheme != "https" && !(u.Scheme == "http" && local && s.AllowLocalhost) {
		return fmt.Errorf("source endpoint must use HTTPS (HTTP localhost requires explicit development opt-in)")
	}
	for _, allowed := range s.AllowedHosts {
		if host == strings.ToLower(strings.TrimSuffix(strings.TrimSpace(allowed), ".")) {
			return nil
		}
	}
	if local && s.AllowLocalhost {
		return nil
	}
	return fmt.Errorf("source endpoint host is not in OPENNV_INVENTORY_ALLOWED_HOSTS")
}

// stripGraphQLLiterals removes quoted strings and comments before checking the
// operation type. This intentionally favors false rejection over accidentally
// admitting a mutation to an inventory credential.
func stripGraphQLLiterals(query string) string {
	var out strings.Builder
	inString := false
	escaped := false
	inComment := false
	for _, r := range query {
		if inComment {
			if r == '\n' {
				inComment = false
				out.WriteRune(r)
			}
			continue
		}
		if inString {
			if escaped {
				escaped = false
			} else if r == '\\' {
				escaped = true
			} else if r == '"' {
				inString = false
			}
			out.WriteRune(' ')
			continue
		}
		switch r {
		case '#':
			inComment = true
		case '"':
			inString = true
			out.WriteRune(' ')
		default:
			out.WriteRune(r)
		}
	}
	return out.String()
}
func resolveToken(ref string) (string, error) {
	match := refPattern.FindStringSubmatch(ref)
	if match == nil {
		return "", fmt.Errorf("invalid authRef")
	}
	token := os.Getenv("OPENNV_SOURCE_" + strings.ToUpper(match[1]) + "_TOKEN")
	if token == "" {
		return "", fmt.Errorf("credential reference %s is not configured", ref)
	}
	return token, nil
}
func normalize(row map[string]any, source model.InventorySource) (model.Device, []string, error) {
	value := func(key string) (any, bool) { return lookup(row, source.FieldMappings[key]) }
	required := map[string]string{}
	for _, key := range requiredMappings {
		raw, ok := value(key)
		if !ok || raw == nil || strings.TrimSpace(fmt.Sprint(raw)) == "" {
			return model.Device{}, nil, fmt.Errorf("mapped field %s is missing", key)
		}
		required[key] = fmt.Sprint(raw)
	}
	platform, ok := canonicalPlatform(required["platform"])
	if !ok {
		return model.Device{}, nil, fmt.Errorf("unsupported platform %q", required["platform"])
	}
	address, _, _ := strings.Cut(required["managementAddress"], "/")
	custom := map[string]any{}
	warnings := []string{}
	for name, path := range source.CustomMappings {
		if raw, ok := lookup(row, path); ok {
			custom[name] = raw
		} else {
			warnings = append(warnings, "custom field "+name+" was missing")
		}
	}
	optional := func(key string) string {
		raw, ok := value(key)
		if !ok || raw == nil {
			return ""
		}
		return fmt.Sprint(raw)
	}
	tags := []string{}
	if raw, ok := value("tags"); ok {
		if values, ok := raw.([]any); ok {
			for _, tag := range values {
				tags = append(tags, fmt.Sprint(tag))
			}
		}
	}
	return model.Device{ID: required["id"], Name: required["name"], Platform: platform, ManagementAddress: address, Role: required["role"], Site: required["site"], Status: required["status"], OSVersion: optional("osVersion"), ImageFile: optional("imageFile"), Vendor: optional("vendor"), Model: optional("model"), Serial: optional("serial"), Tags: tags, CustomFields: custom}, warnings, nil
}
func lookup(value any, path string) (any, bool) {
	if path == "" {
		return nil, false
	}
	current := value
	for _, part := range strings.Split(path, ".") {
		object, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = object[part]
		if !ok {
			return nil, false
		}
	}
	return current, true
}
func canonicalPlatform(value string) (string, bool) {
	normalized := strings.ToLower(strings.NewReplacer("-", "_", " ", "_").Replace(value))
	aliases := map[string]string{"ios": "cisco_ios", "cisco_ios": "cisco_ios", "iosxe": "cisco_iosxe", "ios_xe": "cisco_iosxe", "cisco_iosxe": "cisco_iosxe", "nxos": "cisco_nxos", "nx_os": "cisco_nxos", "cisco_nxos": "cisco_nxos", "iosxr": "cisco_iosxr", "ios_xr": "cisco_iosxr", "cisco_iosxr": "cisco_iosxr", "eos": "arista_eos", "arista_eos": "arista_eos", "junos": "juniper_junos", "juniper_junos": "juniper_junos", "f5": "f5_tmos", "f5_tmos": "f5_tmos", "big_ip": "f5_tmos", "citrix": "citrix_adc", "citrix_adc": "citrix_adc", "netscaler": "citrix_adc"}
	platform, ok := aliases[normalized]
	return platform, ok
}
func shortHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:8])
}
func unique(values []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, value := range values {
		if !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	sort.Strings(out)
	return out
}
