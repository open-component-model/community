# RFC01 OCM Component Contracts

- **Status:** Accepted
- **Date:** 2026-12-09

Original RFC: <https://github.com/opendefensecloud/ocm-kit/blob/chore/rfc-ocm-package-capabilities/docs/rfcs/rfc01-ocm-component-contracts.md>

## Problem

OCM components bundle deployable artifacts, but operators still need to read
prose, inspect manifests, or try an install to learn what a component needs and
what it makes available. Deployment tools and catalogs need that information in
a form they can read before installing anything.

## Proposal

Let each OCM component version declare an opt-in contract: what it **requires**
and what it **provides**. A workload might require the cert-manager Certificate
API and a GPU node; another component might provide that API and a controller
capability. Both halves are independently optional, signable component metadata
that tools can inspect without fetching deployment artifacts.

Operators and portals can display contracts; automation can compare requirements
with claims from a curated catalog. Reports distinguish satisfied requirements
and their sources from unmet requirements, checks that failed, and requirements
nothing could check. A provider claim is not proof that the capability is
installed or that the component is trusted.

## Deferred for later iterations

- **Live and hybrid preflight:** Check Kubernetes version, served APIs, and
  aggregate and per-node capacity before deployment. Allow either the cluster
  or a provider catalog to satisfy a requirement and report the source.
- **Automation:** Add configurable failure policies for unmet, unchecked, or
  failed checks, and JSON output for integrations.
- **Discovery and composition:** Find providers in a registry namespace and
  combine contracts across component references.
- **Richer declarations:** Support named API objects, optional requirements,
  structured capability identifiers, and typed infrastructure such as storage,
  ingress, and gateways.
- **Further checks:** Explore checking advertised endpoints and expressing
  alternatives across per-node requirements.
- **Code Generation:** Generate a starter contract from a chart.
