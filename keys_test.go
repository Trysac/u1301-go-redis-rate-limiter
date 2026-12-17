package goredisratelimiter_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"

	goredisratelimiter "github.com/Trysac/u1301-go-redis-rate-limiter"
)

func TestClientIPKey(t *testing.T) {
	tests := []struct {
		name       string
		remoteAddr string
		wantKey    string
		wantErr    bool
	}{
		{"host and port", "203.0.113.7:5555", "203.0.113.7", false},
		{"ipv6 host and port", "[2001:db8::1]:443", "2001:db8::1", false},
		{"host without port", "203.0.113.8", "203.0.113.8", false},
		{"blank address", "", "", true},
		{"port only", ":5555", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = tt.remoteAddr
			key, err := goredisratelimiter.ClientIPKey(req)
			if tt.wantErr {
				if !errors.Is(err, goredisratelimiter.ErrBlankKey) {
					t.Fatalf("want ErrBlankKey, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if key != tt.wantKey {
				t.Fatalf("key = %q, want %q", key, tt.wantKey)
			}
		})
	}
}

func TestHeaderKey(t *testing.T) {
	keyFunc := goredisratelimiter.HeaderKey("X-Client-ID")
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Client-ID", " tenant-42 ")
	key, err := keyFunc(req)
	if err != nil {
		t.Fatal(err)
	}
	if key != "tenant-42" {
		t.Fatalf("key = %q, want %q", key, "tenant-42")
	}
	missing := httptest.NewRequest(http.MethodGet, "/", nil)
	if _, err := keyFunc(missing); !errors.Is(err, goredisratelimiter.ErrBlankKey) {
		t.Fatalf("want ErrBlankKey, got %v", err)
	}
	req.Header.Set("X-Client-ID", strings.Repeat("x", goredisratelimiter.MaxKeyLength+1))
	if _, err := keyFunc(req); !errors.Is(err, goredisratelimiter.ErrKeyTooLong) {
		t.Fatalf("want ErrKeyTooLong, got %v", err)
	}
}

func TestMetadataKey(t *testing.T) {
	keyFunc := goredisratelimiter.MetadataKey("client-id")
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("client-id", " tenant-42 "))
	key, err := keyFunc(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if key != "tenant-42" {
		t.Fatalf("key = %q, want %q", key, "tenant-42")
	}
	if _, err := keyFunc(context.Background()); !errors.Is(err, goredisratelimiter.ErrBlankKey) {
		t.Fatalf("want ErrBlankKey for a context without metadata, got %v", err)
	}
	other := metadata.NewIncomingContext(context.Background(), metadata.Pairs("other-key", "v"))
	if _, err := keyFunc(other); !errors.Is(err, goredisratelimiter.ErrBlankKey) {
		t.Fatalf("want ErrBlankKey for missing metadata key, got %v", err)
	}
	long := metadata.NewIncomingContext(context.Background(), metadata.Pairs("client-id", strings.Repeat("x", goredisratelimiter.MaxKeyLength+1)))
	if _, err := keyFunc(long); !errors.Is(err, goredisratelimiter.ErrKeyTooLong) {
		t.Fatalf("want ErrKeyTooLong, got %v", err)
	}
}

func TestPeerIPKey(t *testing.T) {
	peerCtx := peer.NewContext(context.Background(), &peer.Peer{
		Addr: &net.TCPAddr{IP: net.ParseIP("198.51.100.4"), Port: 777},
	})
	key, err := goredisratelimiter.PeerIPKey(peerCtx)
	if err != nil {
		t.Fatal(err)
	}
	if key != "198.51.100.4" {
		t.Fatalf("key = %q, want %q", key, "198.51.100.4")
	}
	if _, err := goredisratelimiter.PeerIPKey(context.Background()); !errors.Is(err, goredisratelimiter.ErrBlankKey) {
		t.Fatalf("want ErrBlankKey for a context without peer, got %v", err)
	}
	noAddr := peer.NewContext(context.Background(), &peer.Peer{})
	if _, err := goredisratelimiter.PeerIPKey(noAddr); !errors.Is(err, goredisratelimiter.ErrBlankKey) {
		t.Fatalf("want ErrBlankKey for a peer without address, got %v", err)
	}
}
