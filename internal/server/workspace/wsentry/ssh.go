package wsentry

import (
	"cmp"
	"context"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/sha256"
	"errors"
	"log/slog"
	"net"
	"slices"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"gpuworks.ai/gpuworks/internal/server/auth"
	"gpuworks.ai/gpuworks/internal/server/sshgateway"
	"gpuworks.ai/gpuworks/internal/server/workspace"
	"gpuworks.ai/gpuworks/internal/server/workspace/wsrow"
)

// Containers is the compute container service (*workspace.Service).
type Containers interface {
	Allow(c workspace.Caller, id string, a workspace.Action) (workspace.Row, error)
	Dial(ctx context.Context, id string, port int) (net.Conn, error)
}

// Accounts finds who a key signs in (*store.Store).
type Accounts interface {
	// SSHLoginsByFingerprintAcrossTenants are the accounts that registered
	// the key and may sign in now.
	SSHLoginsByFingerprintAcrossTenants(fingerprint string) ([]auth.Claims, error)
}

// SSHAccess answers the SSH gateway.
type SSHAccess struct {
	Containers Containers
	Accounts   Accounts
}

var _ sshgateway.Access = SSHAccess{}

// KeyKnown reports whether an account that may sign in registered the key.
func (a SSHAccess) KeyKnown(_ context.Context, fingerprint string) (bool, error) {
	logins, err := a.Accounts.SSHLoginsByFingerprintAcrossTenants(fingerprint)
	return len(logins) > 0, err
}

// Authorize lets the key into container on behalf of an account that may
// connect to it. The owner is preferred to an administrator with the same key.
func (a SSHAccess) Authorize(_ context.Context, fingerprint, container string) (sshgateway.Grant, error) {
	logins, err := a.Accounts.SSHLoginsByFingerprintAcrossTenants(fingerprint)
	if err != nil {
		return sshgateway.Grant{}, err
	}
	var grants []uint
	var owner uint
	refused := sshgateway.ErrDenied
	for _, login := range logins {
		ws, err := a.Containers.Allow(workspace.CallerOf(login), container, workspace.ActionConnect)
		switch {
		case err == nil:
			grants, owner = append(grants, login.UserID), ws.UserID
		case errors.Is(err, wsrow.ErrState):
			refused = sshgateway.ErrNotRunning
		case !errors.Is(err, wsrow.ErrNotFound):
			return sshgateway.Grant{}, err
		}
	}
	if len(grants) == 0 {
		return sshgateway.Grant{}, refused
	}
	if slices.Contains(grants, owner) {
		return sshgateway.Grant{UserID: owner}, nil
	}
	return sshgateway.Grant{UserID: slices.MinFunc(grants, cmp.Compare[uint])}, nil
}

// Open connects to the container's sshd.
func (a SSHAccess) Open(ctx context.Context, container string) (net.Conn, error) {
	return a.Containers.Dial(ctx, container, sshgateway.ContainerPort)
}

// retryListen is how long the gateway waits to listen again after its address
// could not be bound.
const retryListen = 30 * time.Second

// ServeSSH runs the gateway on addrs until ctx ends. An address that cannot be
// bound is logged and tried again: it must not keep the server from serving
// models.
func ServeSSH(ctx context.Context, addrs []string, master string, access SSHAccess, log *slog.Logger) {
	if len(addrs) == 0 {
		return
	}
	key, err := HostKey(master)
	if err != nil {
		log.Error("ssh gateway not started", "err", err)
		return
	}
	g, err := sshgateway.New(sshgateway.Config{HostKey: key, Access: access, Log: log})
	if err != nil {
		log.Error("ssh gateway not started", "err", err)
		return
	}
	var wg sync.WaitGroup
	for _, addr := range addrs {
		wg.Go(func() {
			for ctx.Err() == nil {
				l, err := net.Listen("tcp", addr)
				if err == nil {
					log.Info("ssh gateway listening", "addr", addr, "host_key", ssh.FingerprintSHA256(key.PublicKey()))
					err = g.Serve(ctx, l)
				}
				if err != nil {
					log.Error("ssh gateway is not serving", "addr", addr, "err", err)
				}
				select {
				case <-ctx.Done():
				case <-time.After(retryListen):
				}
			}
		})
	}
	wg.Wait()
}

// HostKey is the gateway's host key. It is derived from the installation's
// master secret, so every member of a cluster answers with the same key and a
// restored backup keeps it.
func HostKey(master string) (ssh.Signer, error) {
	seed, err := hkdf.Key(sha256.New, []byte(master), nil, "gpuworks ssh gateway host key", ed25519.SeedSize)
	if err != nil {
		return nil, err
	}
	return ssh.NewSignerFromKey(ed25519.NewKeyFromSeed(seed))
}
