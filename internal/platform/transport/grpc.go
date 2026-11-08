// Package transport supplies authenticated internal gRPC and content-free traces.
package transport

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"log/slog"
	"net"
	"os"
	"runtime/debug"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"google.golang.org/grpc"
	_ "google.golang.org/grpc/balancer/roundrobin"
	gc "google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/health"
	hv "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
)

const MaxMessage = 12 << 20
const TaskTimeout = 330 * time.Second
const DrainTimeout = 345 * time.Second

var rpcMeter = otel.Meter("reka.internal")
var rpcDuration, _ = rpcMeter.Float64Histogram("reka.operation.duration", metric.WithUnit("s"))
var rpcOutcomes, _ = rpcMeter.Int64Counter("reka.operation.count")

func Start(ctx context.Context, name string) (context.Context, func(error)) {
	started := time.Now()
	ctx, span := otel.Tracer("reka.internal").Start(ctx, name)
	return ctx, func(err error) {
		outcome := "ok"
		if err != nil {
			outcome = "error"
			span.SetStatus(codes.Error, "operation failed")
			slog.WarnContext(ctx, "operation failed", "operation", name, "error_code", status.Code(err).String())
		}
		attrs := metric.WithAttributes(attribute.String("operation", name), attribute.String("outcome", outcome))
		rpcDuration.Record(ctx, time.Since(started).Seconds(), attrs)
		rpcOutcomes.Add(ctx, 1, attrs)
		span.End()
	}
}

func TLSFromEnv(server bool) (*tls.Config, error) {
	certPath, keyPath := os.Getenv("RPC_CERT_FILE"), os.Getenv("RPC_KEY_FILE")
	_, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return nil, errors.New("RPC certificate/key required")
	}
	ca, err := os.ReadFile(os.Getenv("RPC_CA_FILE"))
	if err != nil {
		return nil, errors.New("RPC CA required")
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(ca) {
		return nil, errors.New("invalid RPC CA")
	}
	// Capture paths at construction: each client keeps its own service identity.
	load := func() (*tls.Certificate, error) {
		cert, err := tls.LoadX509KeyPair(certPath, keyPath)
		return &cert, err
	}
	c := &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots,
		GetCertificate:       func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return load() },
		GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return load() },
	}
	if server {
		c.ClientAuth = tls.RequireAndVerifyClientCert
		c.ClientCAs = roots
	}
	return c, nil
}

func Dial(target string) (*grpc.ClientConn, error) { return DialTimeout(target, 110*time.Second) }
func DialTimeout(target string, timeout time.Duration) (*grpc.ClientConn, error) {
	if timeout <= 0 {
		return nil, errors.New("positive RPC deadline required")
	}
	if strings.Contains(target, "://") || strings.ContainsAny(target, "/ @") {
		return nil, errors.New("RPC target must be host:port")
	}
	if _, _, err := net.SplitHostPort(target); err != nil {
		return nil, errors.New("RPC target must be host:port")
	}
	t, err := TLSFromEnv(false)
	if err != nil {
		return nil, err
	}
	return grpc.NewClient(target, grpc.WithTransportCredentials(credentials.NewTLS(t)), grpc.WithDisableRetry(), grpc.WithDefaultServiceConfig(`{"loadBalancingConfig":[{"round_robin":{}}]}`),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(MaxMessage), grpc.MaxCallSendMsgSize(MaxMessage)), grpc.WithKeepaliveParams(keepalive.ClientParameters{Time: 60 * time.Second, Timeout: 20 * time.Second, PermitWithoutStream: false}), grpc.WithUnaryInterceptor(clientTrace(timeout)))
}
func clientTrace(timeout time.Duration) grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoke grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		ctx, done := Start(ctx, method)
		carrier := propagation.MapCarrier{}
		propagation.TraceContext{}.Inject(ctx, carrier)
		for k, v := range carrier {
			ctx = metadata.AppendToOutgoingContext(ctx, k, v)
		}
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		err := invoke(ctx, method, req, reply, cc, opts...)
		done(err)
		return err
	}
}
func Role(ctx context.Context) string {
	p, ok := peer.FromContext(ctx)
	if !ok {
		return ""
	}
	a, ok := p.AuthInfo.(credentials.TLSInfo)
	if !ok || len(a.State.VerifiedChains) == 0 || len(a.State.PeerCertificates) == 0 {
		return ""
	}
	for _, u := range a.State.PeerCertificates[0].URIs {
		if u.Scheme == "spiffe" && u.Host == "reka" {
			return strings.TrimPrefix(u.Path, "/")
		}
	}
	return ""
}
func NewServer(roles ...string) (*grpc.Server, *health.Server, error) {
	return NewServerTimeout(110*time.Second, roles...)
}
func NewServerTimeout(timeout time.Duration, roles ...string) (*grpc.Server, *health.Server, error) {
	if timeout <= 0 {
		return nil, nil, errors.New("positive RPC deadline required")
	}
	t, err := TLSFromEnv(true)
	if err != nil {
		return nil, nil, err
	}
	allowed := map[string]bool{}
	for _, r := range roles {
		allowed[r] = true
	}
	s := grpc.NewServer(grpc.Creds(credentials.NewTLS(t)), grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{MinTime: 60 * time.Second, PermitWithoutStream: false}), grpc.KeepaliveParams(keepalive.ServerParameters{Time: 2 * time.Minute, Timeout: 20 * time.Second}), grpc.MaxRecvMsgSize(MaxMessage), grpc.MaxSendMsgSize(MaxMessage),
		grpc.UnaryInterceptor(func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (reply any, err error) {
			if !allowed[Role(ctx)] {
				return nil, status.Error(gc.PermissionDenied, "service identity denied")
			}
			md, _ := metadata.FromIncomingContext(ctx)
			carrier := propagation.MapCarrier{}
			for _, k := range []string{"traceparent", "tracestate"} {
				if v := md.Get(k); len(v) > 0 {
					carrier[k] = v[0]
				}
			}
			ctx = propagation.TraceContext{}.Extract(ctx, carrier)
			ctx, done := Start(ctx, info.FullMethod)
			defer func() {
				if recover() != nil {
					slog.ErrorContext(ctx, "RPC handler panic", "method", info.FullMethod, "stack", string(debug.Stack()))
					err = status.Error(gc.Internal, "internal error")
				}
				done(err)
			}()
			ctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			return next(ctx, req)
		}))
	h := health.NewServer()
	hv.RegisterHealthServer(s, h)
	h.SetServingStatus("", hv.HealthCheckResponse_SERVING)
	return s, h, nil
}
func Check(ctx context.Context, c grpc.ClientConnInterface) error {
	r, err := hv.NewHealthClient(c).Check(ctx, &hv.HealthCheckRequest{})
	if err != nil {
		return err
	}
	if r.Status != hv.HealthCheckResponse_SERVING {
		return errors.New("service not ready")
	}
	return nil
}
func Serve(ctx context.Context, s *grpc.Server, h *health.Server, addr string) error {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer l.Close()
	errs := make(chan error, 1)
	go func() { errs <- s.Serve(l) }()
	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
	}
	h.Shutdown()
	done := make(chan struct{})
	go func() { s.GracefulStop(); close(done) }()
	select {
	case <-done:
	case <-time.After(DrainTimeout):
		s.Stop()
	}
	return nil
}
