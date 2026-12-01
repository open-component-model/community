package compver

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	testregistry "github.com/open-component-model/community/ocm-kit/test/registry"
	"github.com/opencontainers/go-digest"
	"github.com/oras-project/oras-go/v3/registry/remote/auth"
	"github.com/oras-project/oras-go/v3/registry/remote/errcode"
	"github.com/stretchr/testify/require"

	"ocm.software/open-component-model/bindings/go/blob/filesystem"
	"ocm.software/open-component-model/bindings/go/blob/inmemory"
	"ocm.software/open-component-model/bindings/go/ctf"
	descriptor "ocm.software/open-component-model/bindings/go/descriptor/runtime"
	v2 "ocm.software/open-component-model/bindings/go/descriptor/v2"
	"ocm.software/open-component-model/bindings/go/oci"
	ocictf "ocm.software/open-component-model/bindings/go/oci/ctf"
	urlresolver "ocm.software/open-component-model/bindings/go/oci/resolver/url"
)

// testResourceName names the template resource writeTestCTF adds to every
// component version.
const testResourceName = "values"

// writeTestCTF writes a CTF directory holding the given component versions,
// each with one yaml resource testResourceName whose content is the template
// bytes, and returns the directory. The resource version (9.9.9) differs from
// the component versions on purpose.
func writeTestCTF(t *testing.T, templates map[ComponentVersion][]byte) string {
	t.Helper()
	r := require.New(t)
	dir := t.TempDir()
	fs, err := filesystem.NewFS(dir, os.O_RDWR)
	r.NoError(err)
	store := ocictf.NewFromCTF(ctf.NewFileSystemCTF(fs))
	repo, err := oci.NewRepository(ocictf.WithCTF(store), oci.WithTempDir(t.TempDir()))
	r.NoError(err)

	writeTestComponents(t, repo, templates)
	return dir
}

func writeTestComponents(t *testing.T, repo *oci.Repository, templates map[ComponentVersion][]byte) {
	t.Helper()
	r := require.New(t)
	ctx := t.Context()
	for cv, content := range templates {
		res := &descriptor.Resource{
			Relation: descriptor.LocalRelation,
			Name:     testResourceName, Version: "9.9.9",
			Type:   "yaml",
			Access: &v2.LocalBlob{LocalReference: digest.FromBytes(content).String(), MediaType: "application/x-yaml"},
		}
		newRes, err := repo.AddLocalResource(ctx, cv.Name, cv.Version, res, inmemory.New(bytes.NewReader(content)))
		r.NoError(err)
		r.NoError(repo.AddComponentVersion(ctx, &descriptor.Descriptor{
			Meta: descriptor.Meta{Version: "v2"},
			Component: descriptor.Component{
				Provider:      descriptor.Provider{Name: "acme.org"},
				ComponentMeta: descriptor.ComponentMeta{ObjectMeta: descriptor.ObjectMeta{Name: cv.Name, Version: cv.Version}},
				Resources:     []descriptor.Resource{*newRes},
			},
		}))
	}
}

// tarGzDir writes dir as a .tgz archive and returns its path. AddFS writes
// directory entries such as blobs/ before their files, as archives from the
// OCM v1 CLI do.
func tarGzDir(t *testing.T, dir string) string {
	t.Helper()
	r := require.New(t)

	path := filepath.Join(t.TempDir(), "ctf.tgz")
	f, err := os.Create(path)
	r.NoError(err)
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	r.NoError(tw.AddFS(os.DirFS(dir)))
	r.NoError(tw.Close())
	r.NoError(gz.Close())
	r.NoError(f.Close())
	return path
}

// TestOCIRepository_ResourceBytes proves ResourceBytes works end to end against
// a real *oci.Repository backed by a CTF archive. The resource version differs
// from the component version to confirm the identity-map lookup used by
// ResourceBytes ({"name": resourceName}) does not depend on the version.
func TestOCIRepository_ResourceBytes(t *testing.T) {
	var _ Repository = (*OCIRepository)(nil)
	r := require.New(t)
	ctx := t.Context()

	content := []byte("hello")
	dir := writeTestCTF(t, map[ComponentVersion][]byte{{Name: "acme.org/app", Version: "1.0.0"}: content})
	archive, err := ctf.OpenCTFFromOSPath(dir, ctf.O_RDONLY)
	r.NoError(err)
	inner, err := oci.NewRepository(ocictf.WithCTF(ocictf.NewFromCTF(archive)), oci.WithTempDir(t.TempDir()))
	r.NoError(err)
	repo := &OCIRepository{repo: inner}

	got, err := repo.GetComponentVersion(ctx, "acme.org/app", "1.0.0")
	r.NoError(err)
	r.Equal("acme.org/app", got.Component.Name)

	data, err := repo.ResourceBytes(ctx, "acme.org/app", "1.0.0", testResourceName)
	r.NoError(err)
	r.Equal(content, data)
}

