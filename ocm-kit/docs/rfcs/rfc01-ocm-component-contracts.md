# RFC01 OCM Component Contracts

- **Status:** Draft
- **Date:** 2026-06-02
- **Authors:** Niklas Voss (with brainstorming assistance from Claude)
- **Related:** existing `helmvalues` package and label convention

## 1. Problem statement

An OCM component bundles deployable artifacts — Helm charts, OCI images, manifests — but is silent about two questions that operators and tooling repeatedly need to answer:

1. **What does this package need from its target environment to work?**
   Examples: a Kubernetes version range, total fleet capacity, GPU-bearing nodes, the presence of specific CRDs (e.g. `cert-manager.io/Certificate`), the existence of an in-cluster capability (e.g. an OIDC provider, a configured `Issuer`).
2. **What does this package contribute back to the environment once installed?**
   Examples: the CRDs it installs, the in-cluster services/capabilities it makes available for other packages to depend on.

Today this information lives in READMEs, prose docs, and tribal knowledge. Operators rediscover it by trial-installing, scraping rendered manifests, or asking the package author. There is also no machine-readable way for two OCM packages to declare a dependency on each other: a workload that needs `cert-manager.io/Certificate` cannot say so in a form that an installer or a CI gate can act on.

The goal of this RFC is to add typed, declarative component contract labels to OCM component versions, and to extend `ocm-kit` so it can parse those declarations, verify them against a live cluster, and resolve them against other components' provisions.

### Use cases

