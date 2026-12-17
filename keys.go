package goredisratelimiter

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"strings"

	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
)

// HTTPKeyFunc extracts the rate limit key for an HTTP request. Returning an
// error makes the middleware answer HTTP 500.
type HTTPKeyFunc func(*http.Request) (string, error)

// GRPCKeyFunc extracts the rate limit key for a gRPC RPC from its context.
// Returning an error makes the interceptor fail with codes.Internal.
type GRPCKeyFunc func(context.Context) (string, error)

// ClientIPKey extracts the client IP from the request's transport-level
// RemoteAddr. It deliberately ignores spoofable headers such as
// X-Forwarded-For; derive the key from what your proxy guarantees if you
// terminate one.
func ClientIPKey(r *http.Request) (string, error) {
	host := r.RemoteAddr
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		host = h
	}
	host = strings.TrimSpace(host)
	if host == "" {
		return "", &Error{Code: CodeBlankKey, Message: "goredisratelimiter: request has no client address"}
	}
	return host, nil
}

// HeaderKey returns an HTTPKeyFunc that reads the named header. Missing or
// blank headers are rejected with ErrBlankKey, values longer than
// MaxKeyLength with ErrKeyTooLong.
func HeaderKey(name string) HTTPKeyFunc {
	return func(r *http.Request) (string, error) {
		value := strings.TrimSpace(r.Header.Get(name))
		if value == "" {
			return "", &Error{Code: CodeBlankKey, Message: "goredisratelimiter: header " + name + " is missing or blank"}
		}
		if len(value) > MaxKeyLength {
			return "", &Error{Code: CodeKeyTooLong, Message: "goredisratelimiter: header " + name + " exceeds " + strconv.Itoa(MaxKeyLength) + " bytes"}
		}
		return value, nil
	}
}

// MetadataKey returns a GRPCKeyFunc that reads the first value of the named
// gRPC metadata key. Missing metadata is rejected with ErrBlankKey, values
// longer than MaxKeyLength with ErrKeyTooLong.
func MetadataKey(name string) GRPCKeyFunc {
	return func(ctx context.Context) (string, error) {
		md, ok := metadata.FromIncomingContext(ctx)
		if !ok {
			return "", &Error{Code: CodeBlankKey, Message: "goredisratelimiter: request has no metadata"}
		}
		values := md.Get(name)
		if len(values) == 0 || strings.TrimSpace(values[0]) == "" {
			return "", &Error{Code: CodeBlankKey, Message: "goredisratelimiter: metadata key " + name + " is missing or blank"}
		}
		value := strings.TrimSpace(values[0])
		if len(value) > MaxKeyLength {
			return "", &Error{Code: CodeKeyTooLong, Message: "goredisratelimiter: metadata key " + name + " exceeds " + strconv.Itoa(MaxKeyLength) + " bytes"}
		}
		return value, nil
	}
}

// PeerIPKey extracts the client IP from the gRPC peer address in the context.
func PeerIPKey(ctx context.Context) (string, error) {
	p, ok := peer.FromContext(ctx)
	if !ok || p.Addr == nil {
		return "", &Error{Code: CodeBlankKey, Message: "goredisratelimiter: context has no gRPC peer"}
	}
	addr := p.Addr.String()
	if host, _, err := net.SplitHostPort(addr); err == nil {
		addr = host
	}
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return "", &Error{Code: CodeBlankKey, Message: "goredisratelimiter: gRPC peer has no address"}
	}
	return addr, nil
}
