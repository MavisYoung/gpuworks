package docker

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gpuworks.ai/gpuworks/internal/agent/runtime"
)

// A failed run can leave an empty --cidfile with or without a container.
// Only the daemon knows the ID, and the name can already belong to another run.
func TestEmptyCIDReconciliation(t *testing.T) {
	const id = "e573c4f5305b0eb09e6a93a5594fb59b59b65a522126706ee900f48693f46239"
	for _, tc := range []struct {
		name, inspect          string
		killed, freed, removed bool
	}{
		{"created", "owned", false, true, true},
		{"retried after name reuse", "retry", false, true, true},
		{"no container", "absent", false, true, false},
		{"different launch", "other", false, false, false},
		{"inspect failed", "offline", false, false, false},
		{"killed before creation", "absent", true, false, false},
		{"killed after creation", "owned", true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("STATE", dir)
			t.Setenv("OUTCOME", tc.inspect)
			t.Setenv("KILL", fmt.Sprint(tc.killed))
			t.Setenv("CONTAINER", id)
			installFakeDocker(t, `case "$1" in
run)
 for arg do
  case "$arg" in gpuworks.run-attempt=*) echo "${arg#*=}" >"$STATE/attempt";; esac
 done
 while [ "$1" != --cidfile ]; do shift; done
 : > "$2"
 if [ "$KILL" = true ]; then kill -KILL $$; fi
 exit 125;;
container)
 case "$OUTCOME" in
 absent) echo 'Error: No such container' >&2; exit 1;;
 offline) echo 'cannot connect to Docker daemon' >&2; exit 1;;
 owned|retry) attempt=$(cat "$STATE/attempt")
   if [ -e "$STATE/removed" ]; then attempt=replacement; fi;;
 other) attempt=other;;
 esac
 printf '{"Id":"%s","Image":"sha256:abc","Config":{"Labels":{"gpuworks.run-attempt":"%s"}}}\n' "$CONTAINER" "$attempt";;
rm) echo "$*" >>"$STATE/removed"
 if [ "$OUTCOME" = retry ] && [ ! -e "$STATE/first" ]; then touch "$STATE/first"; exit 1; fi;;
*) exit 1;;
esac`)
			driver := New()
			spec := runtime.WorkloadSpec{Name: "demo", Image: "model", Labels: map[string]string{"gpuworks.instance": "same"}}
			if _, err := driver.Run(t.Context(), spec); err == nil {
				t.Fatal("expected a failed run")
			}
			if len(spec.Labels) != 1 {
				t.Fatal("run modified the desired labels")
			}
			if tc.inspect == "retry" {
				if _, err := driver.Status(t.Context(), spec.Name); err == nil || !strings.Contains(err.Error(), "cleanup pending") {
					t.Fatalf("first removal: %v", err)
				}
			}
			err := driver.Remove(t.Context(), spec.Name)
			if !tc.freed && errors.Is(err, runtime.ErrContainerNotFound) {
				t.Fatal("unconfirmed creation reported as a missing container")
			}
			if (err == nil) != tc.freed {
				t.Fatalf("remove=%v, want released=%t", err, tc.freed)
			}
			data, err := os.ReadFile(filepath.Join(dir, "removed"))
			if tc.removed {
				want := "rm -f " + id
				if tc.inspect == "retry" {
					want += "\n" + want
				}
				if err != nil || strings.TrimSpace(string(data)) != want {
					t.Fatalf("removed %q, %v; must remove only the proven ID", data, err)
				}
			} else if !os.IsNotExist(err) {
				t.Fatalf("unexpected removal %q, %v", data, err)
			}
			driver.runMu.Lock()
			pending := driver.pendingRuns[spec.Name] != nil
			driver.runMu.Unlock()
			if pending == tc.freed {
				t.Fatalf("pending=%v, want released=%v", pending, tc.freed)
			}
		})
	}
}
