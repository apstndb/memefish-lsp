package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"log/slog"
	"os"
	"runtime/debug"

	"github.com/apstndb/go-lsp-export/protocol"
	"golang.org/x/exp/jsonrpc2"

	"github.com/apstndb/memefish-lsp/lspabst"
)

func main() {
	if err := run(context.Background()); err != nil {
		log.Fatalln(err)
	}
}

func run(ctx context.Context) error {
	_, wait := New(ctx)
	return wait()
}

type readWriteCloser struct {
	readCloser  io.ReadCloser
	writeCloser io.WriteCloser
}

func (r *readWriteCloser) Dial(ctx context.Context) (io.ReadWriteCloser, error) {
	return &struct {
		io.ReadCloser
		io.Writer
	}{io.NopCloser(r.readCloser), r.writeCloser}, nil
}

type Server struct {
	handler *Handler
	cancel  func(jsonrpc2.ID)
	// conn             *jsonrpc2.Connection
	logFile *os.File
	paths   []string
	// handler          protocol.Server
	logger           *slog.Logger
	afterInitialize  bool
	initializeParams *protocol.InitializeParams
}

func New(ctx context.Context) (*Server, func() error) {
	server := &Server{
		logger: slog.New(slog.NewJSONHandler(os.Stderr, nil)),
	}

	server.handler = NewHandler(server.logger, server.paths)

	conn, err := jsonrpc2.Dial(ctx, &readWriteCloser{
		readCloser:  os.Stdin,
		writeCloser: os.Stdout,
	}, server)
	if err != nil {
		return nil, func() error { return err }
	}

	return server, func() error {
		return conn.Wait()
	}
}

type lspFramer struct{ jsonrpc2.Framer }

func (f lspFramer) Writer(w io.Writer) jsonrpc2.Writer {
	return lspWriter{f.Framer.Writer(w)}
}

type lspWriter struct{ jsonrpc2.Writer }

func (w lspWriter) Write(ctx context.Context, msg jsonrpc2.Message) (int64, error) {
	// x/exp/jsonrpc2 replies to cancelled queued calls without invoking the
	// handler. Translate context.Canceled before it becomes wire error code 0.
	if resp, ok := msg.(*jsonrpc2.Response); ok && errors.Is(resp.Error, context.Canceled) {
		translated := *resp
		translated.Error = protocol.RequestCancelledError
		msg = &translated
	}
	return w.Writer.Write(ctx, msg)
}

func (s *Server) Bind(_ context.Context, conn *jsonrpc2.Connection) (jsonrpc2.ConnectionOptions, error) {
	// Bind runs before requests can arrive, including initialize and cancellation.
	s.cancel = conn.Cancel
	s.handler.SetClient(protocol.ClientDispatcher(conn))
	dispatch := protocol.ServerHandler(lspabst.New(s.handler, s.logger), jsonrpc2.HandlerFunc(func(_ context.Context, req *jsonrpc2.Request) (any, error) {
		if !req.IsCall() {
			return nil, nil
		}
		return nil, jsonrpc2.ErrMethodNotFound
	}))
	return jsonrpc2.ConnectionOptions{
		Framer:    lspFramer{jsonrpc2.HeaderFramer()},
		Preempter: s,
		Handler: jsonrpc2.HandlerFunc(func(ctx context.Context, req *jsonrpc2.Request) (any, error) {
			result, err := dispatch.Handle(ctx, req)
			// x/exp/jsonrpc2 treats an untyped nil as a missing response, not JSON null.
			if req.IsCall() && err == nil && result == nil {
				result = json.RawMessage("null")
			}
			return result, err
		}),
	}, nil
}

func (s *Server) Preempt(ctx context.Context, req *jsonrpc2.Request) (any, error) {
	defer func() {
		if err := recover(); err != nil {
			s.logger.Error(
				"recovered",
				slog.Any("error", err),
				slog.String("stack_trace", string(debug.Stack())),
			)
		}
	}()
	if ctx.Err() != nil {
		return nil, protocol.RequestCancelledError
	}

	afterShutdown := s.handler != nil && s.handler.afterShutdown.Load()
	switch {
	case !req.IsCall(): // notification
		switch {
		case req.Method == protocol.RPCMethodExit:
			return nil, s.handler.Exit(ctx)
		case afterShutdown, !s.afterInitialize:
			return nil, nil
		case req.Method == protocol.RPCMethodCancelRequest:
			var params struct{ ID json.RawMessage }
			if err := json.Unmarshal(req.Params, &params); err != nil || len(params.ID) == 0 || string(params.ID) == "null" {
				return nil, jsonrpc2.ErrInvalidParams
			}
			var number int64
			if err := json.Unmarshal(params.ID, &number); err == nil {
				s.cancel(jsonrpc2.Int64ID(number))
				return nil, nil
			}
			var name string
			if err := json.Unmarshal(params.ID, &name); err == nil {
				s.cancel(jsonrpc2.StringID(name))
				return nil, nil
			}
			return nil, jsonrpc2.ErrInvalidParams
		}
	case req.IsCall():
		switch {
		case afterShutdown:
			return nil, jsonrpc2.ErrInvalidRequest
		case req.Method == protocol.RPCMethodInitialize:
			s.afterInitialize = true
			params := &protocol.InitializeParams{}
			if err := json.Unmarshal(req.Params, params); err != nil {
				s.logger.Warn("InitializeParams can't be decoded", slog.Any("err", err))
			} else {
				s.initializeParams = params
			}
		case !s.afterInitialize:
			return nil, jsonrpc2.NewError(-30002, "a request arrived before initialize")
		}
	}

	return nil, jsonrpc2.ErrNotHandled
}
