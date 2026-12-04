# Component contracts

The `contract` package implements [RFC01](rfcs/rfc01-ocm-component-contracts.md):
a component version can declare what it **requires** from its environment and
what it **provides**. Add either or both contract entries to the constructor's
top-level `labels`:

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
          endpoints:
            - name: web
              port: 443
              protocol: HTTPS
```

In the descriptor these entries appear under `component.labels`, not under a
resource. Put each section directly in its label's `value` as an object, without
a `requires` or `provides` wrapper, `apiVersion`, or `kind` at the value root.
Use `version: v1` on each label; OCM defaults an omitted label version to `v1`.
Both labels are optional. A missing label leaves its section empty; `value: {}`
is a valid empty declaration. `signing: true` includes that label in the OCM
descriptor digest used for signing. It does not sign the descriptor or prove
that a signature has been checked.

The first iteration matches `requires.apis` and `requires.features` against other
components' `provides` declarations. It works entirely with component content;
it does not connect to Kubernetes or require a kubeconfig.

The fixtures include an [application](../test/fixtures/contracts/application),
[cert-manager](../test/fixtures/contracts/cert-manager), and a
[database provider](../test/fixtures/contracts/database-provider). The application
requires certificate APIs and a controller from cert-manager, plus a PostgreSQL
API and capability from the database provider.

From the `ocm-kit/` root (not the monorepo root), build a separate local CTF for
each component. Move aside any existing `ctf/` built with the old single label
or resource format before rebuilding. Neither format is read. To update a
published component, publish a new version and sign it again if publishing
signed versions.

```bash
for fixture in application cert-manager database-provider; do
  (cd "test/fixtures/contracts/$fixture" && \
    ocm add component-version --repository ./ctf --constructor component-constructor.yaml)
done

ocm-kit contract show test/fixtures/contracts/application/ctf

# Three certificate requirements are satisfied; two database requirements are missing.
ocm-kit contract verify test/fixtures/contracts/application/ctf \
  --against test/fixtures/contracts/cert-manager/ctf

# All five requirements are satisfied across the two provider components.
ocm-kit contract verify test/fixtures/contracts/application/ctf \
  --against test/fixtures/contracts/cert-manager/ctf \
  --against test/fixtures/contracts/database-provider/ctf
```

The commands also accept the same OCI and explicit CTF references as Helm
rendering. `show` assembles a YAML view with only `requires` and `provides`;
it omits zero-valued sections and prints `{}` for an empty declaration.
`verify` defaults to readable text; `-o yaml` (or
`--output yaml`) prints its report as YAML. `resolve` is an alias for `verify`.
The existing `ocm-kit <ref>` rendering command is preserved.

The reports show which provider satisfies each requirement. Try leaving out either
provider or editing the database API's version and rebuilding its CTF to see the
matching behavior. These fixtures are declarations only; they do not install
cert-manager, PostgreSQL, or the application.

For library callers, `compver.Open(ctx, ref)` loads the repository and descriptor
for both Helm values and contracts; close the returned component when finished.
`contract.GetContract(desc)` reads and validates the contract from the
descriptor's component labels without fetching a resource. It returns
`ErrNotFound` if neither label is present.
`NewCatalogProbe([]Provider{...})` validates the providers and returns a probe
or an error. Pass the probe to `Verify(ctx, c, probes...)`, which also accepts custom
`Probe` implementations. It returns
`Satisfied` (with its source), `Missing`, `Unverified`, and `Errors`.

Schema validation and requirement evaluation are separate. `GetContract`
strictly decodes each label's JSON object, rejecting unknown or duplicate fields
and matching field names case-sensitively. It rejects duplicate labels by name,
unsupported label versions, and labels without `signing: true`. An invalid
label fails the read even if the other label is valid.

`ComponentContract.Validate` checks the assembled declaration's fields, including
Kubernetes version constraints, node counts, CPU and memory quantities, device
counts, and label syntax. It does not check the version or capacity of an actual
cluster. `Verify` and `NewCatalogProbe` also call `Validate` for contracts
created in Go.

Field rules live in `validate` tags on the Go contract types and are evaluated by
`go-playground/validator/v10`. Custom rules check nonblank strings, semver
constraints, positive Kubernetes quantities, and Kubernetes label syntax. Optional
sections are checked when present; list entries are checked with `dive`. Validation
errors include field paths and report all invalid fields. Empty API groups and
label values remain valid, and a zero node count retains its default of one
during evaluation.

Use `errors.Is` with the exported contract errors to identify failures. Field
validation failures expose `validator.ValidationErrors` through `errors.As`, with
field paths and validation rules available without parsing error messages.

`contract verify` checks provider **claims**. It does not verify OCM signatures,
install providers, or evaluate their own requirements. API requirements match
group, kind, and at least one listed version; feature requirements match the
capability identifier exactly.
Hints and endpoints are descriptive metadata. Requirements under `kubernetes`,
`cluster`, and `nodes` remain `Unverified` by the catalog probe. Live-cluster
verification is deferred to a later iteration. Each component version is evaluated
independently.

Commands exit `0` after printing a contract or evaluation report. Missing and
unverified requirements and probe errors are findings in the report; they do not
change the exit code. Invalid arguments, malformed contracts, missing contract
labels, and loading or output failures return an error and exit `1`.

Run `go test ./contract ./cmd/ocm-kit` for contract validation, catalog matching,
label digest coverage, and CLI checks against an in-process OCI registry.
Use the CTF commands above to check the CLI flow with local archives.
