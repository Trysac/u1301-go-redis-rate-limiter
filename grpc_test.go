package goredisratelimiter_test

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	goredisratelimiter "github.com/Trysac/u1301-go-redis-rate-limiter"
)

// fakeServerStream is a grpc.ServerStream that only carries a context.
type fakeServerStream struct {
	ctx context.Context
}

func (s fakeServerStream) Context() context.Context        { return s.ctx }
func (s fakeServerStream) SetHeader(md metadata.MD) error  { return nil }
func (s fakeServerStream) SendHeader(md metadata.MD) error { return nil }
func (s fakeServerStream) SetTrailer(md metadata.MD)       {}
func (s fakeServerStream) SendMsg(m interface{}) error     { return nil }
func (s fakeServerStream) RecvMsg(m interface{}) error     { return nil }

func TestUnaryServerInterceptor(t *testing.T) {
	limiter := newTestLimiter(t, goredisratelimiter.Config{
		Algorithm: goredisratelimiter.SlidingWindow,
		Limit:     1,
		Window:    time.Hour,
	})
	interceptor := limiter.UnaryServerInterceptor(goredisratelimiter.MetadataKey("client-id"))
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("client-id", "alice"))
	info := &grpc.UnaryServerInfo{FullMethod: "/demo.Svc/Ping"}
	calls := 0
	handler := func(ctx context.Context, req interface{}) (interface{}, error) {
		calls++
		return "pong", nil
	}

	got, err := interceptor(ctx, "ping", info, handler)
	if err != nil {
		t.Fatal(err)
	}
	if got != "pong" || calls != 1 {
		t.Fatalf("got %v after %d calls", got, calls)
	}

	// The quota is exhausted: the RPC fails with codes.ResourceExhausted.
	_, err = interceptor(ctx, "ping", info, handler)
	if status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("want codes.ResourceExhausted, got %v", err)
	}
	msg := status.Convert(err).Message()
	if !strings.Contains(msg, "rate limit exceeded") || !strings.Contains(msg, "retry after") {
		t.Fatalf("message should say what happened and when to retry, got %q", msg)
	}
	if calls != 1 {
		t.Fatalf("handler ran %d times, want 1", calls)
	}
}

func TestUnaryServerInterceptorKeyFuncError(t *testing.T) {
	limiter := newTestLimiter(t, goredisratelimiter.Config{
		Algorithm: goredisratelimiter.SlidingWindow,
		Limit:     1,
		Window:    time.Hour,
	})
	interceptor := limiter.UnaryServerInterceptor(goredisratelimiter.MetadataKey("client-id"))
	info := &grpc.UnaryServerInfo{FullMethod: "/demo.Svc/Ping"}
	handler := func(ctx context.Context, req interface{}) (interface{}, error) { return "pong", nil }
	_, err := interceptor(context.Background(), "ping", info, handler)
	if status.Code(err) != codes.Internal {
		t.Fatalf("want codes.Internal, got %v", err)
	}
}

func TestUnaryServerInterceptorDefaultKeyFunc(t *testing.T) {
	limiter := newTestLimiter(t, goredisratelimiter.Config{
		Algorithm: goredisratelimiter.SlidingWindow,
		Limit:     1,
		Window:    time.Hour,
	})
	interceptor := limiter.UnaryServerInterceptor(nil)
	info := &grpc.UnaryServerInfo{FullMethod: "/demo.Svc/Ping"}
	handler := func(ctx context.Context, req interface{}) (interface{}, error) { return "pong", nil }
	peerCtx := peer.NewContext(context.Background(), &peer.Peer{
		Addr: &net.TCPAddr{IP: net.ParseIP("203.0.113.7"), Port: 1},
	})
	if _, err := interceptor(peerCtx, "ping", info, handler); err != nil {
		t.Fatal(err)
	}
	if _, err := interceptor(peerCtx, "ping", info, handler); status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("want codes.ResourceExhausted, got %v", err)
	}
	if _, err := interceptor(context.Background(), "ping", info, handler); status.Code(err) != codes.Internal {
		t.Fatalf("want codes.Internal for a context without peer, got %v", err)
	}
}

func TestStreamServerInterceptor(t *testing.T) {
	limiter := newTestLimiter(t, goredisratelimiter.Config{
		Algorithm: goredisratelimiter.SlidingWindow,
		Limit:     1,
		Window:    time.Hour,
	})
	interceptor := limiter.StreamServerInterceptor(goredisratelimiter.MetadataKey("client-id"))
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("client-id", "alice"))
	info := &grpc.StreamServerInfo{FullMethod: "/demo.Svc/Watch", IsServerStream: true}
	calls := 0
	handler := func(srv interface{}, stream grpc.ServerStream) error {
		calls++
		return nil
	}
	if err := interceptor(nil, fakeServerStream{ctx: ctx}, info, handler); err != nil {
		t.Fatal(err)
	}
	if err := interceptor(nil, fakeServerStream{ctx: ctx}, info, handler); status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("want codes.ResourceExhausted, got %v", err)
	}
	if calls != 1 {
		t.Fatalf("handler ran %d times, want 1", calls)
	}
	if err := interceptor(nil, fakeServerStream{ctx: context.Background()}, info, handler); status.Code(err) != codes.Internal {
		t.Fatalf("want codes.Internal for a failing key function, got %v", err)
	}
}

// TestGRPCRedisFailurePolicy runs both interceptors with a dead Redis and
// checks fail-open passes and fail-closed rejects with ResourceExhausted.
func TestGRPCRedisFailurePolicy(t *testing.T) {
	client := newClosedClient(t)
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("client-id", "alice"))
	unaryInfo := &grpc.UnaryServerInfo{FullMethod: "/demo.Svc/Ping"}
	streamInfo := &grpc.StreamServerInfo{FullMethod: "/demo.Svc/Watch"}
	calls := 0
	unaryHandler := func(ctx context.Context, req interface{}) (interface{}, error) {
		calls++
		return "pong", nil
	}
	streamHandler := func(srv interface{}, stream grpc.ServerStream) error {
		calls++
		return nil
	}

	open, err := goredisratelimiter.New(client, goredisratelimiter.Config{
		Algorithm: goredisratelimiter.SlidingWindow,
		Limit:     1,
		Window:    time.Hour,
		FailOpen:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := open.UnaryServerInterceptor(goredisratelimiter.MetadataKey("client-id"))(ctx, "ping", unaryInfo, unaryHandler); err != nil {
		t.Fatalf("fail-open unary: %v", err)
	}
	if err := open.StreamServerInterceptor(goredisratelimiter.MetadataKey("client-id"))(nil, fakeServerStream{ctx: ctx}, streamInfo, streamHandler); err != nil {
		t.Fatalf("fail-open stream: %v", err)
	}

	closed, err := goredisratelimiter.New(client, goredisratelimiter.Config{
		Algorithm: goredisratelimiter.SlidingWindow,
		Limit:     1,
		Window:    time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := closed.UnaryServerInterceptor(goredisratelimiter.MetadataKey("client-id"))(ctx, "ping", unaryInfo, unaryHandler); status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("fail-closed unary: want codes.ResourceExhausted, got %v", err)
	}
	if err := closed.StreamServerInterceptor(goredisratelimiter.MetadataKey("client-id"))(nil, fakeServerStream{ctx: ctx}, streamInfo, streamHandler); status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("fail-closed stream: want codes.ResourceExhausted, got %v", err)
	}
	if calls != 2 {
		t.Fatalf("handlers ran %d times, want 2 (only the fail-open calls)", calls)
	}
}
