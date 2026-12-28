package proxy

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"gpuworks.ai/gpuworks/internal/server/uxrecord"
)

type errAfterChunkBody struct {
	chunk []byte
	sent  bool
	err   error
}

func (b *errAfterChunkBody) Read(p []byte) (int, error) {
	if !b.sent {
		b.sent = true
		n := copy(p, b.chunk)
		return n, nil
	}
	return 0, b.err
}

func (b *errAfterChunkBody) Close() error { return nil }

// A post-header upstream context.Canceled while the client request context is
// still live must be classified as OutcomeTruncated (not OutcomeClientClosed);
// only a genuine client disconnect records OutcomeClientClosed.
func TestPostHeaderUpstreamCancelDistinguishedFromClientDisconnect(t *testing.T) {
	t.Run("upstream context.Canceled with live client records OutcomeTruncated", func(t *testing.T) {
		got := uxrecord.Outcome(255)
		ob := &copyObservation{
			log:         slog.New(slog.NewTextHandler(io.Discard, nil)),
			started:     time.Now(),
			status:      http.StatusOK,
			declaredLen: -1,
		}
		ob.onFinish = func(_ int, _ time.Duration, _ responseStats, outcome uxrecord.Outcome) {
			got = outcome
		}
		cb := &countingBody{
			inner: &errAfterChunkBody{chunk: []byte("partial"), err: context.Canceled},
			obs:   ob,
			ctx:   context.Background(),
		}
		buf := make([]byte, 32)
		if _, err := cb.Read(buf); err != nil {
			t.Fatalf("first read: %v", err)
		}
		if _, err := cb.Read(buf); err != context.Canceled {
			t.Fatalf("second read = %v, want context.Canceled", err)
		}
		_ = cb.Close()
		if got != uxrecord.OutcomeTruncated {
			t.Fatalf("outcome = %v, want OutcomeTruncated", got)
		}
		if ob.clientGone {
			t.Fatal("ob.clientGone = true for live client, want false")
		}
	})

	t.Run("client disconnect mid-body records OutcomeClientClosed", func(t *testing.T) {
		got := uxrecord.Outcome(255)
		ctx, cancel := context.WithCancel(context.Background())
		ob := &copyObservation{
			log:         slog.New(slog.NewTextHandler(io.Discard, nil)),
			started:     time.Now(),
			status:      http.StatusOK,
			declaredLen: -1,
		}
		ob.onFinish = func(_ int, _ time.Duration, _ responseStats, outcome uxrecord.Outcome) {
			got = outcome
		}
		cb := &countingBody{
			inner: &errAfterChunkBody{chunk: []byte("partial"), err: context.Canceled},
			obs:   ob,
			ctx:   ctx,
		}
		buf := make([]byte, 32)
		if _, err := cb.Read(buf); err != nil {
			t.Fatalf("first read: %v", err)
		}
		cancel()
		if _, err := cb.Read(buf); err != context.Canceled {
			t.Fatalf("second read = %v, want context.Canceled", err)
		}
		_ = cb.Close()
		if got != uxrecord.OutcomeClientClosed {
			t.Fatalf("outcome = %v, want OutcomeClientClosed", got)
		}
		if !ob.clientGone {
			t.Fatal("ob.clientGone = false after client cancel, want true")
		}
	})
}
