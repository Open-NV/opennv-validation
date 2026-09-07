package model

import "time"

var SupportedPlatforms = []string{
	"cisco_ios", "cisco_iosxe", "cisco_nxos", "cisco_iosxr",
	"arista_eos", "juniper_junos", "f5_tmos", "citrix_adc",
}

type Device struct {
	ID                string         `json:"id" bson:"id"`
	Name              string         `json:"name" bson:"name"`
	Platform          string         `json:"platform" bson:"platform"`
	ManagementAddress string         `json:"managementAddress" bson:"managementAddress"`
	Role              string         `json:"role" bson:"role"`
	Site              string         `json:"site" bson:"site"`
	Status            string         `json:"status" bson:"status"`
	OSVersion         string         `json:"osVersion,omitempty" bson:"osVersion,omitempty"`
	ImageFile         string         `json:"imageFile,omitempty" bson:"imageFile,omitempty"`
	Vendor            string         `json:"vendor,omitempty" bson:"vendor,omitempty"`
	Model             string         `json:"model,omitempty" bson:"model,omitempty"`
	Serial            string         `json:"serial,omitempty" bson:"serial,omitempty"`
	Tags              []string       `json:"tags,omitempty" bson:"tags,omitempty"`
	CustomFields      map[string]any `json:"customFields,omitempty" bson:"customFields,omitempty"`
}

type Selector struct {
	All   []Selector `json:"all,omitempty" bson:"all,omitempty"`
	Any   []Selector `json:"any,omitempty" bson:"any,omitempty"`
	Not   *Selector  `json:"not,omitempty" bson:"not,omitempty"`
	Field string     `json:"field,omitempty" bson:"field,omitempty"`
	Op    string     `json:"op,omitempty" bson:"op,omitempty"`
	Value any        `json:"value,omitempty" bson:"value,omitempty"`
}

type RunRequest struct {
	Kind              string            `json:"kind"`
	Mode              string            `json:"mode"`
	Name              string            `json:"name,omitempty"`
	Selector          Selector          `json:"selector"`
	Commands          []string          `json:"commands,omitempty"`
	Suite             string            `json:"suite,omitempty"`
	BaselineRun       string            `json:"baselineRun,omitempty"`
	InventorySnapshot string            `json:"inventorySnapshot,omitempty"`
	Concurrency       int               `json:"concurrency,omitempty"`
	TimeoutSeconds    int               `json:"timeoutSeconds,omitempty"`
	CredentialRef     string            `json:"credentialRef,omitempty"`
	Labels            map[string]string `json:"labels,omitempty"`
}

type Run struct {
	ID                string            `json:"id" bson:"id"`
	IdempotencyKey    string            `json:"-" bson:"idempotencyKey"`
	Kind              string            `json:"kind" bson:"kind"`
	Mode              string            `json:"mode" bson:"mode"`
	Name              string            `json:"name" bson:"name"`
	State             string            `json:"state" bson:"state"`
	Selector          Selector          `json:"selector" bson:"selector"`
	Commands          []string          `json:"commands,omitempty" bson:"commands,omitempty"`
	Suite             string            `json:"suite,omitempty" bson:"suite,omitempty"`
	BaselineRun       string            `json:"baselineRun,omitempty" bson:"baselineRun,omitempty"`
	InventorySnapshot string            `json:"inventorySnapshot" bson:"inventorySnapshot"`
	RevisionLock      map[string]string `json:"revisionLock" bson:"revisionLock"`
	Labels            map[string]string `json:"labels,omitempty" bson:"labels,omitempty"`
	CredentialRef     string            `json:"-" bson:"credentialRef,omitempty"`
	TargetCount       int               `json:"targetCount" bson:"targetCount"`
	TaskCount         int               `json:"taskCount" bson:"taskCount"`
	CompletedCount    int               `json:"completedCount" bson:"completedCount"`
	PassedCount       int               `json:"passedCount" bson:"passedCount"`
	FailedCount       int               `json:"failedCount" bson:"failedCount"`
	ErrorCount        int               `json:"errorCount" bson:"errorCount"`
	UnknownCount      int               `json:"unknownCount" bson:"unknownCount"`
	UnsupportedCount  int               `json:"unsupportedCount" bson:"unsupportedCount"`
	SkippedCount      int               `json:"skippedCount" bson:"skippedCount"`
	Error             string            `json:"error,omitempty" bson:"error,omitempty"`
	CreatedAt         time.Time         `json:"createdAt" bson:"createdAt"`
	StartedAt         *time.Time        `json:"startedAt,omitempty" bson:"startedAt,omitempty"`
	FinishedAt        *time.Time        `json:"finishedAt,omitempty" bson:"finishedAt,omitempty"`
}

