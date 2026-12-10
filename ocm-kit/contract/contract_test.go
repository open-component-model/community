package contract

import (
	"encoding/json/jsontext"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	constructor "ocm.software/open-component-model/bindings/go/constructor/spec/v1"
	descriptor "ocm.software/open-component-model/bindings/go/descriptor/runtime"
	"sigs.k8s.io/yaml"
)

func TestGetContract(t *testing.T) {
	withLabels := func(labels ...descriptor.Label) *descriptor.Descriptor {
		return &descriptor.Descriptor{Component: descriptor.Component{Labels: labels}}
	}
	label := func(name, value string) descriptor.Label {
		return descriptor.Label{Name: name, Version: labelVersion, Signing: true, Value: jsontext.Value(value)}
	}

	t.Run("present empty section with implicit version", func(t *testing.T) {
		l := label(RequiresLabelName, " \n{} \t")
		l.Version = ""
		c, err := GetContract(withLabels(l))
		require.NoError(t, err)
		require.Equal(t, &ComponentContract{}, c)
	})

	requires := label(RequiresLabelName, `{}`)
	provides := label(ProvidesLabelName, `{}`)
	futureRequires := requires
	futureRequires.Version = "v999"
	futureProvides := provides
	futureProvides.Version = "v999"
	unsigned := provides
	unsigned.Signing = false
	for _, tt := range []struct {
		name   string
		labels []descriptor.Label
		want   error
	}{
		{"neither label", []descriptor.Label{{Name: "ext.ocm.software/component-contract"}}, ErrNotFound},
		{"duplicate requires with mixed versions", []descriptor.Label{futureRequires, requires}, ErrDuplicateLabel},
		{"duplicate provides before decoding", []descriptor.Label{label(RequiresLabelName, `{`), provides, provides}, ErrDuplicateLabel},
		{"unsupported provides with valid requires", []descriptor.Label{requires, futureProvides}, ErrUnsupportedLabelVersion},
		{"unsigned provides with valid requires", []descriptor.Label{requires, unsigned}, ErrUnsignedContract},
		{"malformed provides with valid requires", []descriptor.Label{requires, label(ProvidesLabelName, `{"features":`)}, ErrInvalidLabelValue},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, err := GetContract(withLabels(tt.labels...))
			require.ErrorIs(t, err, tt.want)
			require.Nil(t, c)
		})
	}

	for _, tt := range []struct {
		name  string
		value string
	}{
		{"null", `null`},
		{"duplicate top-level member", `{"features":[],"features":[]}`},
		{"duplicate nested member", `{"features":[{"capability":"example.org/one","capability":"example.org/two"}]}`},
		{"incorrect field casing", `{"Features":[]}`},
		{"forbidden apiVersion", `{"apiVersion":"v1"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := GetContract(withLabels(label(RequiresLabelName, tt.value)))
			require.ErrorIs(t, err, ErrInvalidLabelValue)
		})
	}

	for _, invalid := range []descriptor.Label{
		label(RequiresLabelName, `{"apis":[{"kind": " "}]}`),
		label(ProvidesLabelName, `{"features":[{"capability":" "}]}`),
	} {
		t.Run("rejects invalid content in "+invalid.Name, func(t *testing.T) {
			c, err := GetContract(withLabels(invalid))
			require.Error(t, err)
			require.NotErrorIs(t, err, ErrInvalidLabelValue, "the payload should decode before validation fails")
			require.Nil(t, c)
		})
	}
}

func fixture(t *testing.T, name string) descriptor.Component {
	t.Helper()
	data, err := os.ReadFile("../test/fixtures/contracts/" + name + "/component-constructor.yaml")
	require.NoError(t, err)
	require.NoError(t, constructor.ValidateRawYAML(data))
	var component constructor.Component
	require.NoError(t, yaml.UnmarshalStrict(data, &component))
	return constructor.ConvertToRuntimeComponent(component)
}
