# ocm-kit

[![Go Reference](https://pkg.go.dev/badge/github.com/open-component-model/community/ocm-kit.svg)](https://pkg.go.dev/github.com/open-component-model/community/ocm-kit)

A Go library and CLI tool for working with Open Component Model (OCM) Helm values templates.

Built on the [OCM v2 SDK](https://github.com/open-component-model/open-component-model)
(`ocm.software/open-component-model/bindings/go/*`). This project is a community
contribution living in the OCM community repository; see its
[NAMING conventions](../NAMING.md) for the `ext.ocm.software` label namespace.

## Problem Statement

When an OCM ComponentVersion is transferred from one OCI Registry to another, the default values of Helm Charts will contain images of the old OCI Registry. This library provides functionality to manage and render Helm values templates that are embedded as resources in OCM components, ensuring that image references are correctly resolved regardless of the registry they're accessed from.

## Solution Overview

The library provides mechanisms to:

1. **Find Helm Values Templates**: Locate Helm values templates in OCM components using a label-based approach (`ext.ocm.software/helm.values-for`, with the legacy `opendefense.cloud/helm/values-for` key still recognized for backward compatibility)
2. **Render Templates**: Process the templates using Go's text/template with sprig functions for flexible value substitution
3. **Extract Component Data**: Automatically extract resource information from OCM components and prepare it for templating

For a smoother development experience, a small `ocm-kit` CLI is also provided, which allows local testing of rendering helm values templates or verifying outputs.

## Installation & Building

### Prerequisites
- Go (the version in `go.mod`; newer Go toolchains fetch it automatically)
- [Task](https://taskfile.dev/installation/) (run `task --list` for all tasks)

### Build
```bash
task build
```

### Run Go tests

```bash
# Run all tests
task test
# Run particular tests
go test ./helmvalues
```

CLI tests run with `task test` or `go test ./cmd/ocm-kit`. They focus on
command behavior: choosing a template, honoring a local template override, and
loading pull secrets. A small component is pushed through the OCI client to an
in-process `go-containerregistry` registry. Reference handling and templating
are tested in `compver` and `helmvalues`. Docker and the OCM CLI are not required.

## Releases

To release, run the **ocm-kit tag** workflow (`.github/workflows/ocm-kit-tag.yaml`)
from `main` with the version, for example `v0.5.0`. It builds, tests and lints
the commit, then waits for an approval in the `ocm-kit-release` environment.
After the approval, the release bot creates the tag `ocm-kit/vX.Y.Z`. People
cannot push tags themselves.

The tag `ocm-kit/vX.Y.Z` publishes a GitHub Release with cross-compiled binaries
(linux/darwin/windows, amd64/arm64) and a `SHA256SUMS` file, and pushes a
multi-arch container image to `ghcr.io/open-component-model/community/ocm-kit`
(tagged with the version — no `latest` tag is published):

```bash
docker run --rm ghcr.io/open-component-model/community/ocm-kit:vX.Y.Z --version
```

### Supply-chain security

The container image is keyless-signed with [cosign](https://github.com/sigstore/cosign)
(Sigstore) and carries attestations: SLSA build provenance, an SPDX SBOM, and a
Trivy vulnerability (CVE) report. Verify the signature and attestations against
the release workflow's identity:

```bash
IMAGE=ghcr.io/open-component-model/community/ocm-kit:vX.Y.Z
IDENTITY='^https://github.com/open-component-model/community/.github/workflows/ocm-kit-release.yaml@.*'
ISSUER=https://token.actions.githubusercontent.com

# Signature
cosign verify --certificate-identity-regexp "$IDENTITY" --certificate-oidc-issuer "$ISSUER" "$IMAGE"

# Vulnerability (CVE) attestation
cosign verify-attestation --type vuln \
  --certificate-identity-regexp "$IDENTITY" --certificate-oidc-issuer "$ISSUER" "$IMAGE"

# SBOM and provenance attestations attached by BuildKit
docker buildx imagetools inspect "$IMAGE" --format '{{ json .SBOM }}'
docker buildx imagetools inspect "$IMAGE" --format '{{ json .Provenance }}'
```

## CLI Usage

The `ocm-kit` command-line tool renders Helm values templates from OCM components.

### Basic Usage
```bash
ocm-kit <component-version-ref> [flags]
```

Where `<component-version-ref>` is in the format: `protocol://host/namespace//component:version`,
or `ctf::<path>//component:version` for a local CTF (see [Rendering from a local CTF](#rendering-from-a-local-ctf)).

Examples:
```bash
# Render first values template from component in local OCI registry
ocm-kit "http://localhost:5000/my-components//opendefense.cloud/arc:0.1.0"

# Render specific values template from remote registry by providing which helm resource it is for
ocm-kit "https://registry.example.com/stable//example.com/myapp:1.2.3" -r my-chart

# Use a local template file instead of component template
ocm-kit "http://localhost:5000/my-components//opendefense.cloud/arc:0.1.0" \
  --local-helm-values-template ./values.yaml.tpl
```

### Rendering from a local CTF

`ocm-kit` renders straight from a local CTF, so a template can be checked right
after `ocm add component-version`, without transferring the component into a
registry first:

```bash
# Explicit component version; the ctf:: prefix is required for this form
ocm-kit "ctf::./ctf-example-app.tgz//opendefense.cloud/arc:0.1.0" -r helm-chart

# Bare path (or ctf::<path>): works when the CTF holds exactly one component version
ocm-kit ./ctf-example-app.tgz
```

- Supported formats: CTF directory, `.tar`, `.tgz` and `.tar.gz`.
- The CTF is opened read-only; archives are extracted into a temporary directory
  that is removed afterwards.
- With the bare path, a CTF holding zero or several component versions fails and
  lists the contained `<name>:<version>` entries.
- Absolute image references (`ociArtifact` access) render unchanged. A CTF has no
  registry host, so component-local images render with the placeholder host
  `REGISTRY` (for example `REGISTRY/component-descriptors/<component>:<resource-version>@<digest>`).
  The placeholder is not a valid registry host on purpose: values rendered from a
  CTF are for checking the template, not for deploying.
- `-r`, `-f` and `-p` work exactly as for registry references.

### Command Flags

- `-r, --chart-resource string` - Name of the Helm chart resource in the component (default: "")
- `-f, --local-helm-values-template string` - Path to a local Helm values template file (overrides component template)
- `-p, --pull-secrets-file string` - Path to a pull secrets JSON file mapping registries to Kubernetes secret names
- `-h, --help` - Display help message

### Registry Credentials

`ocm-kit` resolves registry credentials through the OCM v2 SDK's **credential
graph**, which unifies two credential sources with an anonymous fallback:

1. **OCM config** (`~/.ocmconfig`, or the file named by `$OCM_CONFIG`). Both of
   its credential mechanisms are honored:
   - `Credentials/v1` **consumers** matched by `OCIRegistry` consumer identity
     (hostname, and optionally path/port), and
   - `DockerConfig/v1` **repositories** it declares.
2. The implicit **Docker configuration** (`$DOCKER_CONFIG/config.json`,
   otherwise `~/.docker/config.json`) — including any configured Docker
   credential helpers. This is always consulted, even without an `~/.ocmconfig`,
   so if you can `docker pull` an image, `ocm-kit` can read it.

If no source matches a given registry, `ocm-kit` falls back to **anonymous**
access — which is all that public registries need. A registry with no
credentials never fails the request.

To authenticate with the Docker config, log in with Docker:

```bash
docker login ghcr.io
# or, for a local registry:
docker login localhost:5000
```

Alternatively, declare credentials in `~/.ocmconfig` (or point `$OCM_CONFIG` at a
file). A minimal example wiring credentials for a single registry:

```yaml
type: generic.config.ocm.software/v1
configurations:
  - type: credentials.config.ocm.software
    consumers:
      - identities:
          - type: OCIRegistry
            hostname: ghcr.io       # matches all paths on this host
        credentials:
          - type: OCICredentials/v1
            username: my-user
            password: ghp_your_token_here
```

There are no CLI flags for credentials; they are resolved automatically from the
sources above.

### Pull Secrets

When rendering the Helm values template, you may need to attach
`imagePullSecrets` to deployments. The `--pull-secrets-file` flag and the
`pullSecretFor` template function work together to map OCI registries to
Kubernetes Secret names.

This approach allows the template author to specify where to add
`imagePullSecrets` in a `values.yaml` while the deployer has control over
deployment specific data like the concrete secret names.

The pull secrets file uses the following format:

```json
{
  "$schema": "https://raw.githubusercontent.com/open-component-model/community/refs/heads/main/ocm-kit/helmvalues/pullsecrets-schema.json",
  "pullSecrets": [
    {
      "registry": "docker.io",
      "secretName": "docker-hub-cred"
    },
    {
      "registry": "ghcr.io/my-org",
      "secretName": "ghcr-org-cred"
    },
    {
      "registry": "localhost:5000",
      "secretName": "regcred"
    }
  ]
}
```

The `pullSecretFor` function in templates resolves an OCI reference (hostname,
hostname/repo, or full image ref) to the matching secret name. Resolution walks
from most-specific to least-specific path segments:

- `pullSecretFor "ghcr.io/my-org/my-repo:latest"` checks `ghcr.io/my-org/my-repo` -> `ghcr.io/my-org` -> `ghcr.io`
- `pullSecretFor "docker.io"` checks the registry host directly

If no match is found `pullSecretFor` returns the empty string.

It is advised that templates may always be written in a way that gracefully
handle `pullSecretFor` returning an empty string value. Like in the example
below, template authors can make use of go-template's `with` expression.

Example template usage:

```yaml
{{- $image := index .OCIResources "my-image" }}
{{- with pullSecretFor $image.Host }}
imagePullSecrets:
  - name: {{ . }}
{{- end }}
```

CLI invocation:

```bash
ocm-kit "https://example.com/my-components//example.com/my-component:0.1.0" \
  --pull-secrets-file ./pull-secrets.json
```

### Example

#### Values Template

```yaml
apiserver:
  image:
    {{- $apiserver := index .OCIResources "arc-apiserver-image" }}
    repository: {{ $apiserver.Host }}/{{ $apiserver.Repository }}
    tag: {{ $apiserver.Tag }}

controller:
  image:
    {{- $controller := index .OCIResources "arc-controller-manager-image" }}
    repository: {{ $controller.Host }}/{{ $controller.Repository }}
    tag: {{ $controller.Tag }}

etcd:
  image:
    {{- $etcdImage := index .OCIResources "etcd-image" }}
    repository: {{ $etcdImage.Host }}/{{ $etcdImage.Repository }}
    tag: {{ $etcdImage.Tag }}
```

#### Render Output

```yaml
apiserver:
  image:
    repository: localhost:5000/my-components/opendefensecloud/arc-apiserver
    tag: v0.2.0

controller:
  image:
    repository: localhost:5000/my-components/opendefensecloud/arc-controller-manager
    tag: v0.2.0
```

## Library Usage Example

```go
package main

import (
    "context"
    "fmt"
    "log"

    "github.com/open-component-model/community/ocm-kit/compver"
    "github.com/open-component-model/community/ocm-kit/helmvalues"
)

func main() {
    ctx := context.Background()

    // Open an OCI reference or local CTF using OCM and Docker credentials.
    opened, err := compver.Open(ctx, "http://localhost:5000/my-components//opendefense.cloud/arc:0.1.0")
    if err != nil {
        log.Fatal(err)
    }
    defer opened.Close()

    // Find the helm values template for a specific chart and download it.
    tmpl, err := helmvalues.GetHelmValuesTemplate(ctx, opened.Repository, opened.Descriptor, "helm-chart")
    if err != nil {
        log.Fatal(err)
    }

    // Build the rendering input (OCI resources, component metadata) and render.
    input, err := helmvalues.GetRenderingInput(opened.Descriptor, opened.BaseURL)
    if err != nil {
        log.Fatal(err)
    }

    renderedValues, err := helmvalues.Render(tmpl, input)
    if err != nil {
        log.Fatal(err)
    }

    fmt.Println(renderedValues)
}
```

To read from a local CTF instead, pass its path or an explicit
`ctf::<path>//<component>:<version>` reference to `compver.Open`. A CTF has no
registry host, so `BaseURL` uses the `REGISTRY` placeholder.

## Template Variables

When rendering templates, the following data is available via the context:

### `.OCIResources`
A map of OCI references keyed by resource name. External OCI images and
local blobs with a usable OCI `globalAccess` use the supplied reference.

Each resource is automatically parsed into an object with:
- `.Host` - The registry host
- `.Repository` - The repository path
- `.Tag` - The optional image tag
- `.Digest` - The image digest

For a local OCI or Docker manifest or index without `globalAccess`, the image
lives under `<base>/component-descriptors/<component>`. Its `localReference`
digest selects the image. The component tag points to the component index,
which can contain several images. The resource version is included as a tag
only when it is a valid OCI tag. For example, `1.0.1+build.5` yields a
digest-only reference.

Use the full reference when the chart accepts one, or pass the digest in
the chart's digest field. A repository and tag alone cannot reliably pull
an embedded image.

```yaml
image: {{ .OCIResources.frontend }}
```

**Compatibility with v0.6.0:** `referenceName` is an upload hint. It no longer
creates a registry path. Local blobs without usable OCI access, such as a
plain chart archive with only a `referenceName`, are omitted. Templates that
use these entries must switch to an OCI artifact or an explicit OCI access.
Direct lookups of missing keys fail (`missingkey=error`). For names with
hyphens, check the result of `index` before using it. A missing entry can
otherwise render an empty image value.

### `.PullSecrets`
A map of registries to secret-names. Use the `pullSecretFor` template function
to refer to possible `imagePullSecrets`. It implements a hierarchical
path-resolution logic (See [Pull Secrets](#pull-secrets)).

### `.Component`
Component metadata available as a v2
`ocm.software/open-component-model/bindings/go/descriptor/runtime.Component`,
providing access to:
- Component name and version
- Provider information
- Resources list
- Sources
- References
- Repository contexts

### Additional Configuration

`ocm-kit` supports passing additional configuration values to the template rendering process via a YAML file.
This allows for more flexible and dynamic template rendering based on user-defined parameters.

The additional configuration values are available in the template under the `.Config` variable.
Because templates render with `missingkey=error`, use sprig's `dig` (or `index`) to read
keys that may be absent; `.Config.my.value` fails if the key or the file is missing.

For example, create a file `values.yaml` with the following content:

```yaml
my:
  value: "Hello, OCM!"
```

and use it in a helm values template like this:

```yaml
{{- $image := index .OCIResources "my-image" }}
image:
  repository: {{ $image.Host }}/{{ $image.Repository }}
  tag: {{ $image.Tag }}
greeting: {{ dig "my" "value" "default" .Config }}
```

and then run the CLI with the additional config file:

```bash
ocm-kit "<component-version>" --additional-config-file ./values.yaml
```

## Resource Labeling

Helm values templates should be labeled in the OCM component descriptor with the
`ext.ocm.software` community namespace key:

```yaml
labels:
  - name: ext.ocm.software/helm.values-for
    value: <helm-chart-resource-name>
```

This label indicates which Helm chart resource this template is for.

The legacy key `opendefense.cloud/helm/values-for` is still recognized for
backward compatibility with already-published components, but new components
should use `ext.ocm.software/helm.values-for`.

## Dependencies

- `ocm.software/open-component-model/bindings/go/*` - OCM v2 SDK (descriptor, oci, repository, blob, ...)
- `github.com/Masterminds/sprig/v3` - Template functions
- `github.com/spf13/cobra` - CLI framework
- `github.com/oras-project/oras-go/v3` - OCI registry client and Docker credential resolution

## License

Apache-2.0. See the [LICENSE](./LICENSE) file.
