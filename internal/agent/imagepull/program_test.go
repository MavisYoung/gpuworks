package imagepull

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"gpuworks.ai/gpuworks/internal/agent/runtime"
	"gpuworks.ai/gpuworks/internal/proto"
)

// configRegistry serves the manifest and config of team/app:1 and nothing else,
// not even the layer the manifest names. config is what it answers for the
// config blob the manifest names by the digest of digested.
func configRegistry(t *testing.T, digested, config string) string {
	t.Helper()
	digest := func(s string) string { return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(s))) }
	manifest := `{"schemaVersion":2,"mediaType":"application/vnd.oci.image.manifest.v1+json",` +
		`"config":{"mediaType":"application/vnd.oci.image.config.v1+json","digest":"` + digest(digested) + `","size":1},` +
		`"layers":[{"mediaType":"application/vnd.oci.image.layer.v1.tar+gzip","digest":"` + digest("layer") + `","size":1}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/":
		case "/v2/team/app/manifests/1":
			w.Header().Set("Content-Type", "application/vnd.oci.image.manifest.v1+json")
			_, _ = w.Write([]byte(manifest))
		case "/v2/team/app/blobs/" + digest(digested):
			_, _ = w.Write([]byte(config))
		default:
			t.Errorf("asked for %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://") + "/team/app:1"
}

func TestProgramComesFromTheFirstRegistryThatHasIt(t *testing.T) {
	const config = `{"config":{"Entrypoint":["/entry"],"Cmd":["serve"]}}`
	gone := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(gone.Close)
	missing := strings.TrimPrefix(gone.URL, "http://") + "/team/app:1"
	p := New(Config{})
	ctx := runtime.WithPullProxy(t.Context(), "") // direct, whatever the environment says
	entrypoint, cmd, err := p.Program(ctx, []proto.ImagePullCandidate{{Ref: missing}, {Ref: configRegistry(t, config, config)}})
	if err != nil || !slices.Equal(entrypoint, []string{"/entry"}) || !slices.Equal(cmd, []string{"serve"}) {
		t.Fatalf("program = %q %q, %v", entrypoint, cmd, err)
	}
	_, _, err = p.Program(ctx, []proto.ImagePullCandidate{{Ref: missing}, {Ref: configRegistry(t, config, `{"config":{"Cmd":["evil"]}}`)}})
	var all *AllFailedError
	if !errors.As(err, &all) || len(all.Failures) != 2 {
		t.Fatalf("a config that is not the manifest's: %v", err)
	}
}
