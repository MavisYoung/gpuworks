package workspaces

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"gpuworks.ai/gpuworks/internal/agent/imagepull"
	"gpuworks.ai/gpuworks/internal/agent/runtime"
	"gpuworks.ai/gpuworks/internal/proto"
)

// pull makes the workspace's image available and returns the reference to
// launch.
func (w *worker) pull(ctx context.Context, driver runtime.Driver, spec proto.Workspace) (string, error) {
	report := func(st proto.WorkspaceStatus) {
		st.State = proto.WorkspacePulling
		w.report(spec, st, 0, 0)
	}
	launch, err := prepareImage(ctx, w.m.cfg.Puller, driver, spec.Image, spec.ImagePullCandidates, w.m.log.With("workspace", w.id), report)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", &failure{proto.ErrorWorkspaceImagePull, err.Error()}
	}
	return launch, ctx.Err()
}

// prepareImage makes image available locally and returns the reference to
// launch from. An image already present is used as it is. Otherwise the
// candidates are pulled in order; one pulled under another name is tagged as
// image, except for a digest-pinned image, which a runtime cannot tag: that
// candidate is launched as it is, and for the same reason a present candidate
// of a digest-pinned image satisfies it.
func prepareImage(ctx context.Context, puller ImagePuller, driver runtime.Driver, image string, candidates []proto.ImagePullCandidate,
	log *slog.Logger, report func(proto.WorkspaceStatus)) (string, error) {
	if len(candidates) == 0 {
		candidates = []proto.ImagePullCandidate{{Ref: image}}
	}
	local := []string{image}
	pinned := strings.Contains(image, "@sha256:")
	if pinned {
		for _, c := range candidates {
			if ref := strings.TrimSpace(c.Ref); ref != "" && ref != image {
				local = append(local, ref)
			}
		}
	}
	if ref, found, err := firstLocalImage(ctx, driver, local); found {
		return ref, nil
	} else if errors.Is(err, runtime.ErrRuntimeUnavailable) {
		return "", err
	} else if err != nil {
		log.Warn("runtime image check failed", "image", image, "runtime", driver.Name(), "err", err)
	}
	progress := func(ref string, s imagepull.Snapshot) {
		message := "pulling " + ref
		if s.Total == 0 && s.Message != "" {
			message += ": " + s.Message
		}
		report(proto.WorkspaceStatus{Message: message, Progress: s.Fraction, BytesDone: s.Done, BytesTotal: s.Total})
	}
	launch := ""
	opts := imagepull.Options{LaunchIntent: true, NodeProxy: true}
	res, err := puller.Walk(ctx, driver, candidates, opts, imagepull.Hooks{
		Attempt: func(ref string) { report(proto.WorkspaceStatus{Message: "pulling " + ref}) },
		Line: func(ref, _ string, s imagepull.Snapshot, changed bool) {
			if changed {
				progress(ref, s)
			}
		},
		Heartbeat: progress,
		Failed: func(ref string, err error) {
			log.Warn("image source failed", "image", image, "runtime", driver.Name(), "ref", ref, "err", err)
		},
		Pulled: func(ctx context.Context, ref string) error {
			if ref == image || pinned {
				launch = ref
				return nil
			}
			tagger, ok := driver.(runtime.ImageTagger)
			if !ok {
				return errors.New("runtime does not support canonical image tagging")
			}
			if err := tagger.TagImage(ctx, ref, image); err != nil {
				return errors.New("canonical image tag failed: " + err.Error())
			}
			launch = image
			return nil
		},
		// A pull can fail after it delivered what is needed.
		Recovered: func(ctx context.Context) (string, bool) {
			ref, ok, _ := firstLocalImage(ctx, driver, local)
			return ref, ok
		},
	})
	if err != nil {
		return "", err
	}
	if res.Recovered {
		launch = res.Ref
	}
	return launch, nil
}

// firstLocalImage returns the first of refs the runtime holds. A failed check
// proves nothing about absence: the first error comes back with found=false.
func firstLocalImage(ctx context.Context, driver runtime.Driver, refs []string) (ref string, found bool, err error) {
	var firstErr error
	for _, ref := range refs {
		present, err := driver.ImageExists(ctx, ref)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if present {
			return ref, true, nil
		}
	}
	return "", false, firstErr
}
