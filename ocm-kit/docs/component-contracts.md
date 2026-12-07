# Component contracts

A component version can declare what it **requires** and **provides**. See
[RFC01](rfcs/rfc01-ocm-component-contracts.md) for the motivation and deferred work.

## Author labels

Add either or both labels to the component constructor:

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

Put each section directly in the label's `value` object, with no `requires` or
`provides` wrapper and no top-level `apiVersion` or `kind`. Labels belong to the
component, not a resource. Use `version: v1` (the default if omitted) and
`signing: true`. Signing coverage does not mean a signature has been verified.
Duplicate labels, unknown or duplicate fields, and invalid values are rejected.

- `apis` entries identify a `group`, `kind`, and one or more `versions`. Use an
  empty group for core Kubernetes APIs. A match needs the same group and kind
  and at least one shared version.
- `features` entries match by exact `capability`. A requirement can add a `hint`;
  a provision can list `endpoints` (`name`, `port`, `protocol`). Neither is checked.
- Requirements can also declare a `kubernetes.version` constraint, `cluster`
  capacity, or `nodes` constraints. Capacity fields are `cpu`, `memory`,
  `devices` (`resource`, `count`), and `labels`; node entries also have a `count`
  that defaults to one. These fields are validated but reported as `Unverified`
  by catalog matching.

## Inspect and verify

`ocm-kit contract show <ref>` prints the assembled YAML contract, omitting empty
sections. An explicit `value: {}` is valid; no contract labels is an error.
`ocm-kit contract verify <ref> --against <provider-ref>` checks provider claims
without contacting a cluster, installing anything, or verifying signatures.
Add providers by repeating `--against` or using a comma-separated list. `resolve`
is an alias for `verify`; use `-o yaml` for a structured report instead of text.

Both commands accept OCI and CTF references. A printed report exits `0`, even
with missing or unverified requirements or probe errors. Invalid arguments,
missing or invalid contracts, and load or output errors exit `1`.

From `ocm-kit/`, try the [three fixtures](../test/fixtures/contracts). Rebuild
old single-label or resource-based examples in fresh CTF paths. To migrate a
published contract, publish a new component version and sign it again if needed.

```bash
for fixture in application cert-manager database-provider; do
  (cd "test/fixtures/contracts/$fixture" && \
    ocm add component-version --repository ./ctf --constructor component-constructor.yaml)
done

ocm-kit contract show test/fixtures/contracts/application/ctf

# Three requirements satisfied; two missing.
ocm-kit contract verify test/fixtures/contracts/application/ctf \
  --against test/fixtures/contracts/cert-manager/ctf

# All five requirements satisfied.
ocm-kit contract verify test/fixtures/contracts/application/ctf \
  --against test/fixtures/contracts/cert-manager/ctf \
  --against test/fixtures/contracts/database-provider/ctf
```

In Go, use [`contract.GetContract`](../contract/contract.go) to read and validate
a loaded descriptor. Evaluate it with `contract.Verify` and a catalog probe
from `contract.NewCatalogProbe`, or supply your own probes.