// TestOpenCTF opens a directory CTF and the same CTF as .tgz, lists its
// component versions, reads one template and checks that Close removes the
// temp dir and that extraction never touches the working directory.
func TestOpenCTF(t *testing.T) {
	var _ Repository = (*CTFRepository)(nil)

	app100 := ComponentVersion{Name: "acme.org/app", Version: "1.0.0"}
	app110 := ComponentVersion{Name: "acme.org/app", Version: "1.1.0"}
	other := ComponentVersion{Name: "acme.org/other", Version: "2.0.0"}
	dir := writeTestCTF(t, map[ComponentVersion][]byte{
		app100: []byte("replicas: 1"),
		app110: []byte("replicas: 2"),
		other:  []byte("replicas: 3"),
	})

	cases := []struct {
		name string
		path string
	}{
		{"directory", dir},
		{"tgz", tarGzDir(t, dir)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := require.New(t)
			ctx := t.Context()

			repo, err := OpenCTF(ctx, tc.path)
			r.NoError(err)
			r.NoDirExists("blobs")

			versions, err := repo.ComponentVersions(ctx)
			r.NoError(err)
			r.Equal([]ComponentVersion{app110, app100, other}, versions)

			desc, err := repo.GetComponentVersion(ctx, app110.Name, app110.Version)
			r.NoError(err)
			data, err := repo.ResourceBytes(ctx, desc.Component.Name, desc.Component.Version, testResourceName)
			r.NoError(err)
			r.Equal([]byte("replicas: 2"), data)

			r.NoError(repo.Close())
			r.NoDirExists(repo.tempDir)
		})
	}
}

func TestSplitScheme(t *testing.T) {
	cases := []struct {
		url       string
		wantBase  string
		wantPlain bool
	}{
		{"http://localhost:5000/my-components", "localhost:5000/my-components", true},
		{"https://ghcr.io/acme", "ghcr.io/acme", false},
		{"oci://ghcr.io/acme", "ghcr.io/acme", false},
		{"ghcr.io/acme", "ghcr.io/acme", false},
	}
	for _, tc := range cases {
		base, plain := splitScheme(tc.url)
		require.Equalf(t, tc.wantBase, base, "base for %q", tc.url)
		require.Equalf(t, tc.wantPlain, plain, "plainHTTP for %q", tc.url)
	}
}

func TestOCIRepository_CloseWithoutTempDir(t *testing.T) {
	// A repository with no owned temp dir (e.g. constructed directly) Closes cleanly.
	require.NoError(t, (&OCIRepository{}).Close())
}

func TestOpenRepository_CreatesAndRemovesTempDir(t *testing.T) {
	repo, err := OpenRepository("https://ghcr.io/acme")
	require.NoError(t, err)
	require.NotEmpty(t, repo.tempDir)
	require.DirExists(t, repo.tempDir)

	require.NoError(t, repo.Close())
	require.NoDirExists(t, repo.tempDir)
}

const testOCIPath = "/v2/components/component-descriptors/acme.org/app/"

// writeTestRegistry pushes the component fixture through the OCI client.
func writeTestRegistry(t *testing.T, server *testregistry.Server, namespace string, content []byte) {
	t.Helper()
	base, plainHTTP := splitScheme(server.URL)
	resolver, err := urlresolver.New(
		urlresolver.WithBaseURL(base+"/"+namespace),
		urlresolver.WithPlainHTTP(plainHTTP),
		urlresolver.WithBaseClient(server.AuthClient()),
	)
	require.NoError(t, err)
	repo, err := oci.NewRepository(oci.WithResolver(resolver), oci.WithTempDir(t.TempDir()))
	require.NoError(t, err)
	writeTestComponents(t, repo, map[ComponentVersion][]byte{
		{Name: "acme.org/app", Version: "1.0.0"}: content,
	})
}

func TestOpenRepository_PlainHTTP(t *testing.T) {
	server := testregistry.New(t).Start()
	content := []byte("replicas: 2")
	writeTestRegistry(t, server, "components", content)

	repo, err := OpenRepository(server.URL + "/components")

	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, repo.Close()) })
	requireRegistryContents(t, repo, content)
}

