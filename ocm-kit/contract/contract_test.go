package contract

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/require"
	descriptor "ocm.software/open-component-model/bindings/go/descriptor/runtime"
	"sigs.k8s.io/yaml"
)

func TestParse(t *testing.T) {
	c, err := Parse(fixture(t, "application"))
	require.NoError(t, err)
	require.Empty(t, c.Requires.Nodes)
	require.Len(t, c.Requires.APIs, 3)
	require.Equal(t, "cert-manager.io/controller", c.Requires.Features[0].Capability)
	require.Equal(t, Endpoint{
		Name:     "web",
		Port:     443,
		Protocol: "HTTPS",
	}, c.Provides.Features[0].Endpoints[0])
	for _, marshal := range []func(any) ([]byte, error){json.Marshal, yaml.Marshal} {
		data, err := marshal(c)
		require.NoError(t, err)
		roundTrip, err := Parse(data)
		require.NoError(t, err)
		require.Equal(t, c, roundTrip)
		require.NotContains(t, string(data), "Capability")
	}

	base := string(marshalYAML(t, validContract()))
	for _, tc := range []struct {
		name    string
		input   string
		wantErr error
	}{
		{
			name:    "duplicate field",
			input:   base + "kind: Wrong\n",
			wantErr: ErrInvalidYAML,
		},
		{
			name:    "multiple documents",
			input:   base + "---\n" + base,
			wantErr: ErrInvalidYAML,
		},
		{
			name:    "unknown field",
			input:   base + "unknown: true\n",
			wantErr: ErrInvalidYAML,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(tc.input))
			require.ErrorIs(t, err, tc.wantErr)
		})
	}
	_, err = Parse(marshalYAML(t, map[string]any{"apiVersion": APIVersion}))
	requireValidationFields(t, err, map[string]string{"kind": "eq"})

	for _, apiVersion := range []string{"", "v2"} {
		_, err := Parse(marshalYAML(t, map[string]any{"apiVersion": apiVersion, "kind": Kind}))
		require.ErrorIs(t, err, ErrUnsupportedAPIVersion)
	}
	coreAPI := validContract()
	coreAPI.Requires.APIs = []APIRequirement{
		{
			Group:    "",
			Kind:     "ConfigMap",
			Versions: []string{"v1"},
		},
	}
	_, err = Parse(marshalYAML(t, coreAPI))
	require.NoError(t, err)
}

// Built-in field rules are covered by validator; these cases exercise our
// custom rules and their registration on contract fields.
func TestCustomValidation(t *testing.T) {
	for _, tc := range []struct {
		name     string
		requires Requires
		field    string
		rule     string
	}{
		{
			name: "invalid Kubernetes version constraint",
			requires: Requires{
				Kubernetes: &KubernetesRequirement{
					Version: "latest",
				},
			},
			field: "requires.kubernetes.version",
			rule:  "semver_constraint",
		},
		{
			name: "nonpositive CPU quantity",
			requires: Requires{
				Cluster: &ClusterRequirement{
					CPU: "0",
				},
			},
			field: "requires.cluster.cpu",
			rule:  "positive_quantity",
		},
		{
			name: "invalid memory quantity",
			requires: Requires{
				Cluster: &ClusterRequirement{
					Memory: "many",
				},
			},
			field: "requires.cluster.memory",
			rule:  "positive_quantity",
		},
		{
			name: "invalid device resource name",
			requires: Requires{
				Cluster: &ClusterRequirement{
					Devices: []DeviceRequirement{
						{
							Resource: "bad name",
							Count:    1,
						},
					},
				},
			},
			field: "requires.cluster.devices[0].resource",
			rule:  "qualified_name",
		},
		{
			name: "invalid cluster label key",
			requires: Requires{
				Cluster: &ClusterRequirement{
					Labels: map[string]string{"bad key": "worker"},
				},
			},
			field: "requires.cluster.labels[bad key]",
			rule:  "qualified_name",
		},
		{
			name: "invalid node label value",
			requires: Requires{
				Nodes: []NodeRequirement{
					{
						Labels: map[string]string{"role": "bad value"},
					},
				},
			},
			field: "requires.nodes[0].labels[role]",
			rule:  "label_value",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := validContract()
			c.Requires = tc.requires
			requireValidationFields(t, c.Validate(), map[string]string{tc.field: tc.rule})
		})
	}
}

