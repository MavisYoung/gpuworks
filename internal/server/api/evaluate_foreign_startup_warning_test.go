package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/messages"
	"gpuworks.ai/gpuworks/internal/server/scheduler"
	"gpuworks.ai/gpuworks/internal/server/store"
)

// Reproduces the GWKS-1233 POST /api/v1/evaluate wire contract on an H20-3e
// node where GPU 0 is operator-enabled with 122.5 GiB held outside the
// platform and GPU 5 is held outside without operator enable.
func TestEvaluateWarnsOnWholeCardForeignOccupancyAndRefusesUnenabledCard(t *testing.T) {
	const h20Total int64 = 143771 << 20
	rig := newTokenRig(t)
	t.Cleanup(func() { _ = rig.st.Close() })
	node, err := rig.st.RegisterNode("h20-eval-foreign", store.HashToken("h20-eval-foreign"), "172-30-8-111")
	if err != nil {
		t.Fatal(err)
	}
	if err := rig.st.UpdateNodeStatus(node.UUID, proto.NodeStatus{
		Sys: proto.SysInfo{
			OS: "linux", Arch: "amd64", RuntimeDriver: "docker",
			GPUVendor: "nvidia", Framework: "cuda", FrameworkVersion: "13.0",
			PartitionSafetyProtocol: proto.PartitionSafetyForeignTracked,
		},
		GPUs: []proto.GPUInfo{
			{Index: 0, UUID: "GPU-h20-0", PCIeBDF: "0000:10:00.0", Name: "NVIDIA H20-3e", Vendor: "nvidia", ArchID: "sm_90", ComputeCapability: "9.0",
				MemoryTotalBytes: h20Total, Healthy: true, HealthStatus: "OK",
				ForeignProcesses: []proto.CardProcess{{PID: 1001, Name: "VLLM::EngineCore", MemoryBytes: 131485138944}}},
			{Index: 5, UUID: "GPU-h20-5", PCIeBDF: "0000:50:00.0", Name: "NVIDIA H20-3e", Vendor: "nvidia", ArchID: "sm_90", ComputeCapability: "9.0",
				MemoryTotalBytes: h20Total, Healthy: true, HealthStatus: "OK",
				ForeignProcesses: []proto.CardProcess{{PID: 1005, Name: "VLLM::EngineCore", MemoryBytes: 131485138944}}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	stored, err := rig.st.NodeWithGPUs(node.UUID)
	if err != nil {
		t.Fatal(err)
	}
	gpu0, ok := stored.GPUByIndex(0)
	if !ok {
		t.Fatal("missing GPU 0")
	}
	if _, err := rig.st.SetCardScheduling(node.UUID, gpu0.Ident, store.CardSchedulingSchedulable); err != nil {
		t.Fatal(err)
	}
	model, err := rig.st.UpsertModel(&store.Model{
		Source: "huggingface", SourceID: "Qwen/Qwen3-14B", Revision: "main",
		Name: "Qwen/Qwen3-14B", WeightBytes: int64(27.5 * float64(int64(1)<<30)),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rig.st.UpsertModelFile(&store.ModelFile{
		ModelID: model.ID, StorageID: rig.st.DefaultLocalStorageID(), NodeID: stored.ID,
		State: proto.MFPresent, Path: "/models/qwen3-14b", SizeBytes: model.WeightBytes, Revision: model.Revision,
	}); err != nil {
		t.Fatal(err)
	}

	evalOn := func(gpuIndex int) struct {
		OK       bool               `json:"ok"`
		Warnings []messages.Warning `json:"warnings"`
		Plan     struct {
			OK      bool `json:"ok"`
			Message struct {
				Code string `json:"code"`
			} `json:"message"`
		} `json:"plan"`
	} {
		t.Helper()
		body := fmt.Sprintf(`{"name":"foreign-14b","served_name":"foreign-14b","model_id":%d,"engine":"vllm","image":"example/vllm:test","quick_params":{"dtype":"bfloat16","max_model_len":1024,"gpu_memory_utilization":0.55},"placement_mode":"manual","node_uuid":%q,"placement":{"gpus":[%d]},"nnodes":1,"replicas":1}`,
			model.ID, node.UUID, gpuIndex)
		rec := rig.do(rig.session, http.MethodPost, "/api/v1/evaluate", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("evaluate GPU %d = %d %s", gpuIndex, rec.Code, rec.Body)
		}
		var out struct {
			OK       bool               `json:"ok"`
			Warnings []messages.Warning `json:"warnings"`
			Plan     struct {
				OK      bool `json:"ok"`
				Message struct {
					Code string `json:"code"`
				} `json:"message"`
			} `json:"plan"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode evaluate GPU %d: %v (%s)", gpuIndex, err, rec.Body)
		}
		return out
	}

	// GPU 0 (operator-enabled, 122.5 GiB held outside): admitted per ADR 0068,
	// with PLANNING_FOREIGN_OCCUPANCY_STARTUP surfaced in warnings.
	on0 := evalOn(0)
	if !on0.OK || !on0.Plan.OK {
		t.Fatalf("GPU 0 evaluate = %+v, want ok=true", on0)
	}
	var found *messages.Warning
	for i := range on0.Warnings {
		if on0.Warnings[i].Code == messages.WarningPlanningForeignOccupancyStartup {
			found = &on0.Warnings[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("GPU 0 evaluate missing %s warning: %+v", messages.WarningPlanningForeignOccupancyStartup, on0.Warnings)
	}
	if found.Params["gpus"] != "0" || found.Params["foreign_gib"] != "122.5" || found.Params["required_gib"] != "77.2" || found.Params["available_gib"] != "17.9" {
		t.Fatalf("GPU 0 warning params = %+v", found.Params)
	}

	// GPU 5 (not operator-enabled, 122.5 GiB held outside): refused outright.
	on5 := evalOn(5)
	if on5.OK || on5.Plan.OK || on5.Plan.Message.Code != scheduler.ReasonGPUsHeldOutsidePlatform {
		t.Fatalf("GPU 5 evaluate = %+v, want refused with %s", on5, scheduler.ReasonGPUsHeldOutsidePlatform)
	}
}