1. **Pre-install gating in automation (deferred).**
   Automation uses a [live-cluster probe](#10-advanced-features-deferred) to check requirements before deciding whether to deploy.
2. **Catalog dependency check.**
   A platform maintains a curated catalog of OCM packages. The **requires** and **provides** can be discovered and used for pre-flight checks and dependency resolution.
3. **Human discovery.**
   `ocm-kit contract show <ref>` prints the typed declaration so an operator can read at a glance "this package needs cert-manager and a GPU node; it provides `foo.example.org/Bar`."
4. **UI / portal display.**
   A downstream UI (SolAr) consumes the parsed Go struct and renders a "this package needs / provides" panel in a self-service portal.

## 2. Goals and non-goals

### Goals

- A typed YAML schema for declaring **requires** and **provides** on an OCM component.
- Independently optional, signable `requires` and `provides` labels on the component version, readable without fetching a resource.
- A Go API in `ocm-kit` for parsing, validating, and verifying declarations.
- CLI subcommands for human inspection, live-cluster verification, and metadata resolution against other components.
- Hybrid verification: a requirement is satisfied if **either** a live cluster probe succeeds **or** another component's `provides` claims the capability.
- Honest distinction between three outcomes: "requirement is unmet," "probe failed so we don't know," and "no probe could evaluate this requirement" (e.g. a catalog-only run asked about `kubernetes.version`).

**First implementation.** Include the complete v1 schema and schema validation, component-label discovery, and catalog matching of API and feature requirements. Kubernetes version, cluster capacity, and per-node declarations are schema-validated but remain `Unverified`. Live-cluster verification, stricter CI exit policies, and other extensions are described under [advanced features](#10-advanced-features-deferred).

## 3. Architecture

```
                    +-----------------------------------+
                    |  OCM ComponentVersion             |
                    |  labels:                          |
                    |   - contract requires (signable)  |
                    |   - contract provides (signable)  |
                    |  resources:                       |
                    |   - helm-values-template          |
                    |   - chart, images, ...            |
                    +-----------------+-----------------+
                                      |
                                      v (read component labels)
        +-----------------------------------------------------------+
        |  ocm-kit / contract package                               |
        |                                                           |
        |   GetContract ----> typed Go struct (v1 schema)           |
        |   Verify(opts) ----> Result {satisfied,missing,errors}    |
        |     |                                                     |
        |     +-- ClusterProbe (deferred)                          |
        |     +-- CatalogProbe (other components' provides)         |
        +-----------------------------------------------------------+
                |                                  |
                v                                  v
        ocm-kit CLI subcommands             external installers
        (show / verify / resolve)           (consume library)
```

**Discovery.** Each component version may carry zero, one, or two contract labels under `component.labels` (top-level `labels` in a single-component constructor): `ext.ocm.software/component-contract.requires` and `ext.ocm.software/component-contract.provides`. Each follows the signable label envelope in [OCM ADR 0035's localization label proposal](https://github.com/open-component-model/open-component-model/blob/d70b5499ce63357486eb26d2c66e034b706be515/docs/adr/0035_flux_argocd_integrations.md#the-localization-label). Put the section object directly in `value`, without a section wrapper or payload `apiVersion` or `kind`. Do not store it in a blob or quote it as a YAML string. A missing label leaves its section empty; a present label with `value: {}` declares nothing.

```yaml
labels:
  - name: ext.ocm.software/component-contract.requires
    version: v1
    signing: true
    value:
      features:
        - capability: cert-manager.io/controller
  - name: ext.ocm.software/component-contract.provides
    version: v1
    signing: true
    value:
      features:
        - capability: example.org/application
```

**Probe composition.** Probes are tried in supplied order; the first to return `satisfied=true` wins, and its identity is recorded as the satisfaction source. Callers can pass a `CatalogProbe` or custom `Probe` implementations. The deferred `ClusterProbe` uses the same interface.

**Scope of "package".** initial version treats one ComponentVersion = one declaration. Aggregation across component references is deferred to future version.

## 4. Schema (v1)

Each label's `value` is the structured object for its section. The assembled `contract show` YAML view is shown below; the `requires` and `provides` keys are not part of the authored label values. Each section has built-in verification semantics in `ocm-kit`.

```yaml
requires:
  kubernetes:
    # semver constraint against kube-apiserver's reported version (/version).
    version: ">=1.27.0, <1.31.0"

  cluster:
    # Aggregate capacity across schedulable nodes. ocm-kit sums
    # `.status.allocatable` across nodes matching the optional `labels`
    # selector and compares against these thresholds.
    cpu: "32"
    memory: "128Gi"
    devices:
      - resource: nvidia.com/gpu
        count: 4
    labels: {}            # optional: restrict aggregation to matching nodes

  nodes:
    # Per-node scheduling constraint. Each entry asserts that at least
    # `count` nodes match ALL listed constraints (labels AND cpu AND
    # memory AND devices). Default count: 1.
    - count: 1
      cpu: "4"
      memory: "16Gi"
      devices:
        - resource: nvidia.com/gpu
          count: 1
      labels:
        node-role.kubernetes.io/worker: ""

  apis:
    # CRDs / GVKs that must be served by the cluster (api-discovery) OR
    # claimed under `provides.apis` by another component.
    - group: cert-manager.io
      kind: Certificate
      versions: ["v1"]    # any listed version present satisfies the requirement
    - group: cert-manager.io
      kind: Issuer
      versions: ["v1"]

  features:
    # An abstract capability identifier another package can claim under
    # `provides.features`. Catalog-probe only (not verifiable against a
    # live cluster generically).
    - capability: cert-manager.io/issuer
      hint: "An Issuer or ClusterIssuer must be configured for the cluster."

provides:
  apis:
    - group: foo.example.org
      kind: Bar
      versions: ["v1alpha1"]

  features:
    - capability: example.org/fizzbuzz
      # informational endpoint descriptors (not verified, just metadata)
      endpoints:
        - name: api
          port: 443
          protocol: HTTPS
```

### Section semantics

| Section | Question it answers | Verifier strategy |
|---|---|---|
| `kubernetes.version` | Is the control plane in the allowed version range? | `GET /version` |
| `cluster` | Does the fleet have enough total capacity? | `List Nodes` → filter by `labels` → sum `.status.allocatable` |
| `nodes` | Are there N concrete nodes a workload can land on? | `List Nodes` → for each entry, count matches |
| `apis` | Is GVK X served? | Discovery client; or peer `provides.apis` |
| `features` | Is opaque capability Y available? | Peer `provides.features` only |

Both `cluster` and `nodes` are needed to express different workload constraints:

- A 4-CPU pod won't schedule on a cluster with 4 × 1-CPU nodes even though aggregate CPU is 4. `cluster` alone would falsely report "satisfied."
- A horizontally scaled stateless workload (e.g. 10 × 2-CPU pods) wants total capacity, not a single fat node. `nodes: [{cpu: 20}]` would falsely demand a giant node.
- Producers declare whichever (or both) match their workload's real constraints.

### Schema validation and versioning

- Each label payload is decoded as a **strict JSON object**; unknown members, duplicate keys, and incorrect field-name casing are rejected with `ErrInvalidLabelValue`.
- Field validation runs on the assembled contract after all present labels are decoded:
  - Kubernetes version constraints are non-empty and parse as semantic-version constraints
  - Node counts are nonnegative (omitted or zero means one node); device resource names are non-empty and device counts are positive
  - CPU and memory quantity strings parse with `k8s.io/apimachinery/pkg/api/resource` and must be positive when specified
  - Device resource names and label keys are qualified names; label values follow Kubernetes label syntax
  - API `kind` and `versions` are non-empty; `group` may be empty for core Kubernetes APIs
  - `capability` strings on features are non-empty

These checks validate component content. Valid version constraints, node counts, and quantities do not establish that any cluster can meet them; those requirements remain `Unverified` during catalog resolution.

- Each label carries its own schema version in the envelope. `version` must be `v1` or omitted (OCM's implicit `v1`); other versions yield `ErrUnsupportedLabelVersion`. Strict consumers must upgrade to read new versions or fields.
- Repeating either label name yields `ErrDuplicateLabel`, even when the versions differ.
- Each present label must set `signing: true`; otherwise `GetContract` returns `ErrUnsignedContract`. No valid label can make up for an invalid one.

## 5. Worked examples

These examples show the assembled `ocm-kit contract show` view, not the label envelopes used for authoring.

### `cert-manager` (pure provider)

```yaml
requires:
  kubernetes:
    version: ">=1.25"
provides:
  apis:
    - group: cert-manager.io
      kind: Certificate
      versions: ["v1"]
    - group: cert-manager.io
      kind: Issuer
      versions: ["v1"]
    - group: cert-manager.io
      kind: ClusterIssuer
      versions: ["v1"]
  features:
    - capability: cert-manager.io/issuer
      hint: "Once installed, configure an Issuer or ClusterIssuer for your CA."
```

Allows any downstream package's `requires.apis: cert-manager.io/Certificate` to be satisfied by the catalog probe — no cluster contact required.

### GPU-bound ML inference

```yaml
requires:
  kubernetes:
    version: ">=1.28"
  cluster:
    memory: "256Gi"
    devices:
      - resource: nvidia.com/gpu
        count: 4
  nodes:
    - count: 1
      cpu: "8"
      memory: "64Gi"
      devices:
        - resource: nvidia.com/gpu
          count: 1
  features:
    - capability: nvidia.com/device-plugin
      hint: "The NVIDIA device plugin must be installed and reporting nvidia.com/gpu."
provides:
  apis:
    - group: inference.example.com
      kind: ModelDeployment
      versions: ["v1alpha1"]
```

### ARC (the project's existing example)

```yaml
requires:
  kubernetes:
    version: ">=1.27,<1.31"
  apis:
    - group: cert-manager.io
      kind: Certificate
      versions: ["v1"]
    - group: cert-manager.io
      kind: Issuer
      versions: ["v1"]
provides:
  apis:
    - group: arc.example.org
      kind: Order
      versions: ["v1alpha1"]
  features:
    - capability: example.org/arc
      endpoints:
        - name: api
          port: 443
          protocol: HTTPS
```

In a catalog that contains both `cert-manager` and `arc`, `ocm-kit contract resolve arc --against cert-manager` reports all `requires.apis` satisfied by `component:cert-manager`. The `kubernetes.version` requirement falls into `Unverified` without a `--kubeconfig` — the catalog probe returns `ErrProbeNotApplicable` for it, and no cluster probe was supplied. This is distinct from `Missing` (which would assert the cluster's version is out of range).

## 6. Go API and CLI

### Go API

A new package `contract/` next to the existing `helmvalues/`. The CLI gains a `contract` subcommand group. Both packages use `compver/` for repository access and component loading.

`GetContract` reads the contract labels directly from the OCM runtime descriptor and strictly decodes each present value into the corresponding section of a typed `ComponentContract` matching the [schema](#4-schema-v1). It validates the assembled contract, returns `ErrNotFound` if neither label is present, and does not need repository access after loading the descriptor.

```go
func GetContract(desc *descriptor.Descriptor) (*ComponentContract, error)
```

`Verify` evaluates the contract's typed requirements through caller-supplied probes. A probe reports satisfaction and its source, an unmet requirement, `ErrProbeNotApplicable` for requirement kinds it does not handle, or an error when evaluation fails.

```go
type Probe interface {
    Satisfy(ctx context.Context, req Requirement) (satisfied bool, source string, err error)
}

func Verify(ctx context.Context, c *ComponentContract, probes ...Probe) (*Result, error)
```

`CatalogProbe` matches API and feature requirements against named provider contracts. `NewCatalogProbe(providers)` returns `(*CatalogProbe, error)` and validates provider contracts before creating the probe. The [deferred `ClusterProbe`](#10-advanced-features-deferred) checks the API server version, cluster capacity, and individual nodes.

The result groups requirements into `Satisfied`, `Missing`, `Unverified`, and `Errors`. Satisfied entries include their source (for example, `cluster` or `component:<ref>`); probe errors retain the affected requirement and error.

### Error classes

The verifier surfaces four distinct outcomes for each requirement; mixing them is the most common UX failure of similar tools.

| Class | Meaning | Result field |
|---|---|---|
| **Unsatisfied** | Probe ran successfully, requirement is genuinely unmet | `Missing` |
| **Probe error** | Probe failed; the requirement's actual state is unknown | `Errors` |
| **Unverified** | No supplied probe handles this requirement kind (e.g. the catalog probe asked about `nodes`) | `Unverified` |
| **Usage error** | Caller passed bad input | (returned from `Verify`) |

The CLI exits `0` after printing a report and `1` on command errors, such as invalid input, load failures, or write failures. Missing and unverified requirements and probe errors are findings in the report; they do not change the exit code. Automation can use the YAML report to decide whether to proceed.

Probes are tried in supplied order. First `satisfied=true` wins. Otherwise the requirement is classified by what the probes returned:

- If at least one probe ran (`satisfied=false`, nil error) and none satisfied, it is `Missing`.
- If any probe returned a non-`ErrProbeNotApplicable` error and none satisfied or ran cleanly, it is recorded in `Errors` — we don't know its true state.
- If every supplied probe returned `ErrProbeNotApplicable`, no probe could evaluate the requirement; it is recorded in `Unverified`. This is distinct from `Missing` (which asserts the requirement is genuinely unmet).

### CLI

`ocm-kit contract` has two subcommands: `show` and `verify`. `resolve` is an alias for `verify`. The commands below describe the first iteration. Cluster configuration and optional CI exit policies are [deferred](#10-advanced-features-deferred).

```bash
# Print the assembled declaration as YAML, omitting zero-valued sections.
ocm-kit contract show <component-ref>

# Verify against provider components.
ocm-kit contract verify <component-ref> \
  --against COMP_REF[,COMP_REF...] \
  [--output text|yaml]
```

Today `ocm-kit <ref>` directly renders helm values. Two options under consideration (see [open questions](#9-open-questions)):

- Keep `ocm-kit <ref>` as an implicit alias for `ocm-kit helmvalues render <ref>` (preserves current users).
- Break compatibility now while the project is young and require `ocm-kit helmvalues render <ref>`.

Author recommendation: keep the alias.

## 7. Security considerations

- Component contract labels are **content, not code** — no template execution, no `exec`, no remote fetches at parse time. Unlike helm-values templates, they do not run user input through `text/template`.
- The catalog probe is purely metadata-driven (it reads other components' `provides`); it does not "trust" them in any security sense — a malicious package claiming to provide a CRD doesn't affect cluster state. The trust boundary is whoever curates the catalog of components passed to `--against`, which is the same trust boundary as installing them.
- `signing: true` includes each contract label in the OCM descriptor digest used for signing. This setting does not imply that a component signature exists or has been verified. `ocm-kit contract verify` evaluates requirements against provider claims; it does not verify OCM signatures.

## 8. Testing strategy and rollout

### Testing strategy

Unit tests cover:

- **Label discovery:** component scope only, zero, one, or two distinct contract labels; duplicate names are invalid even with different versions.
- **Label envelopes:** each present label accepts explicit or implicit `v1`, rejects other versions with `ErrUnsupportedLabelVersion`, and requires `signing: true`.
- **Decoding and validation:** strict object decoding rejects unknown or duplicate members; bad semver, quantities, or missing required fields produce validation errors with field paths.
- **`CatalogProbe`:** built from named provider contracts; assert exact match semantics (matching group + kind, version intersection).
- **`Verify` orchestration:** order-of-probes test (first-satisfier-wins), probe-error vs missing vs unverified distinction (including the all-probes-return-`ErrProbeNotApplicable` case), empty probes list returns usage error.

The digest test changes each label independently on a descriptor built from the application constructor and checks that verification fails. CLI tests check `show` against an in-process OCI registry with and without contract labels, and check that `verify` and `resolve` reject missing provider arguments. The [component contracts guide](../component-contracts.md) includes a manual CTF smoke test.

### Rollout

- **Development cutover.** Rebuild versions that stored their contract as a single label or resource using the new section labels; neither old format is read. Use fresh CTF paths for local examples. Publish a new version, and sign it again if publishing a signed component.
- **Opt-in.** Components without a contract still work with the existing Helm commands. `GetContract` returns `ErrNotFound` when neither label is present; a target or requested provider with no contract labels is a CLI error.
- **Docs.** The [component contracts guide](../component-contracts.md) shows how to author labels, build the fixtures and evaluate their contracts.

## 9. Open questions

1. **CLI compat.** Keep `ocm-kit <ref>` as an alias for `ocm-kit helmvalues render <ref>`, or break compatibility now while the project is young? *Author lean: keep the alias.*
2. **`provides.features` endpoints.** Should they be verified somehow (e.g., resolve into rendered K8s `Service` manifests in helm output), or stay purely documentation? *Verification adds a lot of complexity; documentation-only in v1 is the safer call.*
3. **Catalog source.** Should `ocm-kit` grow a "walk a registry namespace to collect provider contracts" helper, or is that a downstream concern? *Affects whether `--against` accepts a registry prefix in addition to explicit refs.*
4. **Per-node node semantics.** Currently each `nodes` entry asserts at least N nodes match ALL constraints in that entry. Should we offer an `any`/`all` switch across entries? *Author lean: keep per-entry simple; users can add multiple entries for multiple distinct node shapes.*
5. **`features.capability` identifier shape.** Currently an opaque URL-ish string. Should we move to a structured `{provider, name}` later? *v1 stays opaque to avoid locking the schema down before usage patterns emerge.*

## 10. Advanced features (deferred)

The following designs are not part of the first implementation. Flags and defaults in this section are proposals, not supported CLI behavior.

### Live-cluster and hybrid verification

`ClusterProbe` uses kubeconfig and `client-go` to check the Kubernetes version (`GET /version`), aggregate and per-node capacity (`List Nodes`), and served APIs (API discovery). A run can use the cluster, a provider catalog, or both. In a hybrid run a requirement is satisfied if either probe satisfies it; the report records the first successful source.

The kubeconfig needs at least `get` on `/version`, `list` on `Node`, and discovery access (`get` on `/apis`). Document an example RBAC `ClusterRole` for CI service accounts.

Use `client-go`'s `k8s.io/client-go/discovery/fake` and `k8s.io/client-go/kubernetes/fake` for version-in/out-of-range checks, node selectors and capacities (aggregate and per-node), and known and unknown GVKs.

### Proposed CLI options for automation

Allow `--kubeconfig`, `--against`, or both, and require at least one. The original exit-policy proposal makes unmet requirements exit `1` and adds `--fail-on-probe-error` and `--fail-on-unverified`, both defaulting to `true`. Setting either to `false` would keep the corresponding finding in the report without failing the command for it. In the first iteration, callers make those decisions from the YAML report instead.

The proposed `--format` option also included JSON for external consumers. It would offer `yaml|json` for `show` and `text|json` for `verify` (including `resolve`). The first iteration uses the formats and flags documented in [CLI](#cli).

```bash
ocm-kit contract show <component-ref> [--format yaml|json]

ocm-kit contract verify <component-ref> \
  [--kubeconfig PATH] \
  [--against COMP_REF[,COMP_REF...]] \
  [--fail-on-probe-error] \
  [--fail-on-unverified] \
  [--format text|json]
```

Illustrative hybrid report under the proposed exit policy:

```
$ ocm-kit contract verify ./arc:0.2.0 \
    --kubeconfig ~/.kube/config \
    --against ./cert-manager:1.15.0

Requirements for ghcr.io/.../arc:0.2.0

  [OK]      kubernetes.version  >=1.27.0,<1.31.0    (cluster: v1.29.4)
  [OK]      apis  cert-manager.io/Certificate/v1    (component: cert-manager:1.15.0)
  [OK]      apis  cert-manager.io/Issuer/v1         (component: cert-manager:1.15.0)
  [MISSING] nodes count=2 cpu>=4 memory>=16Gi       (cluster: 1 matching, need 2)
  [MISSING] features capability=example.org/oidc

2 of 5 unsatisfied. Exit 1.
```

### Other extensions

- **Aggregation across OCM component references.** Recurse through `references` and combine declarations; the first iteration evaluates each component version independently.
- **CRD-instance provides.** Declare objects such as a `ClusterIssuer` named `letsencrypt-prod`, rather than only the types or capabilities a component provides.
- **Soft/optional requirements.** Consider a field such as `severity: warn`; today all requirements are hard.
- **Authoring helpers.** Scan a chart and propose a starter declaration.
- **Typed infrastructure sections.** Consider storage classes, ingress controllers, and gateways; use well-known feature capability strings until usage warrants typed sections.