type TaskResult struct {
	RunID      string         `json:"runId" bson:"runId"`
	TaskID     string         `json:"taskId" bson:"taskId"`
	DeviceID   string         `json:"deviceId" bson:"deviceId"`
	DeviceName string         `json:"deviceName" bson:"deviceName"`
	Platform   string         `json:"platform" bson:"platform"`
	Command    string         `json:"command" bson:"command"`
	State      string         `json:"state" bson:"state"`
	Output     string         `json:"output,omitempty" bson:"output,omitempty"`
	Parsed     map[string]any `json:"parsed,omitempty" bson:"parsed,omitempty"`
	// Baseline is an optional, normalized observation captured before the current
	// command result. It is deliberately data-only: validation never executes
	// code from either observation.
	Baseline   map[string]any `json:"baseline,omitempty" bson:"baseline,omitempty"`
	Error      *ResultError   `json:"error,omitempty" bson:"error,omitempty"`
	StartedAt  time.Time      `json:"startedAt" bson:"startedAt"`
	FinishedAt time.Time      `json:"finishedAt" bson:"finishedAt"`
	Attempt    int            `json:"attempt" bson:"attempt"`
	Backend    string         `json:"backend" bson:"backend"`
	Synthetic  bool           `json:"synthetic" bson:"synthetic"`
	Validation *Outcome       `json:"validation,omitempty" bson:"validation,omitempty"`
}

type ResultError struct {
	Code      string `json:"code" bson:"code"`
	Message   string `json:"message" bson:"message"`
	Retryable bool   `json:"retryable" bson:"retryable"`
}

type Snapshot struct {
	ID          string    `json:"id" bson:"id"`
	Source      string    `json:"source" bson:"source"`
	Revision    string    `json:"revision" bson:"revision"`
	DeviceCount int       `json:"deviceCount" bson:"deviceCount"`
	Quality     string    `json:"quality" bson:"quality"`
	CreatedAt   time.Time `json:"createdAt" bson:"createdAt"`
}

type Check struct {
	ID               string     `json:"id"`
	Name             string     `json:"name"`
	Command          string     `json:"command"`
	Mode             string     `json:"mode,omitempty"`
	Path             string     `json:"path,omitempty"`
	Assert           string     `json:"assert"`
	Expected         any        `json:"expected,omitempty"`
	TolerancePercent float64    `json:"tolerancePercent,omitempty"`
	EmptyPolicy      string     `json:"emptyPolicy,omitempty"`
	Severity         string     `json:"severity,omitempty"`
	Script           string     `json:"script,omitempty"`
	Condition        *Condition `json:"condition,omitempty"`
}

type Condition struct {
	All       []Condition `json:"all,omitempty" yaml:"all,omitempty"`
	Any       []Condition `json:"any,omitempty" yaml:"any,omitempty"`
	Not       *Condition  `json:"not,omitempty" yaml:"not,omitempty"`
	Assertion *Assertion  `json:"assertion,omitempty" yaml:"assertion,omitempty"`
	Exact     *Exact      `json:"exact,omitempty" yaml:"exact,omitempty"`
	Diff      *Diff       `json:"diff,omitempty" yaml:"diff,omitempty"`
	Deviation *Deviation  `json:"deviation,omitempty" yaml:"deviation,omitempty"`
	Custom    *Custom     `json:"custom,omitempty" yaml:"custom,omitempty"`
}

type Assertion struct {
	Path     string `json:"path" yaml:"path"`
	Operator string `json:"operator" yaml:"operator"`
	Expected any    `json:"expected" yaml:"expected"`
	Message  string `json:"message,omitempty" yaml:"message,omitempty"`
}

// Exact compares one value in the current observation with a literal expected
// value. It is the explicit standalone/exact form of an equality assertion.
type Exact struct {
	Path     string `json:"path" yaml:"path"`
	Expected any    `json:"expected" yaml:"expected"`
	Message  string `json:"message,omitempty" yaml:"message,omitempty"`
}

