package components

import (
	"testing"

	"github.com/open-component-model/community/ocm-kit/contract"
	"github.com/stretchr/testify/require"
)

func TestCatalogProbe(t *testing.T) {
	const (
		firstRef     = "example.org/cert-manager:1.0.0"
		secondRef    = "example.org/cert-manager:2.0.0"
		requiredOnly = "example.org/required-only"
	)
	con := &contract.ComponentContract{
		Requires: contract.Requires{Features: []contract.FeatureRequirement{{Capability: requiredOnly}}},
		Provides: contract.Provides{
			APIs:     []contract.APIDeclaration{{Group: "cert-manager.io", Kind: "Certificate", Versions: []string{"v1", "v2"}}},
			Features: []contract.FeatureDeclaration{{Capability: "cert-manager.io/controller"}},
		},
	}
	matched := []string{firstRef, secondRef}
	probe, err := NewProbe([]Candidate{
		{Ref: firstRef, Contract: con},
		{Ref: "example.org/unrelated:1.0.0", Contract: &contract.ComponentContract{}},
		{Ref: secondRef, Contract: con},
		{Ref: firstRef, Contract: con},
	})
	require.NoError(t, err)
	for _, tc := range []struct {
		name string
		req  contract.Requirement
		want bool
	}{
		{
			"shared versions report each matching ref once",
			contract.Requirement{
				Kind: contract.API,
				Detail: contract.APIRequirement{
					Group:    "cert-manager.io",
					Kind:     "Certificate",
					Versions: []string{"v3", "v2", "v1"},
				},
			},
			true,
		},
		{
			"wrong version",
			contract.Requirement{
				Kind: contract.API,
				Detail: contract.APIRequirement{
					Group:    "cert-manager.io",
					Kind:     "Certificate",
					Versions: []string{"v3"},
				},
			},
			false,
		},
		{
			"wrong group",
			contract.Requirement{
				Kind: contract.API,
				Detail: contract.APIRequirement{
					Group:    "other.io",
					Kind:     "Certificate",
					Versions: []string{"v1"},
				},
			},
			false,
		},
		{
			"wrong kind",
			contract.Requirement{
				Kind: contract.API,
				Detail: contract.APIRequirement{
					Group:    "cert-manager.io",
					Kind:     "Secret",
					Versions: []string{"v1"},
				},
			},
			false,
		},
		{
			"feature reports each matching ref once",
			contract.Requirement{
				Kind:   contract.Feature,
				Detail: contract.FeatureRequirement{Capability: "cert-manager.io/controller"},
			},
			true,
		},
		{
			"provider requirements do not provide features",
			contract.Requirement{
				Kind:   contract.Feature,
				Detail: contract.FeatureRequirement{Capability: requiredOnly},
			},
			false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ok, source, err := probe.Satisfy(t.Context(), tc.req)
			require.NoError(t, err)
			require.Equal(t, tc.want, ok)
			if tc.want {
				require.Equal(t, matched, source)
			} else {
				require.Nil(t, source)
			}
		})
	}
}
