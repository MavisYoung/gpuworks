package modelscan

import (
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
	"testing"

	"gpuworks.ai/gpuworks/pkg/model/modelmetadata"
)

// Fields from engine/weights/dsw.h in MiaAI-Lab/DeepSeek-V4.1-Flash-1214-4x-DGX-Sparks
// at 2f87081. Checked against all four headers of the ModelScope 1214 Pico
// export at 4a59075e. Keep the header offsets but shrink the payload for tests.
func dswFile(rank, world uint32, model string) string {
	b := make([]byte, 8192)
	copy(b, "DSGB10W1")
	le := binary.LittleEndian
	le.PutUint32(b[8:], 2)
	le.PutUint32(b[12:], 4096)
	le.PutUint32(b[16:], rank)
	le.PutUint32(b[20:], world)
	le.PutUint64(b[56:], uint64(len(b)))
	copy(b[72:136], model)
	return string(b)
}

func TestDSWScanAndOwnership(t *testing.T) {
	const config = `{"architectures":["ExampleForCausalLM"]}`
	files := map[string]string{
		"split/west/config.json":                         config,
		"split/west/vision/config.json":                  config,
		"split/west/vision/model.safetensors.index.json": `{"weight_map":{"x":"vision.safetensors"}}`,
		"split/west/vision/vision.safetensors":           "weights",
		"single/any-name.dsw":                            dswFile(0, 1, "solo"),
	}
	for rank, dir := range []string{"north", "east", "south", "west"} {
		files["split/"+dir+"/weights.DSW"] = dswFile(uint32(rank), 4, "split")
		files["flat/"+dir+".dsw"] = dswFile(uint32(rank), 4, "flat")
	}
	root := writeModelFiles(t, files)
	scan, err := Scan(t.Context(), root, Options{MaxDepth: 8})
	if err != nil {
		t.Fatal(err)
	}
	got := byRel(scan)
	if len(scan.Candidates) != 3 {
		t.Fatalf("expected three separate models: %+v", scan.Candidates)
	}
	for _, name := range []string{"single", "flat", "split"} {
		if c := got[name]; c.Format != "dsw" || c.Incomplete {
			t.Errorf("%s: %+v", name, c)
		}
		for _, scope := range []string{root, ""} {
			in, err := InspectDir(t.Context(), scope, p(root, name))
			if err != nil || !in.HasDeclaredFiles() || in.Complete() {
				t.Fatalf("%s: admission or removal changed: %+v %v", name, in.Findings, err)
			}
			if name == "split" && (in.Report.ConfigRaw != config || !slices.Equal(in.Report.Tasks, []string{"text-generation"})) {
				t.Errorf("lost nested metadata: %+v", in.Report)
			}
		}
	}
	for _, name := range []string{"split/west", "split/west/vision"} {
		in, err := InspectDir(t.Context(), root, p(root, name))
		if err != nil || !hasFinding(in, modelmetadata.CheckModelComponent) || in.HasDeclaredFiles() {
			t.Errorf("%s exposed as a model: %+v %v", name, in.Findings, err)
		}
	}
}

func TestDSWGroupEvidence(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files map[string]string
	}{
		{"renamed non-DSW", map[string]string{"config.json": `{"model_type":"bert"}`, "project.dsw": strings.Repeat("x", 8192)}},
		{"truncated", map[string]string{"part.dsw": dswFile(0, 1, "one")[:4096]}},
		{"duplicate rank", map[string]string{"a.dsw": dswFile(0, 2, "one"), "b.dsw": dswFile(0, 2, "one")}},
		{"out of range", map[string]string{"a.dsw": dswFile(3, 2, "one")}},
		{"huge group", map[string]string{"a.dsw": dswFile(0, ^uint32(0), "one")}},
		{"different counts", map[string]string{"a.dsw": dswFile(0, 2, "one"), "b.dsw": dswFile(1, 3, "one")}},
		{"different models", map[string]string{"a/x.dsw": dswFile(0, 2, "one"), "b/y.dsw": dswFile(1, 2, "two")}},
		{"partial node", map[string]string{"slice/file.dsw": dswFile(0, 4, "one")}},
		{"unfinished", map[string]string{"full.dsw": dswFile(0, 1, "one"), "pending.part": "download"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, err := InspectDir(t.Context(), "", writeModelFiles(t, tc.files))
			if err != nil || in.HasDeclaredFiles() || in.Complete() {
				t.Fatalf("unexpected admission: %+v %v", in, err)
			}
		})
	}
}

// A missing DSW file cannot turn an auxiliary vision tower into an
// independent model or make a different checkpoint a component by name.
func TestDSWMissingRank(t *testing.T) {
	for _, independent := range []bool{false, true} {
		t.Run(fmt.Sprintf("independent=%v", independent), func(t *testing.T) {
			files := map[string]string{}
			for i := 0; i < 4; i++ {
				dir := fmt.Sprintf("pack/shard%d", i)
				files[fmt.Sprintf("%s/aux/data-%d.bin", dir, i)] = "data"
				if i != 0 {
					files[fmt.Sprintf("%s/part%d.dsw", dir, i)] = dswFile(uint32(i), 4, "model")
				}
			}
			sub := "pack/shard0/vision"
			if independent {
				sub = "pack/shard0"
			}
			files[sub+"/config.json"] = `{"model_type":"bert"}`
			files[sub+"/model.safetensors"] = "weights"
			root := writeModelFiles(t, files)
			scan, err := Scan(t.Context(), root, Options{MaxDepth: 8})
			if err != nil {
				t.Fatal(err)
			}
			got := byRel(scan)
			if !got["pack"].Incomplete || !strings.Contains(got["pack"].IncompleteReason, "shard0/part0.dsw") {
				t.Errorf("lost missing rank: %+v", scan.Candidates)
			}
			_, visible := got[sub]
			in, err := InspectDir(t.Context(), root, p(root, sub))
			if err != nil || visible != independent || in.HasDeclaredFiles() != independent || in.Report.Component == independent {
				t.Errorf("wrong ownership: %+v %v", in.Report, err)
			}
		})
	}
}
