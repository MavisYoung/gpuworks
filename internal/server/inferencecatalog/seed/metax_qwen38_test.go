package seed

import (
	"context"
	"slices"
	"strings"
	"testing"

	"gpuworks.ai/gpuworks/internal/accelerator"
	"gpuworks.ai/gpuworks/internal/server/chipmatch"
	"gpuworks.ai/gpuworks/internal/server/placement"
)

func TestBuiltinQwen38MetaXN260Profiles(t *testing.T) {
	wantSpecs := []struct {
		name     string
		scenario string
		maxSeqs  string
		mtpSpec  string
	}{
		{
			name:     "w8a8-vllm-metax-n260",
			scenario: "balanced",
			maxSeqs:  "32",
			mtpSpec:  `{"method":"mtp","num_speculative_tokens":3}`,
		},
		{
			name:     "w8a8-vllm-metax-n260-latency",
			scenario: "latency",
			maxSeqs:  "16",
			mtpSpec:  `{"method":"mtp","num_speculative_tokens":4}`,
		},
	}

	for _, want := range wantSpecs {
		t.Run(want.name, func(t *testing.T) {
			_, spec := catalogSpec(t, "qwen/qwen3.8-27b", want.name)
			if spec.Engine != "vllm" {
				t.Errorf("engine = %q, want vllm", spec.Engine)
			}
			if spec.Scenario != want.scenario {
				t.Errorf("scenario = %q, want %q", spec.Scenario, want.scenario)
			}
			if spec.Weights.Quantization != "w8a8" {
				t.Errorf("quantization = %q, want w8a8", spec.Weights.Quantization)
			}
			if !strings.HasSuffix(spec.Image, ":maca3.9.0-vllm0.32.0-r1") {
				t.Errorf("image = %q, want maca3.9.0-vllm0.32.0-r1", spec.Image)
			}
			if len(spec.ImageSources) == 0 {
				t.Errorf("uncatalogued runner image %s must declare public image_sources", spec.Image)
			}
			if !slices.Equal(spec.Entrypoint, []string{"/opt/conda/bin/vllm", "serve"}) {
				t.Errorf("entrypoint = %v, want [/opt/conda/bin/vllm serve]", spec.Entrypoint)
			}
			// Card selection env belongs solely to the agent's device grant.
			for _, forbidden := range []string{"MACA_VISIBLE_DEVICES", "CUDA_VISIBLE_DEVICES"} {
				if _, ok := spec.Env[forbidden]; ok {
					t.Errorf("spec env must not set %s", forbidden)
				}
			}
			for k, v := range map[string]string{
				"METAX_W8A8_LMHEAD":                    "1",
				"MCCL_P2P_LL_THRESHOLD":                "524288",
				"VLLM_USE_V2_MODEL_RUNNER":             "1",
				"VLLM_METAX_DISABLE_ASYNC_OUTPUT":      "0",
				"VLLM_METAX_ENABLE_MRV2_HWQ_BALANCING": "1",
				"OMP_NUM_THREADS":                      "4",
			} {
				if spec.Env[k] != v {
					t.Errorf("env[%s] = %q, want %q", k, spec.Env[k], v)
				}
			}
			if !containsArgumentPair(spec.Args, "--max-num-seqs", want.maxSeqs) {
				t.Errorf("args missing --max-num-seqs %s: %v", want.maxSeqs, spec.Args)
			}
			if !containsArgumentPair(spec.Args, "--speculative-config", want.mtpSpec) {
				t.Errorf("args missing --speculative-config %s: %v", want.mtpSpec, spec.Args)
			}

			// Hardware predicate matches normalized and branded N260/MXN260 names, rejects others.
			if spec.GPUs.Vendor != accelerator.VendorMetaX {
				t.Fatalf("gpus = %+v, want vendor=%s", spec.GPUs, accelerator.VendorMetaX)
			}
			pred := chipmatch.Predicate{
				Vendor: spec.GPUs.Vendor,
				CC:     spec.GPUs.CC,
				Name:   spec.GPUs.Name,
				ArchID: spec.GPUs.ArchID,
			}
			for _, tc := range []struct {
				vendor string
				card   string
				match  bool
			}{
				{accelerator.VendorMetaX, "N260", true},
				{accelerator.VendorMetaX, "MetaX N260", true},
				{accelerator.VendorMetaX, "MXN260", true},
				{accelerator.VendorMetaX, "MetaX MXN260", true},
				{accelerator.VendorMetaX, "MXC550", false},
				{accelerator.VendorNVIDIA, "N260", false},
			} {
				gpu := chipmatch.ReportedGPU(accelerator.NormalizeGPUName(tc.card), tc.vendor, "", "")
				if got := chipmatch.Evaluate(gpu, pred).Matched; got != tc.match {
					t.Errorf("chipmatch(%s, %s) = %v, want %v", tc.vendor, tc.card, got, tc.match)
				}
			}

			// Placement resolver accepts 2x 64 GiB N260 on one node and rejects other topologies.
			res, err := placement.Resolve(context.Background(), spec.Placement.Resolver, placement.GPU{
				Count:        2,
				NNodes:       1,
				Vendor:       accelerator.VendorMetaX,
				Names:        []string{"MetaX N260", "MetaX N260"},
				MemoriesGiB:  []float64{64, 64},
				MinMemoryGiB: 64,
			})
			if err != nil {
				t.Fatalf("placement(2x64GiB) error: %v", err)
			}
			if res.Reason != "" {
				t.Fatalf("placement(2x64GiB) rejected: %s", res.Reason)
			}
			if res.GPUMemoryMiBPerDevice != 59000 {
				t.Errorf("gpu_memory_mib_per_device = %d, want 59000", res.GPUMemoryMiBPerDevice)
			}
			if res.Variables["TP_SIZE"] != int64(2) {
				t.Errorf("TP_SIZE = %v (%T), want int64(2)", res.Variables["TP_SIZE"], res.Variables["TP_SIZE"])
			}

			for _, bad := range []struct {
				count, nnodes int
				memGiB        float64
			}{
				{count: 1, nnodes: 1, memGiB: 64},
				{count: 4, nnodes: 1, memGiB: 64},
				{count: 2, nnodes: 2, memGiB: 64},
				{count: 2, nnodes: 1, memGiB: 48},
			} {
				names := make([]string, bad.count)
				mems := make([]float64, bad.count)
				for i := range names {
					names[i], mems[i] = "MetaX N260", bad.memGiB
				}
				r, err := placement.Resolve(context.Background(), spec.Placement.Resolver, placement.GPU{
					Count:        bad.count,
					NNodes:       bad.nnodes,
					Vendor:       accelerator.VendorMetaX,
					Names:        names,
					MemoriesGiB:  mems,
					MinMemoryGiB: bad.memGiB,
				})
				if err != nil {
					t.Fatalf("placement(%+v) error: %v", bad, err)
				}
				if r.Reason == "" {
					t.Errorf("placement(%+v) unexpectedly accepted", bad)
				}
			}
		})
	}
}