func TestOpenRepository_HTTPS(t *testing.T) {
	server := testregistry.New(t).WithTLS().Start()
	content := []byte("replicas: 2")
	writeTestRegistry(t, server, "components", content)

	repo, err := OpenRepository(server.URL+"/components", WithAuthClient(server.AuthClient()))

	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, repo.Close()) })
	requireRegistryContents(t, repo, content)
}

func requireRegistryContents(t *testing.T, repo *OCIRepository, content []byte) {
	t.Helper()
	desc, err := repo.GetComponentVersion(t.Context(), "acme.org/app", "1.0.0")
	require.NoError(t, err)
	require.Equal(t, "acme.org/app", desc.Component.Name)
	require.Equal(t, "1.0.0", desc.Component.Version)
	data, err := repo.ResourceBytes(t.Context(), "acme.org/app", "1.0.0", testResourceName)
	require.NoError(t, err)
	require.Equal(t, content, data)
}

func TestOpen_OCIReference(t *testing.T) {
	t.Setenv("OCM_CONFIG", t.TempDir()+"/absent.yaml")
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	content := []byte("replicas: 3")
	server := testregistry.New(t).Start()
	writeTestRegistry(t, server, "components", content)
	ref := server.URL + "/components//acme.org/app:1.0.0"
	component, err := Open(t.Context(), ref)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, component.Close()) })
	require.Equal(t, ref, component.Ref)
	require.Equal(t, strings.TrimPrefix(server.URL, "http://")+"/components", component.BaseURL)
	require.Equal(t, "acme.org/app", component.Descriptor.Component.Name)
	require.Equal(t, "1.0.0", component.Descriptor.Component.Version)
	data, err := component.Repository.ResourceBytes(t.Context(), "acme.org/app", "1.0.0", testResourceName)
	require.NoError(t, err)
	require.Equal(t, content, data)
}

func TestOpenRepository_Authentication(t *testing.T) {
	server := testregistry.New(t).WithAuthentication("reader", "secret").Start()
	content := []byte("replicas: 1")
	writeTestRegistry(t, server, "components", content)

	t.Run("anonymous requests are rejected", func(t *testing.T) {
		repo, err := OpenRepository(server.URL + "/components")
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, repo.Close()) })

		_, err = repo.GetComponentVersion(t.Context(), "acme.org/app", "1.0.0")

		require.ErrorIs(t, err, auth.ErrBasicCredentialNotFound)
	})

	t.Run("valid credentials allow descriptor and resource reads", func(t *testing.T) {
		repo, err := OpenRepository(server.URL+"/components", WithAuthClient(server.AuthClient()))
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, repo.Close()) })

		requireRegistryContents(t, repo, content)
	})
}

func TestOCIRepository_RegistryErrors(t *testing.T) {
	content := []byte("replicas: 1")
	var denyBlob atomic.Bool
	server := testregistry.New(t).
		WithMiddleware(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if denyBlob.Load() && req.URL.Path == testOCIPath+"blobs/"+digest.FromBytes(content).String() {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				next.ServeHTTP(w, req)
			})
		}).Start()
	writeTestRegistry(t, server, "components", content)
	repo, err := OpenRepository(server.URL + "/components")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, repo.Close()) })

	t.Run("missing resource", func(t *testing.T) {
		data, err := repo.ResourceBytes(t.Context(), "acme.org/app", "1.0.0", "missing")
		require.Nil(t, data)
		require.ErrorIs(t, err, ErrResourceLookup)
	})
	t.Run("blob download denied", func(t *testing.T) {
		denyBlob.Store(true)
		t.Cleanup(func() { denyBlob.Store(false) })
		data, err := repo.ResourceBytes(t.Context(), "acme.org/app", "1.0.0", testResourceName)
		require.Nil(t, data)
		require.ErrorIs(t, err, ErrResourceRead)
		var response *errcode.ErrorResponse
		require.ErrorAs(t, err, &response)
		require.Equal(t, http.StatusForbidden, response.StatusCode)
	})
}

func TestOpenRepository_InvalidURLCleansUp(t *testing.T) {
	tempDir := t.TempDir()
	t.Setenv("TMPDIR", tempDir)
	repo, err := OpenRepository("https://")
	require.ErrorIs(t, err, ErrInvalidReference)
	require.Nil(t, repo)
	entries, err := os.ReadDir(tempDir)
	require.NoError(t, err)
	require.Empty(t, entries)
}
