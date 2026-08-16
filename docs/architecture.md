# Architecture

## Repository boundary

`opennv-validation` owns orchestration, persisted evidence, the operator API and
console, and the real-device execution adapter. It consumes versioned contracts
from sibling OpenNV repositories; it does not duplicate their source of truth.

```mermaid
flowchart LR
    User["Operator or API client"] --> API["Go control plane"]
    UI["React console"] --> API
    Inventory["Nautobot / NetBox GraphQL"] --> API
    Git["Reviewed Git repositories"] --> API
    API --> Mongo["MongoDB snapshots and evidence"]
    API --> Scheduler["Run scheduler"]
    Scheduler --> Real["Nornir executor"]
    Scheduler --> Synthetic["CliSynth"]
    Real --> Devices["Managed network devices"]
    Git --> Packs["OutputFSM and validation packs"]
    API --> Packs
    API --> UI
```

CliSynth and both pack catalogs remain independent projects. A user can deploy
validation with only the real executor, use CliSynth on its own for automation
development, or integrate both through the shared execution and OutputFSM
bundle contracts.

## Control-plane responsibilities

The Go API is authoritative for:

- immutable inventory snapshots and revision selection;
- repository configuration, safe checkout, validation, and atomic activation;
- selector evaluation and suite/platform applicability;
- run lifecycle, cancellation, task cardinality, result persistence, and
  pagination;
- validation evaluation and baseline-aware policy modes; and
- bearer-role enforcement for viewer, operator, and administrator routes.

MongoDB is the persistent store. With no `MONGODB_URI`, the server uses an
ephemeral in-memory demo store and must not be treated as durable.

## Data-plane responsibilities

The Python executor receives an immutable inventory shard and exact command
list. It builds request-local Nornir inventory, resolves credentials from
environment references, admits only platform commands in the active OutputFSM
registry, connects with Scrapli or Netmiko, and reverse-parses successful output
into normalized evidence. It never accepts raw credentials or arbitrary
commands in a request.

CliSynth implements the same execution-backend contract for `emulated` runs.
Its evidence is synthetic and is always labeled as such. The control plane does
not silently substitute it for a failed real backend.

## GitOps activation

Repository sync is a candidate-to-active transaction:

1. Clone a configured HTTPS repository into a bounded cache.
2. resolve the immutable commit and validate every relevant file;
3. for OutputFSM, publish one complete count- and digest-addressed bundle to
   configured data planes;
4. atomically replace the API's in-memory catalog only after downstream
   activation succeeds; and
5. record the active revision used by subsequent runs.

A partial or invalid bundle must not become active. Every run records inventory
and pack revisions so later evidence can be interpreted against the inputs that
actually produced it.

## Execution lifecycle

```mermaid
sequenceDiagram
    participant C as Client
    participant A as Control plane
    participant S as Snapshot store
    participant D as Data plane
    C->>A: Create run with selector and mode
    A->>S: Resolve immutable inventory snapshot
    A->>A: Intersect suite platforms and expand tasks
    A->>D: Send bounded device-command shard
    D-->>A: One result per expected task
    A->>A: Reject cardinality mismatch; evaluate checks
    A->>S: Persist raw, parsed, validation, and lineage evidence
    C->>A: Page run results
    A-->>C: Persisted evidence only
```

## Trust boundaries and invariants

- Production API routes require bearer authentication. Demo mode is explicit
  and still does not grant anonymous administrative writes.
- Inventory and repository destinations use HTTPS host allowlists; query and
  clone inputs are bounded and validated.
- Repository documents are configuration, not trusted executable code.
  Starlark-like validation processing is a deliberately bounded expression
  surface without host filesystem, network, imports, or arbitrary Python.
- Real command execution uses a separate token and credential resolver. SSH
  host-key validation is on by default.
- Raw device output can contain sensitive information. Apply access controls,
  retention policy, encryption, and redaction appropriate to the environment.
- Synthetic evidence, demo values, and unavailable integrations remain visibly
  distinguishable from live evidence in the API and UI.

## Scaling model

Selectors reduce an immutable inventory snapshot to a target set; the scheduler
then partitions device-command tasks into bounded data-plane requests. Stateless
API and worker replicas, a durable work queue, backpressure, rate limits per
site/platform, and partitioned evidence storage are the intended path to large
deployments. Those distributed scheduler and queue capabilities are not implied
by the current single-process development configuration.

Performance acceptance must measure end-to-end completion, error distribution,
connection limits, data-plane memory, MongoDB write throughput, and cancellation
behavior—not only template rendering speed.
