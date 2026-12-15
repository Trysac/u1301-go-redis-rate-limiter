package goredisratelimiter

import (
	"context"
	"strconv"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// UnaryServerInterceptor returns a gRPC unary server interceptor that rate
// limits every RPC with this limiter. keyFunc picks the client key from the
// RPC context; nil selects PeerIPKey. Rejected RPCs fail with
// codes.ResourceExhausted and a message saying when to retry; a failing
// keyFunc fails with codes.Internal; Redis failures follow the configured
// fail-open or fail-closed policy.
func (l *Limiter) UnaryServerInterceptor(keyFunc GRPCKeyFunc) grpc.UnaryServerInterceptor {
	if keyFunc == nil {
		keyFunc = PeerIPKey
	}
	return func(ctx context.Context, req interface{}, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (interface{}, error) {
		res, err := l.checkGRPC(ctx, keyFunc)
		if err != nil {
			return nil, err
		}
		if !res.Allowed {
			return nil, status.Error(codes.ResourceExhausted, retryMessage(res))
		}
		return handler(ctx, req)
	}
}

// StreamServerInterceptor returns a gRPC stream server interceptor that
// rate limits every stream with this limiter. keyFunc picks the client key
// from the RPC context; nil selects PeerIPKey. Rejected streams fail with
// codes.ResourceExhausted; a failing keyFunc fails with codes.Internal;
// Redis failures follow the configured fail-open or fail-closed policy.
func (l *Limiter) StreamServerInterceptor(keyFunc GRPCKeyFunc) grpc.StreamServerInterceptor {
	if keyFunc == nil {
		keyFunc = PeerIPKey
	}
	return func(srv interface{}, stream grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		res, err := l.checkGRPC(stream.Context(), keyFunc)
		if err != nil {
			return err
		}
		if !res.Allowed {
			return status.Error(codes.ResourceExhausted, retryMessage(res))
		}
		return handler(srv, stream)
	}
}

// checkGRPC extracts the key and applies one unit of quota.
func (l *Limiter) checkGRPC(ctx context.Context, keyFunc GRPCKeyFunc) (Result, error) {
	key, err := keyFunc(ctx)
	if err != nil {
		return Result{}, status.Error(codes.Internal, "rate limiter: could not determine client key")
	}
	// Redis failures follow the configured fail-open or fail-closed policy.
	res, _ := l.Allow(ctx, key, 1)
	return res, nil
}

// retryMessage builds the ResourceExhausted message with the retry hint.
func retryMessage(res Result) string {
	secs := ceilSeconds(res.RetryAfter)
	if secs < 1 {
		secs = 1
	}
	return "rate limit exceeded; retry after " + strconv.FormatInt(secs, 10) + "s"
}
