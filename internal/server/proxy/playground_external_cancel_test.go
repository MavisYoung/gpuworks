package proxy

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gpuworks.ai/gpuworks/internal/server/auth"
	"gpuworks.ai/gpuworks/internal/server/bus"
	"gpuworks.ai/gpuworks/internal/server/proxy/storeplane"
	"gpuworks.ai/gpuworks/internal/server/store"
	"gpuworks.ai/gpuworks/internal/testenv/memdb"
)

type externalCancelRecorder struct {
	*httptest.ResponseRecorder
	wroteHeader atomic.Bool
	shutdown    atomic.Bool
}

func (w *externalCancelRecorder) WriteHeader(code int) {
	w.wroteHeader.Store(true)
	w.ResponseRecorder.WriteHeader(code)
}

func (w *externalCancelRecorder) Write(p []byte) (int, error) {
	w.wroteHeader.Store(true)
	return w.ResponseRecorder.Write(p)
}

func (w *externalCancelRecorder) NoteServerShutdown() {
	w.shutdown.Store(true)
}

func setupExternalPlaygroundTest(t *testing.T, upstream http.Handler) (*Proxy, *auth.Secretbox, *store.AIConfig) {
	t.Helper()
	srv := httptest.NewServer(upstream)
	t.Cleanup(func() {
		srv.CloseClientConnections()
		srv.Close()
	})

	st, err := store.Open(memdb.DSN(t, "playground_ext"), bus.New())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	box, err := auth.NewSecretbox("playground-ext-test-key")
	if err != nil {
		t.Fatal(err)
	}
	encrypted, err := box.Encrypt([]byte("sk-test"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := st.CreateAIConfig(&store.AIConfig{
		Name:    "Ext",
		Preset:  "openai",
		BaseURL: srv.URL + "/v1",
		APIKey:  encrypted,
		Model:   "gpt-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	p := New(storeplane.New(st), storeNetworks(st), nil, slog.New(slog.NewTextHandler(io.Discard, nil)), 0)
	t.Cleanup(p.Close)
	return p, box, cfg
}

// Client disconnect before external upstream headers arrive must not write a
// synthetic 502 so the access log records 499 / client_closed cleanly.
func TestServeExternalClientCancelWritesNothing(t *testing.T) {
	arrived := make(chan struct{}, 1)
	release := make(chan struct{})
	p, box, cfg := setupExternalPlaygroundTest(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case arrived <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(func() { close(release) })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	body := fmt.Sprintf(`{"model":"external:%d:gpt-test","messages":[{"role":"user","content":"hi"}]}`, cfg.ID)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/playground/v1/chat/completions", strings.NewReader(body)).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	rec := &externalCancelRecorder{ResponseRecorder: httptest.NewRecorder()}

	done := make(chan struct{})
	go func() {
		defer close(done)
		p.PlaygroundHandler(box)(rec, req)
	}()

	select {
	case <-arrived:
	case <-time.After(5 * time.Second):
		t.Fatal("external upstream never received request")
	}
	cancel()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("PlaygroundHandler did not return after client cancel")
	}
	if rec.wroteHeader.Load() {
		t.Fatalf("client cancel wrote synthetic status=%d body=%q, want nothing written", rec.Code, rec.Body.String())
	}
	if rec.shutdown.Load() {
		t.Fatal("client cancel unexpectedly called NoteServerShutdown")
	}
}

// Forced server shutdown while an external playground request awaits headers
// must cut off via p.cutoff, note server shutdown on outer writers, and answer
// 503 SERVER_RESTARTING with Retry-After.
func TestServeExternalForcedShutdownAnswers503AndNotesShutdown(t *testing.T) {
	arrived := make(chan struct{}, 1)
	release := make(chan struct{})
	p, box, cfg := setupExternalPlaygroundTest(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case arrived <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(func() { close(release) })

	body := fmt.Sprintf(`{"model":"external:%d:gpt-test","messages":[{"role":"user","content":"hi"}]}`, cfg.ID)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/playground/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := &externalCancelRecorder{ResponseRecorder: httptest.NewRecorder()}

	done := make(chan struct{})
	go func() {
		defer close(done)
		p.PlaygroundHandler(box)(rec, req)
	}()

	select {
	case <-arrived:
	case <-time.After(5 * time.Second):
		t.Fatal("external upstream never received request")
	}
	p.AbortInFlight(2 * time.Second)

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("PlaygroundHandler did not return after AbortInFlight")
	}
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d body=%q, want 503", rec.Code, rec.Body.String())
	}
	if !rec.shutdown.Load() {
		t.Fatal("forced shutdown did not notify outer writer via NoteServerShutdown")
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("forced shutdown 503 missing Retry-After header")
	}
	var payload struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode body %q: %v", rec.Body.String(), err)
	}
	if payload.Error.Code != ErrorServerRestarting {
		t.Fatalf("error code = %q, want %q", payload.Error.Code, ErrorServerRestarting)
	}
}
