package workspace

import (
	"context"
	"errors"
	"path"
	"slices"
	"strings"
	"time"

	"gpuworks.ai/gpuworks/internal/proto"
	"gpuworks.ai/gpuworks/internal/server/api/dto"
	"gpuworks.ai/gpuworks/internal/server/messages"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// Create checks a request, stores the workspace and starts it.
func (s *Service) Create(ctx context.Context, c Caller, req dto.WorkspaceCreateRequest) (wsrow.Workspace, error) {
	ws, asked, err := s.requested(ctx, c, req)
	if err != nil {
		return ws, err
	}
	if ws.WebPasswordHash, err = webPassword(req.WebPassword); err != nil {
		return ws, err
	}
	policy := s.Store.WorkspacePolicy()
	if err := publicAllowed(policy, ws.Ports...); err != nil {
		return ws, err
	}
	volume, created, err := s.requestedVolume(c, req, policy)
	if err != nil {
		return ws, err
	}
	if created == nil && volume != nil {
		ws.VolumeID = volume.ID
	}
	p, err := s.plan(ctx, policy, ws, volume, asked)
	if err != nil {
		return ws, err
	}
	claim, err := p.claim(s, c, req.Wait)
	if err != nil {
		return ws, err
	}
	out, err := c.Writes(c.TenantID).CreateWorkspace(ws, created, claim)
	return out, s.startRefusal(ws, p, err)
}

// Start starts a stopped workspace, with other cards when req asks for them.
func (s *Service) Start(ctx context.Context, c Caller, id string, req dto.WorkspaceStartRequest) (wsrow.Workspace, error) {
	ws, err := s.Allow(c, id, ActionStart)
	if err != nil {
		return ws, err
	}
	asked := ws.Want
	if req.GPU != nil {
		if asked, err = s.requestedCards(ctx, *req.GPU); err != nil {
			return ws, err
		}
	}
	volume, err := s.volumeOf(ws)
	if err != nil {
		return ws, err
	}
	p, err := s.plan(ctx, s.Store.WorkspacePolicy(), ws, volume, asked)
	if err != nil {
		return ws, err
	}
	claim, err := p.claim(s, c, req.Wait)
	if err != nil {
		return ws, err
	}
	out, err := c.Writes(ws.TenantID).StartWorkspace(id, claim)
	return out, s.startRefusal(ws, p, err)
}

// requested is the workspace a create request describes, and its cards.
func (s *Service) requested(ctx context.Context, c Caller, req dto.WorkspaceCreateRequest) (wsrow.Workspace, wsrow.Want, error) {
	ws := wsrow.Workspace{TenantID: c.TenantID, UserID: c.UserID, Name: strings.TrimSpace(req.Name), Template: strings.TrimSpace(req.Template)}
	var asked wsrow.Want
	if err := checkName("name", ws.Name); err != nil {
		return ws, asked, err
	}
	var err error
	if ws.Image, err = s.requestedImage(c, req.Image); err != nil {
		return ws, asked, err
	}
	if ws.Entrypoint, err = arguments("entrypoint", req.Entrypoint); err != nil {
		return ws, asked, err
	}
	if ws.Command, err = arguments("command", req.Command); err != nil {
		return ws, asked, err
	}
	if ws.Env, err = environment(req.Env); err != nil {
		return ws, asked, err
	}
	if ws.Ports, err = ports(req.Ports); err != nil {
		return ws, asked, err
	}
	if ws.SSHUser, err = sshUser(req.SSHUser); err != nil {
		return ws, asked, err
	}
	if ws.Mounts, err = s.requestedMounts(req.Mounts); err != nil {
		return ws, asked, err
	}
	asked, err = s.requestedCards(ctx, req.GPU)
	return ws, asked, err
}

// requestedImage is the image a create request names. One saved from a
// workspace holds its user's files: only that user and the administrators may
// start from it, and to anyone else there is none.
func (s *Service) requestedImage(c Caller, asked string) (string, error) {
	ref, err := image(asked)
	if err != nil || !proto.IsWorkspaceImage(ref) {
		return ref, err
	}
	saved, err := s.InTenant(c.TenantID).SavedImages()
	if err != nil {
		return "", err
	}
	for _, i := range saved {
		if i.Ref == ref && (i.UserID == c.UserID || c.administers(c.TenantID)) {
			return ref, nil
		}
	}
	return "", notFound("image")
}

func (s *Service) requestedCards(ctx context.Context, g dto.WorkspaceGPURequest) (wsrow.Want, error) {
	out, err := want(g)
	if err != nil || g.NodeUUID == "" {
		return out, err
	}
	nodes, err := s.fleet.read(ctx)
	if err != nil {
		return out, err
	}
	for _, n := range nodes {
		if n.UUID == g.NodeUUID {
			out.NodeID = n.ID
			return out, nil
		}
	}
	return out, notFound("node")
}

// requestedMounts gives each mount its place in the container, fixed from
// then on: renaming a model does not move the user's paths.
func (s *Service) requestedMounts(list []dto.WorkspaceMountRequest) ([]wsrow.Mount, error) {
	out, err := mounts(list)
	if err != nil || len(out) == 0 {
		return out, err
	}
	var modelIDs []uint
	for _, m := range out {
		if m.Kind == wsrow.MountModel {
			modelIDs = append(modelIDs, m.RefID)
		}
	}
	models, err := s.Store.ModelNames(modelIDs)
	if err != nil {
		return nil, err
	}
	shared, err := s.sharedDirs()
	if err != nil {
		return nil, err
	}
	taken := map[string]bool{}
	for i, m := range out {
		root, name := modelsTarget, models[m.RefID]
		if m.Kind == wsrow.MountShared {
			root, name = sharedTarget, shared[m.RefID].Name
		}
		if name == "" {
			return nil, notFound(m.Kind)
		}
		out[i].Target = path.Join(root, pathName(name))
		if taken[out[i].Target] {
			return nil, invalid("mounts", ReasonDuplicate)
		}
		taken[out[i].Target] = true
	}
	return out, nil
}

// pathName is name as one component of a path: "org/model" keeps its last part.
func pathName(name string) string {
	name = path.Base(path.Clean("/" + name))
	return strings.Map(func(r rune) rune {
		if r < ' ' || strings.ContainsRune(`:,\`, r) {
			return '-' // separators of a runtime's mount options
		}
		return r
	}, name)
}

// requestedVolume is the data volume a create request names, and the one to
// make when it asks for a new one (then both are set).
func (s *Service) requestedVolume(c Caller, req dto.WorkspaceCreateRequest, p wsrow.Policy) (volume, created *wsrow.Volume, err error) {
	v := req.Volume
	if v == nil {
		return nil, nil, nil
	}
	if v.ID != "" {
		row, err := s.FindVolume(c, v.ID)
		if err != nil {
			return nil, nil, err
		}
		if row.UserID != c.UserID {
			return nil, nil, notFound("volume")
		}
		return &row, nil, nil
	}
	row, err := s.newVolume(c, *v, req.Name, p)
	if err != nil {
		return nil, nil, err
	}
	return &row, &row, nil
}

func publicAllowed(p wsrow.Policy, list ...wsrow.Port) error {
	if !p.PublicPorts && slices.ContainsFunc(list, func(port wsrow.Port) bool {
		return port.Protocol == wsrow.PortHTTP && port.Visibility == wsrow.VisibilityPublic
	}) {
		return messages.NewProductError(messages.ErrorWorkspacePublicPortsOff, "this site allows no public ports", nil)
	}
	return nil
}

// plan is where a start may take its cards.
type plan struct {
	ws         wsrow.Workspace
	policy     wsrow.Policy
	want       wsrow.Want
	nodes      []Node // those the container and its volume leave open
	candidates []wsrow.Candidate
	refused    map[uint]string
	free       bool // some candidate seems to have the cards now
}

// plan reads the fleet for ws and ranks the nodes its start can use. An error
// is the server's own; a start no node can take is a plan without candidates.
func (s *Service) plan(ctx context.Context, policy wsrow.Policy, ws wsrow.Workspace, volume *wsrow.Volume, asked wsrow.Want) (plan, error) {
	p := plan{ws: ws, policy: policy}
	nodes, err := s.fleet.read(ctx)
	if err != nil {
		return p, err
	}
	bound := boundNode(ws, volume)
	for _, n := range nodes {
		if bound == 0 || n.ID == bound {
			p.nodes = append(p.nodes, n)
		}
	}
	if p.want, err = canonical(asked, nodes); err != nil {
		return p, err
	}
	shared, err := s.sharedDirs()
	if err != nil {
		return p, err
	}
	var volumeStorage uint
	if volume != nil {
		volumeStorage = volume.StorageID
	}
	reach, err := s.reachOf(volumeStorage, ws.Mounts, shared)
	if err != nil {
		return p, err
	}
	images, err := s.Store.NodesWithImage(ws.Image)
	if err != nil {
		return p, err
	}
	p.candidates, p.refused, p.free = Candidates(policy, p.nodes, p.want, reach.on, images)
	return p, nil
}

// boundNode is the one node ws can run on, 0 for any: its container and a
// local volume stay where they are.
func boundNode(ws wsrow.Workspace, volume *wsrow.Volume) uint {
	if ws.Created {
		return ws.NodeID
	}
	if volume != nil {
		return volume.NodeID
	}
	return 0
}

// canonical spells a request's cards the way the nodes report them, and gives
// named cards their model, so that everybody who waits for one kind of card
// waits in one queue.
func canonical(w wsrow.Want, nodes []Node) (wsrow.Want, error) {
	if w.Count == 0 {
		return w, nil
	}
	var kind *wsrow.NodeCard
	for _, n := range nodes {
		if w.NodeID != 0 && n.ID != w.NodeID {
			continue
		}
		for i := range n.Cards {
			card := &n.Cards[i]
			if !w.Matches(card.Vendor, card.Model) || (len(w.Indexes) > 0 && !slices.Contains(w.Indexes, card.Index)) {
				continue
			}
			if kind == nil {
				kind = card
			} else if len(w.Indexes) > 0 && (kind.Vendor != card.Vendor || kind.Model != card.Model) {
				return w, invalid("gpu.gpu_indexes", ReasonConflict)
			}
		}
	}
	if kind != nil {
		w.Vendor, w.Model = kind.Vendor, kind.Model
	}
	return w, nil
}

// claim is what the store is asked for; wait queues it.
func (p plan) claim(s *Service, c Caller, wait bool) (wsrow.Claim, error) {
	owner := p.ws.UserID
	if owner == 0 {
		owner = c.UserID
	}
	quota, err := s.quota(p.ws.TenantID, owner, p.policy)
	if err != nil {
		return wsrow.Claim{}, err
	}
	if len(p.candidates) == 0 {
		return wsrow.Claim{}, p.noNode()
	}
	out := wsrow.Claim{Want: p.want, Candidates: p.candidates, Quota: quota}
	if wait {
		until := s.Now().UTC().Add(time.Duration(p.policy.WaitHours) * time.Hour)
		out.Wait = &until
	}
	return out, nil
}

// noNode says why no node will do: the reason of the node that came closest,
// the last one in the order they are checked.
func (p plan) noNode() error {
	reason := NodeClosed
	for _, why := range p.refused {
		if slices.Index(nodeReasons, why) > slices.Index(nodeReasons, reason) {
			reason = why
		}
	}
	return messages.NewProductError(messages.ErrorWorkspaceNoNode, "no node can run this container ("+reason+")", map[string]any{"reason": reason})
}

// startRefusal is refusal for a start: one whose cards are taken also says
// what the caller can do instead.
func (s *Service) startRefusal(ws wsrow.Workspace, p plan, err error) error {
	var busy *wsrow.BusyError
	if !errors.As(err, &busy) {
		return refusal(ws, err)
	}
	return &NoCardsError{
		ProductError: messages.WrapProductError(messages.ErrorWorkspaceNoCards, "the GPUs asked for are in use",
			map[string]any{"count": p.want.Count, "model": p.want.Model, "ahead": busy.Ahead}, err),
		Options: p.options(busy.Ahead),
	}
}

// options are the other ways to start: wait, take fewer cards, take another
// model, or start without one to reach the files.
func (p plan) options(ahead int) []dto.WorkspaceStartOption {
	out := []dto.WorkspaceStartOption{{Kind: dto.WorkspaceStartWait, Ahead: ahead}}
	free := map[string]int{} // the most free cards of a model on one node
	for _, n := range p.nodes {
		if why := p.refused[n.ID]; why != "" && why != NodeCards && why != NodeNotSelected {
			continue // it takes no workspace at all
		}
		onNode := map[string]int{}
		for _, c := range n.Cards {
			if c.Free {
				onNode[c.Model]++
			}
		}
		for model, count := range onNode {
			free[model] = max(free[model], count)
		}
	}
	if n := min(free[p.want.Model], p.want.Count-1); n > 0 {
		out = append(out, dto.WorkspaceStartOption{Kind: dto.WorkspaceStartFewer, Model: p.want.Model, Count: n})
	}
	var others []string
	for model, count := range free {
		if model != p.want.Model && count >= p.want.Count {
			others = append(others, model)
		}
	}
	slices.Sort(others)
	for _, model := range others {
		out = append(out, dto.WorkspaceStartOption{Kind: dto.WorkspaceStartOtherModel, Model: model, Count: p.want.Count})
	}
	return append(out, dto.WorkspaceStartOption{Kind: dto.WorkspaceStartCPUOnly})
}
