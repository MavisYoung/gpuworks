package ccentry

import (
	"context"
	"crypto/tls"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"gpuworks.ai/gpuworks/internal/server/api/dto"
	"gpuworks.ai/gpuworks/internal/server/portgateway"
	"gpuworks.ai/gpuworks/internal/server/serverconfig"
)

// httpDoor is the gateway of HTTP ports: on the ports of a pool, or on the
// server's own addresses under a wildcard domain (Doors.Wrap).
type httpDoor struct {
	listeners
	entry   serverconfig.HTTPEntry
	gateway *portgateway.Gateway
	tls     func() (*tls.Config, error)
}

func (d *Doors) newHTTPDoor(entry serverconfig.HTTPEntry) *httpDoor {
	return &httpDoor{listeners: listeners{log: d.Log}, entry: entry, tls: d.TLS,
		gateway: portgateway.New(portgateway.Config{Access: PortAccess{Containers: d.containers, Accounts: d.Accounts},
			Keys: d.keys, Domain: entry.Domain, HTTPS: entry.Scheme == "https", Log: d.Log})}
}

func (h *httpDoor) addr(port int) string {
	return net.JoinHostPort(h.entry.IP.String(), strconv.Itoa(port))
}

// ports are the ports of the pool, none under a wildcard domain.
func (h *httpDoor) ports() []int {
	var out []int
	for port := h.entry.First; port > 0 && port <= h.entry.Last; port++ {
		out = append(out, port)
	}
	return out
}

// unserved are the ports of the pool this server could not listen on.
func (h *httpDoor) unserved() []int {
	var out []int
	for _, port := range h.ports() {
		if h.failed(h.addr(port)) {
			out = append(out, port)
		}
	}
	return out
}

// doorState is where users reach the ports, and whether they can. Under a
// wildcard domain the server's own addresses answer, which work if anything
// does.
func (h *httpDoor) doorState() *dto.ComputeContainerDoorState {
	if h.entry.Domain != "" {
		return &dto.ComputeContainerDoorState{Host: "*." + h.entry.Domain, Port: h.entry.Port, Listening: true, Failures: []dto.ComputeContainerListenFailure{}}
	}
	var addrs []string
	for _, port := range h.ports() {
		addrs = append(addrs, h.addr(port))
	}
	return h.state(h.entry.Host, strconv.Itoa(h.entry.First), addrs)
}

func (h *httpDoor) serve(ctx context.Context) {
	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Go(func() { h.gateway.Watch(ctx) })
	ports := h.ports()
	if len(ports) == 0 {
		return
	}
	tlsConfig, err := h.tls()
	if err != nil {
		h.log.Error("the ports of compute containers are not served", "err", err)
		return
	}
	srv := &http.Server{Handler: h.gateway, TLSConfig: tlsConfig, ReadHeaderTimeout: 30 * time.Second,
		ErrorLog: slog.NewLogLogger(h.log.Handler(), slog.LevelDebug),
		// Ends upgraded connections, which Close does not.
		BaseContext: func(net.Listener) context.Context { return ctx }}
	wg.Go(func() { <-ctx.Done(); _ = srv.Close() })
	for _, port := range ports {
		wg.Go(func() {
			h.keep(ctx, h.addr(port), func(l net.Listener) error {
				if tlsConfig != nil {
					return srv.ServeTLS(l, "", "")
				}
				return srv.Serve(l)
			})
		})
	}
}

func (h *httpDoor) recheck(ctx context.Context, container string) { h.gateway.Recheck(ctx, container) }
