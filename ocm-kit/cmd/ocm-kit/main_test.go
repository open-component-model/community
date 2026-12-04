package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/opencontainers/go-digest"
	"github.com/stretchr/testify/require"

	"github.com/open-component-model/community/ocm-kit/helmvalues"
	testregistry "github.com/open-component-model/community/ocm-kit/test/registry"
	"ocm.software/open-component-model/bindings/go/blob/inmemory"
	descriptor "ocm.software/open-component-model/bindings/go/descriptor/runtime"
	v2 "ocm.software/open-component-model/bindings/go/descriptor/v2"
	"ocm.software/open-component-model/bindings/go/oci"
	urlresolver "ocm.software/open-component-model/bindings/go/oci/resolver/url"
)

func TestCommandUsesFirstTemplateByDefault(t *testing.T) {
	reference := pushComponentWithTwoTemplates(t)

	output, err := executeCommand(t, reference)

	require.NoError(t, err)
	require.Equal(t, "selected: first\n", output)
}

func TestCommandSelectsTemplateForChart(t *testing.T) {
	reference := pushComponentWithTwoTemplates(t)

	output, err := executeCommand(t, reference, "--chart-resource", "second-chart")

	require.NoError(t, err)
	require.Equal(t, "selected: second\n", output)
}

func TestCommandLocalTemplateTakesPrecedence(t *testing.T) {
	reference := pushComponentWithTwoTemplates(t)
	templatePath := filepath.Join(t.TempDir(), "values.tpl")
	require.NoError(t, os.WriteFile(templatePath, []byte("selected: local"), 0o600))

	// The local file wins even when the requested chart does not exist.
	output, err := executeCommand(t, reference,
		"--chart-resource", "missing-chart", "--local-helm-values-template", templatePath)

	require.NoError(t, err)
	require.Equal(t, "selected: local\n", output)
}

func TestCommandLoadsPullSecretsFile(t *testing.T) {
	reference := pushComponentWithTwoTemplates(t)
	directory := t.TempDir()
	templatePath := filepath.Join(directory, "values.tpl")
	require.NoError(t, os.WriteFile(templatePath, []byte(`secret: {{ pullSecretFor "registry.example.org" }}`), 0o600))
	secretsPath := filepath.Join(directory, "secrets.json")
	require.NoError(t, os.WriteFile(secretsPath, []byte(`{"pullSecrets":[{"registry":"registry.example.org","secretName":"regcred"}]}`), 0o600))

	output, err := executeCommand(t, reference,
		"--local-helm-values-template", templatePath, "--pull-secrets-file", secretsPath)

	require.NoError(t, err)
	require.Equal(t, "secret: regcred\n", output)
}

// Only the two templates needed to test command selection are stored in this
// component. Image resolution and template execution belong to package tests.
func pushComponentWithTwoTemplates(t *testing.T) string {
	t.Helper()
	client, repoURL := newTestOCIRepository(t)
	desc := &descriptor.Descriptor{
		Meta: descriptor.Meta{Version: "v2"},
		Component: descriptor.Component{
			Provider:      descriptor.Provider{Name: "example.org"},
			ComponentMeta: descriptor.ComponentMeta{ObjectMeta: descriptor.ObjectMeta{Name: "example.org/app", Version: "1.0.0"}},
		},
	}
	for _, template := range []struct{ name, chart, content string }{
		{"first", "first-chart", "selected: first"},
		{"second", "second-chart", "selected: second"},
	} {
		resource, err := client.AddLocalResource(t.Context(), desc.Component.Name, desc.Component.Version, &descriptor.Resource{
			Name: template.name, Version: "1.0.0", Type: "yaml", Relation: descriptor.LocalRelation,
			Labels: []descriptor.Label{{Name: helmvalues.LabelHelmValuesFor, Value: json.RawMessage(strconv.Quote(template.chart))}},
			Access: &v2.LocalBlob{LocalReference: digest.FromString(template.content).String(), MediaType: "application/x-yaml"},
		}, inmemory.New(strings.NewReader(template.content)))
		require.NoError(t, err)
		desc.Component.Resources = append(desc.Component.Resources, *resource)
	}
	require.NoError(t, client.AddComponentVersion(t.Context(), desc))
	return repoURL + "//example.org/app:1.0.0"
}

func newTestOCIRepository(t *testing.T) (*oci.Repository, string) {
	t.Helper()
	t.Setenv("OCM_CONFIG", filepath.Join(t.TempDir(), "absent.yaml"))
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	server := testregistry.New(t).Start()
	repoURL := server.URL + "/components"
	resolver, err := urlresolver.New(
		urlresolver.WithBaseURL(strings.TrimPrefix(repoURL, "http://")),
		urlresolver.WithPlainHTTP(true),
		urlresolver.WithBaseClient(server.AuthClient()),
	)
	require.NoError(t, err)
	client, err := oci.NewRepository(oci.WithResolver(resolver), oci.WithTempDir(t.TempDir()))
	require.NoError(t, err)
	return client, repoURL
}

func executeCommand(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := newRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(io.Discard)
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(t.Context())
	return out.String(), err
}
