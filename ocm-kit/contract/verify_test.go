package contract

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	descriptor "ocm.software/open-component-model/bindings/go/descriptor/runtime"
)

type probeFunc func(context.Context, Requirement) (bool, string, error)

func (f probeFunc) Satisfy(ctx context.Context, req Requirement) (bool, string, error) {
	return f(ctx, req)
}

func TestVerifyOutcomes(t *testing.T) {
	c := &ComponentContract{Requires: Requires{Features: []FeatureRequirement{{Capability: "example.org/service"}}}}
	probeErr := errors.New("permission denied")
	failed := probeFunc(func(context.Context, Requirement) (bool, string, error) {
		return false, "", probeErr
	})
	negative := probeFunc(func(context.Context, Requirement) (bool, string, error) {
		return false, "", nil
	})
	positive := probeFunc(func(context.Context, Requirement) (bool, string, error) {
		return true, "satisfied", nil
	})
	inapplicable := probeFunc(func(context.Context, Requirement) (bool, string, error) {
		return false, "", ErrProbeNotApplicable
	})
	second := probeFunc(func(context.Context, Requirement) (bool, string, error) {
		return true, "second", nil
	})
	type counts struct{ satisfied, missing, unverified, failed int }
	for _, tc := range []struct {
		name   string
		probes []Probe
		want   counts
	}{
		{"missing takes precedence over errors", []Probe{failed, negative}, counts{missing: 1}},
		{"probe error", []Probe{inapplicable, failed}, counts{failed: 1}},
		{"unverified", []Probe{inapplicable}, counts{unverified: 1}},
		{"first match takes precedence over earlier failures", []Probe{failed, negative, positive, second}, counts{satisfied: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := Verify(t.Context(), c, tc.probes...)
			require.NoError(t, err)
			require.Equal(t, tc.want, counts{
				satisfied:  len(result.Satisfied),
				missing:    len(result.Missing),
				unverified: len(result.Unverified),
				failed:     len(result.Errors),
			})
			if tc.want.satisfied != 0 {
				require.Equal(t, "satisfied", result.Satisfied[0].Source)
			}
			if tc.want.failed != 0 {
				require.ErrorIs(t, result.Errors[0].Err, probeErr)
			}
		})
	}

	cancelled := probeFunc(func(context.Context, Requirement) (bool, string, error) {
		t.Error("probe called after cancellation") // should not reach
		return false, "", nil
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := Verify(ctx, c, cancelled)
	require.ErrorIs(t, err, context.Canceled)
}

func TestCatalogProbe(t *testing.T) {
	provider, err := GetContract(&descriptor.Descriptor{Component: fixture(t, "cert-manager")})
	require.NoError(t, err)
	require.Zero(t, provider.Requires)
	// Provider requirements are schema-validated, but matching uses only their provides.
	provider.Requires.Features = []FeatureRequirement{{Capability: "example.org/not-in-catalog"}}
	probe, err := NewCatalogProbe([]Provider{{
		Ref:      "example.org/cert-manager:1.0.0",
		Contract: provider,
	}})
	require.NoError(t, err)
	for _, tc := range []struct {
		name string
		req  Requirement
		want bool
	}{
		{"version intersection", Requirement{API, APIRequirement{Group: "cert-manager.io", Kind: "Certificate", Versions: []string{"v2", "v1"}}}, true},
		{"wrong version", Requirement{API, APIRequirement{Group: "cert-manager.io", Kind: "Certificate", Versions: []string{"v2"}}}, false},
		{"wrong group", Requirement{API, APIRequirement{Group: "other.io", Kind: "Certificate", Versions: []string{"v1"}}}, false},
		{"wrong kind", Requirement{API, APIRequirement{Group: "cert-manager.io", Kind: "Secret", Versions: []string{"v1"}}}, false},
		{"feature", Requirement{Feature, FeatureRequirement{Capability: "cert-manager.io/controller"}}, true},
		{"provider requirements do not provide features", Requirement{Feature, FeatureRequirement{Capability: "example.org/not-in-catalog"}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ok, source, err := probe.Satisfy(t.Context(), tc.req)
			require.NoError(t, err)
			require.Equal(t, tc.want, ok)
			if tc.want {
				require.Equal(t, "component:example.org/cert-manager:1.0.0", source)
			}
		})
	}
	_, _, err = probe.Satisfy(t.Context(), Requirement{Kind: Kubernetes})
	require.ErrorIs(t, err, ErrProbeNotApplicable)
}
