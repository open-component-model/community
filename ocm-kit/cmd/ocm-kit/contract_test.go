package main

import (
	"encoding/json"
	"testing"

	"github.com/open-component-model/community/ocm-kit/contract"
	"github.com/stretchr/testify/require"
	descriptor "ocm.software/open-component-model/bindings/go/descriptor/runtime"
)

func TestContractRequiresProvider(t *testing.T) {
	for _, command := range []string{"verify", "resolve"} {
		t.Run(command, func(t *testing.T) {
			out, err := executeCommand(t, "contract", command, "example.org/application")
			require.ErrorIs(t, err, ErrorMissingFlag)
			require.Empty(t, out)
		})
	}
}

func TestContractShow(t *testing.T) {
	repo, repoURL := newTestOCIRepository(t)
	const name = "example.org/app"
	desc := descriptor.Descriptor{
		Meta: descriptor.Meta{Version: "v2"},
		Component: descriptor.Component{
			Provider:      descriptor.Provider{Name: "example.org"},
			ComponentMeta: descriptor.ComponentMeta{ObjectMeta: descriptor.ObjectMeta{Name: name, Version: "1.0.0"}},
		},
	}
	desc.Component.Labels = []descriptor.Label{
		{Name: contract.RequiresLabelName, Version: "v1", Signing: true, Value: json.RawMessage(`{"features":[{"capability":"example.org/database"}]}`)},
		{Name: contract.ProvidesLabelName, Version: "v1", Signing: true, Value: json.RawMessage(`{"features":[{"capability":"example.org/application"}]}`)},
	}
	require.NoError(t, repo.AddComponentVersion(t.Context(), &desc))
	ref := repoURL + "//" + name

	// 1.0.1 with no labels
	desc.Component.Version = "1.0.1"
	desc.Component.Labels = nil
	require.NoError(t, repo.AddComponentVersion(t.Context(), &desc))

	t.Run("show contract", func(t *testing.T) {
		out, err := executeCommand(t, "contract", "show", ref+":1.0.0")
		require.NoError(t, err)
		require.YAMLEq(t, `
requires:
  features:
    - capability: example.org/database
provides:
  features:
    - capability: example.org/application
`, out)
	})

	t.Run("fails on missing contract labels", func(t *testing.T) {
		out, err := executeCommand(t, "contract", "show", ref+":1.0.1")
		require.ErrorIs(t, err, contract.ErrNotFound)
		require.Empty(t, out)
	})
}