// Diff compares the same logical value in a baseline and current observation.
// BaselinePath defaults to Path. Supported operators are unchanged, changed,
// increased, decreased, not_increased, and not_decreased.
type Diff struct {
	Path         string `json:"path" yaml:"path"`
	BaselinePath string `json:"baselinePath,omitempty" yaml:"baseline_path,omitempty"`
	Operator     string `json:"operator" yaml:"operator"`
	Message      string `json:"message,omitempty" yaml:"message,omitempty"`
}

// Deviation evaluates the percentage change from a baseline numeric value to
// the current numeric value. TolerancePercent is always a non-negative bound.
type Deviation struct {
	Path             string  `json:"path" yaml:"path"`
	BaselinePath     string  `json:"baselinePath,omitempty" yaml:"baseline_path,omitempty"`
	Operator         string  `json:"operator" yaml:"operator"`
	TolerancePercent float64 `json:"tolerancePercent" yaml:"tolerance_percent"`
	Message          string  `json:"message,omitempty" yaml:"message,omitempty"`
}

// Custom is a bounded Starlark expression. Inputs are normalized result paths
// projected into the current (and, when requested, baseline) dictionaries.
// No I/O, module loading, function calls, loops, or arbitrary Python is exposed.
type Custom struct {
	Inputs           []string `json:"inputs" yaml:"inputs"`
	Script           string   `json:"script" yaml:"script"`
	RequiresBaseline bool     `json:"requiresBaseline,omitempty" yaml:"requires_baseline,omitempty"`
	Message          string   `json:"message,omitempty" yaml:"message,omitempty"`
}

type Suite struct {
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Description string   `json:"description"`
	Platforms   []string `json:"platforms"`
	Checks      []Check  `json:"checks"`
}

type Outcome struct {
	CheckID  string `json:"checkId" bson:"checkId"`
	State    string `json:"state" bson:"state"`
	Message  string `json:"message" bson:"message"`
	Severity string `json:"severity" bson:"severity"`
	Expected any    `json:"expected,omitempty" bson:"expected,omitempty"`
	Actual   any    `json:"actual,omitempty" bson:"actual,omitempty"`
}

type Repository struct {
	ID        string     `json:"id" bson:"id"`
	Name      string     `json:"name" bson:"name"`
	URL       string     `json:"url" bson:"url"`
	Kind      string     `json:"kind" bson:"kind"`
	Branch    string     `json:"branch" bson:"branch"`
	Revision  string     `json:"revision" bson:"revision"`
	State     string     `json:"state" bson:"state"`
	LastSync  *time.Time `json:"lastSync,omitempty" bson:"lastSync,omitempty"`
	CreatedAt time.Time  `json:"createdAt" bson:"createdAt"`
}

type InventorySource struct {
	ID             string            `json:"id" bson:"id"`
	Name           string            `json:"name" bson:"name"`
	Kind           string            `json:"kind" bson:"kind"`
	Endpoint       string            `json:"endpoint" bson:"endpoint"`
	Query          string            `json:"query" bson:"query"`
	Variables      map[string]any    `json:"variables,omitempty" bson:"variables,omitempty"`
	DataPath       string            `json:"dataPath" bson:"dataPath"`
	FieldMappings  map[string]string `json:"fieldMappings" bson:"fieldMappings"`
	CustomMappings map[string]string `json:"customMappings,omitempty" bson:"customMappings,omitempty"`
	AuthRef        string            `json:"authRef,omitempty" bson:"authRef,omitempty"`
	AuthScheme     string            `json:"authScheme,omitempty" bson:"authScheme,omitempty"`
	State          string            `json:"state" bson:"state"`
	LastError      string            `json:"lastError,omitempty" bson:"lastError,omitempty"`
	LastSync       *time.Time        `json:"lastSync,omitempty" bson:"lastSync,omitempty"`
	CreatedAt      time.Time         `json:"createdAt" bson:"createdAt"`
}

type InventorySyncReport struct {
	SourceID   string    `json:"sourceId"`
	SnapshotID string    `json:"snapshotId"`
	Devices    int       `json:"devices"`
	Warnings   []string  `json:"warnings"`
	SyncedAt   time.Time `json:"syncedAt"`
}
