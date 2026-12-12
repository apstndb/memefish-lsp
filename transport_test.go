package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"testing"
	"time"

	"github.com/apstndb/go-lsp-export/protocol"
	"golang.org/x/exp/jsonrpc2"
)

type pipeDialer struct{ io.ReadWriteCloser }

func (d pipeDialer) Dial(context.Context) (io.ReadWriteCloser, error) { return d.ReadWriteCloser, nil }

func testTransport(t *testing.T) (*jsonrpc2.Connection, *Server, context.Context) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	a, b := net.Pipe()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := &Server{logger: logger, handler: NewHandler(logger, nil)}
	serverConn, err := jsonrpc2.Dial(ctx, pipeDialer{a}, s)
	if err != nil {
		t.Fatal(err)
	}
	clientConn, err := jsonrpc2.Dial(ctx, pipeDialer{b}, &jsonrpc2.ConnectionOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		_ = a.Close()
		_ = b.Close()
		_ = clientConn.Wait()
		_ = serverConn.Wait()
	})
	var result protocol.InitializeResult
	if err := clientConn.Call(ctx, "initialize", &protocol.ParamInitialize{}).Await(ctx, &result); err != nil {
		t.Fatal(err)
	}
	return clientConn, s, ctx
}

func TestTransportUnknownMessages(t *testing.T) {
	c, _, ctx := testTransport(t)
	for _, params := range []any{map[string]any{"id": 42}, map[string]any{"id": "finished"}, map[string]any{"id": nil}} {
		if err := c.Notify(ctx, "$/cancelRequest", params); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.Notify(ctx, "$/unknownNotification", nil); err != nil {
		t.Fatal(err)
	}
	var result any
	if err := c.Call(ctx, "unknownRequest", nil).Await(ctx, &result); rpcErrorCode(t, err) != -32601 {
		t.Fatalf("unknown request error = %v", err)
	}
	if err := c.Call(ctx, "textDocument/documentSymbol", &protocol.DocumentSymbolParams{}).Await(ctx, &result); err != nil {
		t.Fatalf("connection did not survive unknown messages: %v", err)
	}
}

func rpcErrorCode(t *testing.T, err error) int {
	t.Helper()
	b, marshalErr := json.Marshal(err)
	if marshalErr != nil {
		t.Fatal(marshalErr)
	}
	var response struct{ Code int }
	if err := json.Unmarshal(b, &response); err != nil {
		t.Fatal(err)
	}
	return response.Code
}

func TestCancelPreemptsQueuedRequests(t *testing.T) {
	var got []jsonrpc2.ID
	s := &Server{afterInitialize: true, cancel: func(id jsonrpc2.ID) { got = append(got, id) }}
	for _, id := range []any{int64(42), "request"} {
		req, err := jsonrpc2.NewNotification("$/cancelRequest", map[string]any{"id": id})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Preempt(context.Background(), req); err != nil {
			t.Fatal(err)
		}
	}
	if len(got) != 2 || got[0] != jsonrpc2.Int64ID(42) || got[1] != jsonrpc2.StringID("request") {
		t.Fatalf("cancelled IDs = %v", got)
	}
}

func TestTransportQueuedCancellation(t *testing.T) {
	c, s, ctx := testTransport(t)
	cancelled := make(chan struct{})
	cancel := s.cancel
	s.cancel = func(id jsonrpc2.ID) {
		cancel(id)
		close(cancelled)
	}

	// Hold the first request in the handler until the preempter has
	// cancelled the second one. No timing assumptions about queue delivery.
	first, second := func() (*jsonrpc2.AsyncCall, *jsonrpc2.AsyncCall) {
		s.handler.fileContentMu.Lock()
		defer s.handler.fileContentMu.Unlock()
		first := c.Call(ctx, "textDocument/documentSymbol", &protocol.DocumentSymbolParams{})
		second := c.Call(ctx, "textDocument/documentSymbol", &protocol.DocumentSymbolParams{})
		if err := c.Notify(ctx, "$/cancelRequest", map[string]any{"id": second.ID().Raw()}); err != nil {
			t.Fatal(err)
		}
		select {
		case <-cancelled:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		return first, second
	}()
	var result any
	if err := first.Await(ctx, &result); err != nil {
		t.Fatal(err)
	}
	if err := second.Await(ctx, &result); rpcErrorCode(t, err) != -32800 {
		t.Fatalf("queued cancellation = %v, want RequestCancelled (-32800)", err)
	}
}

func TestTransportShutdownReturnsNullAndRejectsRequests(t *testing.T) {
	c, _, ctx := testTransport(t)
	var result json.RawMessage
	if err := c.Call(ctx, "shutdown", nil).Await(ctx, &result); err != nil {
		t.Fatal(err)
	}
	if string(result) != "null" {
		t.Fatalf("shutdown result = %s", result)
	}
	for _, method := range []string{"initialize", "textDocument/documentSymbol"} {
		if err := c.Call(ctx, method, &protocol.ParamInitialize{}).Await(ctx, &result); rpcErrorCode(t, err) != -32600 {
			t.Fatalf("post-shutdown %s: %v", method, err)
		}
	}
}