func TestClusterSchema(t *testing.T) {
	c := validContract()
	c.Requires = Requires{
		Kubernetes: &KubernetesRequirement{
			Version: ">=1.27.0, <1.31.0",
		},
		Cluster: &ClusterRequirement{
			CPU:    "32",
			Memory: "128Gi",
			Devices: []DeviceRequirement{
				{
					Resource: "nvidia.com/gpu",
					Count:    4,
				},
			},
			Labels: map[string]string{"node-role.kubernetes.io/worker": ""},
		},
		Nodes: []NodeRequirement{
			{
				Count:  2,
				CPU:    "500m",
				Memory: "16Gi",
			},
		},
	}
	require.NoError(t, c.Validate())
	for _, marshal := range []func(any) ([]byte, error){json.Marshal, yaml.Marshal} {
		data, err := marshal(c)
		require.NoError(t, err)
		parsed, err := Parse(data)
		require.NoError(t, err)
		require.Equal(t, c, parsed)
	}
}

func TestDiscovery(t *testing.T) {
	desc := &descriptor.Descriptor{
		Component: descriptor.Component{
			ComponentMeta: descriptor.ComponentMeta{
				ObjectMeta: descriptor.ObjectMeta{
					Name:    "example.org/app",
					Version: "2.0.0",
				},
			},
			Resources: []descriptor.Resource{
				resourceWithContractLabel("future", "v2"),
				resourceWithContractLabel("contract", "v1"),
			},
		},
	}
	res, err := FindContract(desc)
	require.NoError(t, err)
	require.Equal(t, "contract", res.Name)
	desc.Component.Resources = append(desc.Component.Resources, resourceWithContractLabel("second", "v1"))
	_, err = FindContract(desc)
	require.ErrorIs(t, err, ErrMultipleContracts)
	desc.Component.Resources = desc.Component.Resources[:1]
	_, err = FindContract(desc)
	require.ErrorIs(t, err, ErrUnsupportedAPIVersion)
	desc.Component.Resources = nil
	_, err = FindContract(desc)
	require.ErrorIs(t, err, ErrNotFound)
	desc.Component.Resources = []descriptor.Resource{resourceWithContractLabel("wrong", "v1")}
	desc.Component.Resources[0].Labels[0].Value = json.RawMessage(`{"version":"v1"}`)
	_, err = FindContract(desc)
	require.Error(t, err)
	_, err = FindContract(nil)
	require.Error(t, err)
	_, err = FetchContract(t.Context(), nil, desc, &desc.Component.Resources[0])
	require.Error(t, err)
}

func TestFetchContract(t *testing.T) {
	res := resourceWithContractLabel("contract", "v1")
	res.Version = "9.9.9"
	desc := &descriptor.Descriptor{Component: descriptor.Component{
		ComponentMeta: descriptor.ComponentMeta{ObjectMeta: descriptor.ObjectMeta{Name: "example.org/app", Version: "2.0.0"}},
		Resources:     []descriptor.Resource{res},
	}}
	content := fixture(t, "application")
	repo := resourceRepository(func(_ context.Context, name, version, resourceName string) ([]byte, error) {
		require.Equal(t, "example.org/app", name)
		require.Equal(t, "2.0.0", version, "lookup must use the component version, not the resource version")
		require.Equal(t, "contract", resourceName)
		return content, nil
	})
	c, err := GetContract(t.Context(), repo, desc)
	require.NoError(t, err)
	require.Len(t, c.Requires.APIs, 3)
	require.Len(t, c.Requires.Features, 2)
	require.Equal(t, "example.org/application", c.Provides.Features[0].Capability)

	t.Run("resource errors retain their cause", func(t *testing.T) {
		readErr := errors.New("resource unavailable")
		repo := resourceRepository(func(context.Context, string, string, string) ([]byte, error) {
			return nil, readErr
		})
		_, err := FetchContract(t.Context(), repo, desc, &res)
		require.ErrorIs(t, err, readErr)
	})
	t.Run("fetched content must be a supported contract", func(t *testing.T) {
		repo := resourceRepository(func(context.Context, string, string, string) ([]byte, error) {
			return []byte("apiVersion: v2\nkind: ComponentContract\n"), nil
		})
		_, err := FetchContract(t.Context(), repo, desc, &res)
		require.ErrorIs(t, err, ErrUnsupportedAPIVersion)
	})
	t.Run("ambiguous resource names are rejected before fetching", func(t *testing.T) {
		ambiguous := *desc
		ambiguous.Component.Resources = []descriptor.Resource{res, res}
		repo := resourceRepository(func(context.Context, string, string, string) ([]byte, error) {
			t.Fatal("ambiguous resources must not be fetched")
			return nil, nil
		})
		_, err := FetchContract(t.Context(), repo, &ambiguous, &res)
		require.ErrorIs(t, err, ErrInvalidResource)
	})
}

