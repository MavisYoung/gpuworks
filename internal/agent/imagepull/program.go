package imagepull

import (
	"context"

	"gpuworks.ai/gpuworks/internal/agent/runtime"
	"gpuworks.ai/gpuworks/internal/agent/runtime/udocker/native"
	"gpuworks.ai/gpuworks/internal/proto"
)

// Program is what an image runs by itself, read from the first of cands that
// answers, with the logins and the proxy a pull has. It downloads no layer.
func (p *Puller) Program(ctx context.Context, cands []proto.ImagePullCandidate) (entrypoint, cmd []string, err error) {
	ctx = p.withProxy(p.withLogins(ctx))
	client := native.NewClient()
	defer client.HTTP.CloseIdleConnections()
	var failures []string
	for _, c := range cleaned(cands) {
		config, err := client.ImageConfig(ctx, native.ParseRef(c.Ref))
		if err == nil {
			return config.Entrypoint, config.Cmd, nil
		}
		failures = append(failures, c.Ref+": "+err.Error())
		if ctx.Err() != nil {
			break
		}
	}
	return nil, nil, &AllFailedError{Failures: failures}
}

func (p *Puller) withLogins(ctx context.Context) context.Context {
	if p.cfg.Auth == nil {
		return ctx
	}
	return runtime.WithRegistryAuth(ctx, p.cfg.Auth())
}

// withProxy is for requests the agent makes itself, or a process it starts.
func (p *Puller) withProxy(ctx context.Context) context.Context {
	net := p.network()
	if proxy := nodeProxy(net); proxy != "" {
		ctx = runtime.WithPullNoProxy(runtime.WithPullProxy(ctx, proxy), net.NoProxy)
	}
	return ctx
}
