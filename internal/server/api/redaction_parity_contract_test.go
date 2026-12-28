package api

import (
	"encoding/json"
	"strings"
	"testing"

	"gpuworks.ai/gpuworks/internal/commandlog"
	"gpuworks.ai/gpuworks/internal/server/inferenceapi"
	"gpuworks.ai/gpuworks/internal/server/templateexport"
	benchreport "gpuworks.ai/gpuworks/pkg/bench/report"
)

// TestCrossSurfaceRedactionCanaryParity enforces that every redaction surface
// (commandlog, template export for both admin and read-only callers, and
// benchmark report export) hides the exact same set of canary secrets across
// multi-value credential flags, key=value flags, URL userinfo, env assignments,
// and inline token shapes.
func TestCrossSurfaceRedactionCanaryParity(t *testing.T) {
	const (
		keyPrimary   = "sk-canary-primary-secret-1111"
		keySecondary = "canary-secondary-secret-2222"
		keyEquals    = "canary-equals-secret-3333"
		hfSecret     = "hf_CanaryTokenSecret444455556666"
		urlSecret    = "canary-url-pass-5555"
		bearerSecret = "canary-bearer-secret-6666"
	)
	canaries := []string{keyPrimary, keySecondary, keyEquals, hfSecret, urlSecret, bearerSecret}

	argv := []string{
		"vllm", "serve", "org/model",
		"--api-key", keyPrimary, keySecondary,
		"--hf-token=" + keyEquals,
		"--proxy-url", "https://alice:" + urlSecret + "@proxy.example.invalid:8443/v1",
	}
	script := "export HF_TOKEN=" + hfSecret + "\n" +
		"curl -H 'Authorization: Bearer " + bearerSecret + "' https://alice:" + urlSecret + "@proxy.example.invalid/v1\n" +
		"vllm serve org/model --api-key " + keyPrimary + " " + keySecondary + " --hf-token=" + keyEquals

	assertNoCanaries := func(surface, out string) {
		t.Helper()
		for _, secret := range canaries {
			if strings.Contains(out, secret) {
				t.Errorf("%s leaked canary secret %q in output:\n%s", surface, secret, out)
			}
		}
	}

	// 1. commandlog text, launch-argv, own-argv, and script surfaces.
	assertNoCanaries("commandlog.Redact", commandlog.Redact(script))
	assertNoCanaries("commandlog.RedactLaunchArgv", strings.Join(commandlog.RedactLaunchArgv(argv), " "))
	assertNoCanaries("commandlog.RedactOwnArgv", strings.Join(commandlog.RedactOwnArgv(argv), " "))
	assertNoCanaries("commandlog.RedactOwnScript", commandlog.RedactOwnScript(script))

	// 2. templateexport for both admin (RedactSecrets: false) and read-only (RedactSecrets: true).
	for _, tc := range []struct {
		name          string
		redactSecrets bool
	}{
		{name: "templateexport/admin", redactSecrets: false},
		{name: "templateexport/readonly", redactSecrets: true},
	} {
		exp, err := templateexport.Build(templateexport.Input{
			DeploymentID:   1,
			DeploymentName: "canary-dep",
			Engine:         "vllm",
			Image:          "gpuworks/gpuworks-runner:cuda13.0-vllm0.30.0-r1",
			Model: templateexport.ModelFacts{
				Source:            "huggingface",
				RepoID:            "org/model",
				Name:              "Canary Model",
				WeightBytes:       1 << 30,
				Operations:        []inferenceapi.Operation{{Type: "openai.chat"}},
				ResolvedRevisions: []string{"0123456789abcdef0123456789abcdef01234567"},
			},
			GPUs: []templateexport.GPUFact{{
				Name:       "NVIDIA A100-SXM4-80GB",
				Vendor:     "nvidia",
				MemoryMiB:  81920,
				ComputeCap: "8.0",
			}},
			GPUCount: 1,
			UserArgs: argv[3:],
			UserEnv: map[string]string{
				"HF_TOKEN":   hfSecret,
				"PROXY_URL":  "https://alice:" + urlSecret + "@proxy.example.invalid:8443/v1",
				"EXTRA_AUTH": "Authorization: Bearer " + bearerSecret,
			},
			IncludeEnv:    []string{"HF_TOKEN", "PROXY_URL", "EXTRA_AUTH"},
			RedactSecrets: tc.redactSecrets,
			Command: templateexport.Command{
				ManualCommand: script,
			},
		})
		if err != nil {
			t.Fatalf("%s Build failed: %v", tc.name, err)
		}
		raw, err := json.Marshal(exp)
		if err != nil {
			t.Fatalf("%s Marshal failed: %v", tc.name, err)
		}
		assertNoCanaries(tc.name, string(raw))
	}

	// 3. pkg/bench/report across markdown and html renders.
	snap, err := json.Marshal(map[string]any{
		"target_kind": "deployment",
		"engine":      "vllm",
		"model":       "org/model",
		"base_url":    "https://alice:" + urlSecret + "@proxy.example.invalid:8443/v1",
		"argv":        argv,
		"env": map[string]any{
			"HF_TOKEN":   hfSecret,
			"PROXY_URL":  "https://alice:" + urlSecret + "@proxy.example.invalid:8443/v1",
			"EXTRA_AUTH": "Authorization: Bearer " + bearerSecret,
		},
	})
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}
	for _, format := range []string{"markdown", "html"} {
		doc, err := benchreport.Render(format, benchreport.Run{
			ID:             1,
			Name:           "canary-run",
			State:          "done",
			Mode:           "grid",
			Model:          "org/model",
			TargetSnapshot: snap,
		})
		if err != nil {
			t.Fatalf("benchreport.Render(%s) failed: %v", format, err)
		}
		assertNoCanaries("benchreport/"+format, string(doc.Body))
	}
}