// Only resource reads are needed when the caller already has a descriptor.
type resourceRepository func(context.Context, string, string, string) ([]byte, error)

func (r resourceRepository) ResourceBytes(ctx context.Context, name, version, resourceName string) ([]byte, error) {
	return r(ctx, name, version, resourceName)
}

func (resourceRepository) GetComponentVersion(context.Context, string, string) (*descriptor.Descriptor, error) {
	return nil, errors.New("unexpected component descriptor lookup")
}

func TestValidationNil(t *testing.T) {
	var c *ComponentContract
	require.ErrorIs(t, c.Validate(), ErrNilContract)
}

func TestValidationReportsNestedFields(t *testing.T) {
	c := validContract()
	c.Requires.Nodes = []NodeRequirement{
		{},
		{
			CPU: "many",
		},
	}
	c.Provides.Features = []FeatureDeclaration{
		{
			Capability: "valid",
		},
		{
			Capability: " ",
		},
	}
	err := c.Validate()
	requireValidationFields(t, err, map[string]string{
		"requires.nodes[1].cpu":           "positive_quantity",
		"provides.features[1].capability": "notblank",
	})
}

func TestValidationOptionalFields(t *testing.T) {
	c := validContract()
	require.NoError(t, c.Validate())
	c.Requires = Requires{
		Kubernetes: &KubernetesRequirement{
			Version: ">=1.27.0, <1.31.0",
		},
		Cluster: &ClusterRequirement{
			Labels: map[string]string{"node-role.kubernetes.io/worker": ""},
		},
		Nodes: []NodeRequirement{
			{
				Count: 0,
			},
		},
		APIs: []APIRequirement{
			{
				Group:    "",
				Kind:     "ConfigMap",
				Versions: []string{"v1"},
			},
		},
	}
	// Endpoints remain descriptive metadata, without schema validation.
	c.Provides.Features = []FeatureDeclaration{
		{
			Capability: "example.org/api",
			Endpoints:  []Endpoint{{}},
		},
	}
	require.NoError(t, c.Validate())
	require.Zero(t, c.Requires.Nodes[0].Count)
}

func resourceWithContractLabel(name, version string) descriptor.Resource {
	return descriptor.Resource{
		Name:    name,
		Version: "1.0.0",
		Labels: []descriptor.Label{
			{
				Name:  LabelName,
				Value: json.RawMessage(`"` + version + `"`),
			},
		},
	}
}

func validContract() *ComponentContract {
	return &ComponentContract{
		APIVersion: APIVersion,
		Kind:       Kind,
	}
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("../test/fixtures/contracts/" + name + "/component-contract.yaml")
	require.NoError(t, err)
	return data
}

func marshalYAML(t *testing.T, value any) []byte {
	t.Helper()
	data, err := yaml.Marshal(value)
	require.NoError(t, err)
	return data
}

func requireValidationFields(t *testing.T, err error, expected map[string]string) {
	t.Helper()
	var fields validator.ValidationErrors
	require.ErrorAs(t, err, &fields)
	actual := make(map[string]string, len(fields))
	for _, field := range fields {
		actual[strings.TrimPrefix(field.Namespace(), "ComponentContract.")] = field.Tag()
	}
	require.Equal(t, expected, actual)
}
