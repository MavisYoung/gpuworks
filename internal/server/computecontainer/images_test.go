package computecontainer

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"testing"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/computecontainer/ccrow"
)

// imageFleet is saved image 7, being deleted; a method the test does not
// expect panics on the nil interface.
type imageFleet struct {
	Store
	TenantStore
	Nodes
	nodes   []uint // that hold it
	away    string // the node that is not connected
	exists  string // the node's answer to image.exists
	failing string // the method that fails
	steps   []string
}

func (f *imageFleet) DeletingSavedImagesAcrossTenants() ([]ccrow.SavedImage, error) {
	return []ccrow.SavedImage{{ID: 7, TenantID: 1, UserID: 1, Name: "mine", Ref: "ref", NodeIDs: f.nodes, Deleting: true}}, nil
}
func (f *imageFleet) ComputeContainerNodeNames([]uint) (map[uint]ccrow.NodeName, error) {
	return map[uint]ccrow.NodeName{1: {UUID: "a", Name: "node-a"}, 3: {UUID: "c", Name: "node-c"}}, nil
}
func (f *imageFleet) HasCap(node, _ string) bool { return node != f.away }
func (f *imageFleet) CallNode(_ context.Context, node, method string, _ any) (json.RawMessage, error) {
	f.steps = append(f.steps, node+" "+method)
	if method == f.failing {
		return nil, errors.New("the runtime hangs")
	}
	return json.RawMessage(f.exists), nil
}
func (f *imageFleet) RemoveSavedImage(uint) error {
	f.steps = append(f.steps, "forget it")
	return nil
}

func TestADeletedImageIsForgottenOnceItsFilesAreGone(t *testing.T) {
	const there, gone = `{"exists":true}`, `{"exists":false}`
	asked, removed := "a "+proto.RPCImageExists, "a "+proto.RPCImageRemove
	for name, c := range map[string]struct {
		fleet imageFleet
		steps []string
	}{
		"the node removes it first":   {imageFleet{nodes: []uint{1}, exists: there}, []string{asked, removed, "forget it"}},
		"removed on the node by hand": {imageFleet{nodes: []uint{1}, exists: gone}, []string{asked, "forget it"}},
		"no node holds it":            {imageFleet{}, []string{"forget it"}},
		"the node was deleted":        {imageFleet{nodes: []uint{2}}, []string{"forget it"}},
		"the node is away":            {imageFleet{nodes: []uint{1}, away: "a"}, nil},
		"the node cannot tell":        {imageFleet{nodes: []uint{1}, failing: proto.RPCImageExists}, []string{asked}},
		"the node answers nonsense":   {imageFleet{nodes: []uint{1}, exists: "?"}, []string{asked}},
		"the node fails to remove it": {imageFleet{nodes: []uint{1}, exists: there, failing: proto.RPCImageRemove}, []string{asked, removed}},
		"two nodes hold it":           {imageFleet{nodes: []uint{1, 3}, exists: gone}, []string{asked, "c " + proto.RPCImageExists, "forget it"}},
		"one of the two is away":      {imageFleet{nodes: []uint{1, 3}, exists: gone, away: "c"}, []string{asked}},
	} {
		t.Run(name, func(t *testing.T) {
			f := &c.fleet
			s := New(Config{Store: f, InTenant: func(uint) TenantStore { return f }, Nodes: f, Log: slog.New(slog.DiscardHandler)})
			if err := s.removeImages(context.Background()); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(f.steps, c.steps) {
				t.Errorf("did %v, want %v", f.steps, c.steps)
			}
		})
	}
}
