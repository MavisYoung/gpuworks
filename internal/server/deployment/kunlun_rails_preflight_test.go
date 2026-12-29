package deployment

import (
	"errors"
	"fmt"
	"testing"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/api/dto"
	"gpuworks.ai/gpuworks/internal/server/bus"
	"gpuworks.ai/gpuworks/internal/server/messages"
	"gpuworks.ai/gpuworks/internal/server/netplan"
	"gpuworks.ai/gpuworks/internal/server/network"
	"gpuworks.ai/gpuworks/internal/server/placement"
	"gpuworks.ai/gpuworks/internal/server/store"
	"gpuworks.ai/gpuworks/internal/testenv/memdb"
)

func setupMultiNodeHostRDMA(t *testing.T, vendor string, nodeNICs map[string][]proto.RDMAPort, extraIfaces map[string][]proto.NetInterface) (*Service, *store.Model) {
	t.Helper()
	st, err := store.Open(memdb.DSN(t, t.Name()), bus.New())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := New(Deps{Store: st})
	netSvc := network.New(st, network.StoreCatalog{Store: st})
	rdmaNet, err := netSvc.CreateNetwork(network.NetworkSpec{
		Name: "host-rdma", Roles: []string{netplan.RoleCompute}, Type: netplan.TypeHostRDMA,
	})
	if err != nil {
		t.Fatal(err)
	}
	cardName, archID, framework := "P800 OAM", "kl3", "xre"
	if vendor == "nvidia" {
		cardName, archID, framework = "H100", "sm_90", "cuda"
	}
	for rank, uuid := range []string{"node-a", "node-b"} {
		if _, err := st.RegisterNode(uuid, store.HashToken("token"), uuid); err != nil {
			t.Fatal(err)
		}
		inv := testManagement(fmt.Sprintf("192.0.2.%d", rank+10))
		inv.CrossHostDevices = map[string]bool{"/dev/xdrdrv": true}
		inv.Interfaces = append(inv.Interfaces, extraIfaces[uuid]...)
		inv.RDMAPorts = nodeNICs[uuid]
		if err := st.UpdateNodeStatus(uuid, proto.NodeStatus{
			Sys: proto.SysInfo{
				Hostname: uuid, OS: "linux", Arch: "amd64",
				RuntimeDriver: "docker", GPUVendor: vendor, Framework: framework,
			},
			Network: inv,
			GPUs: []proto.GPUInfo{
				{Index: 0, Name: cardName, Vendor: vendor, ArchID: archID, MemoryTotalBytes: 96 << 30, Healthy: true},
				{Index: 1, Name: cardName, Vendor: vendor, ArchID: archID, MemoryTotalBytes: 96 << 30, Healthy: true},
			},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := netSvc.Attach(rdmaNet.ID, network.AttachmentSpec{NodeUUID: uuid}); err != nil {
			t.Fatal(err)
		}
	}
	model, err := st.UpsertModel(&store.Model{
		Source: "huggingface", SourceID: "Qwen/Qwen3-0.6B", Name: "Qwen3-0.6B", WeightBytes: 1519182438,
		Meta: `{"model_type":"qwen3","num_hidden_layers":28,"hidden_size":1024,"num_attention_heads":16,"num_key_value_heads":8,"max_position_embeddings":40960}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	return svc, model
}

func TestKunlunMultiNodeAutoPopulatesPerRankBKCLRDMANICs(t *testing.T) {
	ifaces := map[string][]proto.NetInterface{
		"node-a": {
			{Name: "ens1f0", State: "up", SpeedMbps: 200000, Addrs: []string{"198.51.100.10/24"}},
			{Name: "ens1f1", State: "up", SpeedMbps: 200000, Addrs: []string{"198.51.100.11/24"}},
		},
		"node-b": {
			{Name: "enp8s0f0", State: "up", SpeedMbps: 200000, Addrs: []string{"198.51.100.20/24"}},
			{Name: "enp8s0f1", State: "up", SpeedMbps: 200000, Addrs: []string{"198.51.100.21/24"}},
		},
	}
	ports := map[string][]proto.RDMAPort{
		"node-a": {
			{Device: "mlx5_0", Port: 1, State: "ACTIVE", LinkLayer: "Ethernet", RateGbps: 200, NetDev: "ens1f0"},
			{Device: "mlx5_1", Port: 1, State: "ACTIVE", LinkLayer: "Ethernet", RateGbps: 200, NetDev: "ens1f1"},
		},
		"node-b": {
			{Device: "mlx5_0", Port: 1, State: "ACTIVE", LinkLayer: "Ethernet", RateGbps: 200, NetDev: "enp8s0f0"},
			{Device: "mlx5_1", Port: 1, State: "ACTIVE", LinkLayer: "Ethernet", RateGbps: 200, NetDev: "enp8s0f1"},
		},
	}
	svc, model := setupMultiNodeHostRDMA(t, "kunlunxin", ports, ifaces)

	req := dto.DeployRequest{
		Name: "kunlun-auto-rails", ModelID: model.ID, Engine: "sglang",
		TargetVendor: "kunlunxin", Image: "example/kunlun:sglang",
		NNodes: 2, NodeUUIDs: []string{"node-a", "node-b"},
		Placement: &placement.Document{TP: degree(4), PP: degree(1)},
	}

	// Evaluate succeeds without manual BKCL_RDMA_NICS and populates distinct per-node NICs in rail order.
	eval, err := svc.Evaluate(t.Context(), store.DefaultTenantID, dto.EvaluateRequest{DeployRequest: req})
	if err != nil {
		t.Fatalf("evaluate error: %v", err)
	}
	if !eval.OK || len(eval.RankCommands) != 2 {
		t.Fatalf("evaluate = OK:%v errors:%+v ranks:%d", eval.OK, eval.Errors, len(eval.RankCommands))
	}
	if got := eval.RankCommands[0].Env["BKCL_RDMA_NICS"]; got != "ens1f0,ens1f1" {
		t.Fatalf("rank 0 BKCL_RDMA_NICS = %q, want ens1f0,ens1f1", got)
	}
	if got := eval.RankCommands[1].Env["BKCL_RDMA_NICS"]; got != "enp8s0f0,enp8s0f1" {
		t.Fatalf("rank 1 BKCL_RDMA_NICS = %q, want enp8s0f0,enp8s0f1", got)
	}

	// Create passes launch preflight without manual BKCL_RDMA_NICS override.
	created, err := svc.Create(t.Context(), testCaller, req)
	if err != nil {
		t.Fatalf("create failed without manual BKCL_RDMA_NICS: %v", err)
	}
	if created.NNodes != 2 {
		t.Fatalf("created NNodes = %d, want 2", created.NNodes)
	}

	// Invalid manual override (even naming node-a's NIC globally, which node-b lacks) is rejected on evaluate and create.
	for name, override := range map[string]map[string]any{
		"unknown nic":         {"env": map[string]any{"BKCL_RDMA_NICS": "eth99"}},
		"mismatch on rank 1":  {"env": map[string]any{"BKCL_RDMA_NICS": "ens1f0,ens1f1"}},
		"empty rail entry":    {"env": map[string]any{"BKCL_RDMA_NICS": "ens1f0,"}},
	} {
		t.Run("reject-"+name, func(t *testing.T) {
			badReq := req
			badReq.Name = "bad-" + name
			badReq.ContainerOverrides = override
			badEval, err := svc.Evaluate(t.Context(), store.DefaultTenantID, dto.EvaluateRequest{DeployRequest: badReq})
			if err != nil {
				t.Fatalf("evaluate error: %v", err)
			}
			if badEval.OK || len(badEval.Errors) == 0 || badEval.Errors[0].Code != messages.ErrorRankTransportEnvInvalid {
				t.Fatalf("evaluate %s = OK:%v errors:%+v, want %s", name, badEval.OK, badEval.Errors, messages.ErrorRankTransportEnvInvalid)
			}
			_, err = svc.Create(t.Context(), testCaller, badReq)
			var product *messages.ProductError
			if !errors.As(err, &product) || product.Code() != messages.ErrorRankTransportEnvInvalid {
				t.Fatalf("create %s err = %v, want %s", name, err, messages.ErrorRankTransportEnvInvalid)
			}
		})
	}

	// Clearing BKCL_RDMA_NICS via env_unset is rejected by launch preflight with RANK_TRANSPORT_ENV_REQUIRED.
	unsetReq := req
	unsetReq.Name = "kunlun-unset-nics"
	unsetReq.ContainerOverrides = map[string]any{"env_unset": []any{"BKCL_RDMA_NICS"}}
	unsetEval, err := svc.Evaluate(t.Context(), store.DefaultTenantID, dto.EvaluateRequest{DeployRequest: unsetReq})
	if err != nil {
		t.Fatalf("evaluate unset error: %v", err)
	}
	if unsetEval.OK || len(unsetEval.Errors) == 0 || unsetEval.Errors[0].Code != messages.ErrorRankTransportEnv {
		t.Fatalf("evaluate unset = OK:%v errors:%+v, want %s", unsetEval.OK, unsetEval.Errors, messages.ErrorRankTransportEnv)
	}
	_, err = svc.Create(t.Context(), testCaller, unsetReq)
	var product *messages.ProductError
	if !errors.As(err, &product) || product.Code() != messages.ErrorRankTransportEnv {
		t.Fatalf("create unset err = %v, want %s", err, messages.ErrorRankTransportEnv)
	}
}

func TestKunlunMultiNodeRejectsRailWithoutUsableNetDev(t *testing.T) {
	for name, tc := range map[string]struct {
		ports  []proto.RDMAPort
		ifaces []proto.NetInterface
	}{
		"missing netdev": {
			ports:  []proto.RDMAPort{{Device: "mlx5_0", Port: 1, State: "ACTIVE", LinkLayer: "InfiniBand", RateGbps: 200, NetDev: ""}},
			ifaces: []proto.NetInterface{{Name: "ens1f0", State: "up", Addrs: []string{"198.51.100.20/24"}}},
		},
		"loopback netdev": {
			ports:  []proto.RDMAPort{{Device: "mlx5_0", Port: 1, State: "ACTIVE", LinkLayer: "Ethernet", RateGbps: 200, NetDev: "lo"}},
			ifaces: []proto.NetInterface{{Name: "lo", State: "up", Addrs: []string{"127.0.0.1/8"}}},
		},
		"inactive rail gap": {
			ports:  []proto.RDMAPort{{Device: "mlx5_0", Port: 1, State: "DOWN", LinkLayer: "Ethernet", RateGbps: 200, NetDev: "enp8s0f0"}},
			ifaces: []proto.NetInterface{{Name: "enp8s0f0", State: "down", Addrs: []string{"198.51.100.20/24"}}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			ifaces := map[string][]proto.NetInterface{
				"node-a": {{Name: "ens1f0", State: "up", SpeedMbps: 200000, Addrs: []string{"198.51.100.10/24"}}},
				"node-b": tc.ifaces,
			}
			ports := map[string][]proto.RDMAPort{
				"node-a": {{Device: "mlx5_0", Port: 1, State: "ACTIVE", LinkLayer: "Ethernet", RateGbps: 200, NetDev: "ens1f0"}},
				"node-b": tc.ports,
			}
			svc, model := setupMultiNodeHostRDMA(t, "kunlunxin", ports, ifaces)
			req := dto.DeployRequest{
				Name: "kunlun-bad-rail", ModelID: model.ID, Engine: "sglang",
				TargetVendor: "kunlunxin", Image: "example/kunlun:sglang",
				NNodes: 2, NodeUUIDs: []string{"node-a", "node-b"},
				Placement: &placement.Document{TP: degree(4), PP: degree(1)},
			}
			eval, err := svc.Evaluate(t.Context(), store.DefaultTenantID, dto.EvaluateRequest{DeployRequest: req})
			if err != nil {
				t.Fatalf("evaluate error: %v", err)
			}
			if eval.OK || len(eval.Errors) == 0 || eval.Errors[0].Code != messages.ErrorRankHostRDMA || eval.Errors[0].Params["node"] != "node-b" {
				t.Fatalf("evaluate = OK:%v errors:%+v, want %s on node-b", eval.OK, eval.Errors, messages.ErrorRankHostRDMA)
			}
			_, err = svc.Create(t.Context(), testCaller, req)
			var product *messages.ProductError
			if !errors.As(err, &product) || product.Code() != messages.ErrorRankHostRDMA || product.Params()["node"] != "node-b" {
				t.Fatalf("create err = %v, want %s on node-b", err, messages.ErrorRankHostRDMA)
			}
		})
	}
}

func TestNVIDIAMultiNodeHostRDMADoesNotEmitBKCLRDMANICs(t *testing.T) {
	ifaces := map[string][]proto.NetInterface{
		"node-a": {{Name: "ens1f0", State: "up", SpeedMbps: 200000, Addrs: []string{"198.51.100.10/24"}}},
		"node-b": {{Name: "enp8s0f0", State: "up", SpeedMbps: 200000, Addrs: []string{"198.51.100.20/24"}}},
	}
	ports := map[string][]proto.RDMAPort{
		"node-a": {{Device: "mlx5_0", Port: 1, State: "ACTIVE", LinkLayer: "Ethernet", RateGbps: 200, NetDev: "ens1f0"}},
		"node-b": {{Device: "mlx5_0", Port: 1, State: "ACTIVE", LinkLayer: "Ethernet", RateGbps: 200, NetDev: "enp8s0f0"}},
	}
	svc, model := setupMultiNodeHostRDMA(t, "nvidia", ports, ifaces)
	req := dto.DeployRequest{
		Name: "nvidia-rdma", ModelID: model.ID, Engine: "vllm",
		TargetVendor: "nvidia", Image: "example/nvidia:vllm",
		NNodes: 2, NodeUUIDs: []string{"node-a", "node-b"},
		Placement: &placement.Document{TP: degree(4), PP: degree(1)},
	}
	eval, err := svc.Evaluate(t.Context(), store.DefaultTenantID, dto.EvaluateRequest{DeployRequest: req})
	if err != nil {
		t.Fatalf("evaluate error: %v", err)
	}
	if !eval.OK || len(eval.RankCommands) != 2 {
		t.Fatalf("evaluate = OK:%v errors:%+v ranks:%d", eval.OK, eval.Errors, len(eval.RankCommands))
	}
	for rank, cmd := range eval.RankCommands {
		if _, present := cmd.Env["BKCL_RDMA_NICS"]; present {
			t.Fatalf("nvidia rank %d unexpectedly emitted BKCL_RDMA_NICS: %v", rank, cmd.Env)
		}
		if cmd.Env["NCCL_IB_HCA"] != "mlx5_0:1" {
			t.Fatalf("nvidia rank %d NCCL_IB_HCA = %q, want mlx5_0:1", rank, cmd.Env["NCCL_IB_HCA"])
		}
	}
}
