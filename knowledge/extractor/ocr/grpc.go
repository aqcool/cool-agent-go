package ocr

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	internalpb "github.com/aqcool/cool-agent-go/knowledge/extractor/ocr/internal/pb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const maxMessageBytes = 256 << 20

type endpoint struct {
	Target     string
	ServerName string
	TLS        bool
}

type rpcError struct {
	Code       string
	StatusCode codes.Code
	Message    string
}

func (e *rpcError) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("TurboOCR gRPC %s: %s", e.StatusCode, e.Message)
	}
	return fmt.Sprintf("TurboOCR gRPC %s (%s): %s", e.StatusCode, e.Code, e.Message)
}

// ErrorCode returns the TurboOCR provider code, or an empty string if absent.
func ErrorCode(err error) string {
	var rpcErr *rpcError
	if errors.As(err, &rpcErr) {
		return rpcErr.Code
	}
	return ""
}

func parseEndpoint(value string) (endpoint, error) {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return endpoint{}, fmt.Errorf("endpoint is required")
	}

	tlsEnabled := false
	authority := raw
	if strings.Contains(raw, "://") {
		parsed, err := url.Parse(raw)
		if err != nil {
			return endpoint{}, fmt.Errorf("invalid gRPC endpoint: %w", err)
		}
		switch strings.ToLower(parsed.Scheme) {
		case "grpc":
		case "grpcs":
			tlsEnabled = true
		default:
			return endpoint{}, fmt.Errorf("endpoint scheme must be grpc or grpcs")
		}
		if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Path != "" && parsed.Path != "/") {
			return endpoint{}, fmt.Errorf("gRPC endpoint must not contain credentials, path, query, or fragment")
		}
		authority = parsed.Host
	}

	host, portText, err := net.SplitHostPort(authority)
	if err != nil || strings.TrimSpace(host) == "" {
		return endpoint{}, fmt.Errorf("gRPC endpoint must use host:port format")
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return endpoint{}, fmt.Errorf("gRPC endpoint has an invalid port")
	}
	return endpoint{
		Target:     net.JoinHostPort(host, strconv.Itoa(port)),
		ServerName: host,
		TLS:        tlsEnabled,
	}, nil
}

type turboClient struct {
	connection *grpc.ClientConn
	service    internalpb.OCRServiceClient
}

func dialTurbo(endpoint string) (*turboClient, error) {
	parsed, err := parseEndpoint(endpoint)
	if err != nil {
		return nil, err
	}
	transport := credentials.TransportCredentials(insecure.NewCredentials())
	if parsed.TLS {
		transport = credentials.NewTLS(&tls.Config{
			MinVersion: tls.VersionTLS12,
			ServerName: parsed.ServerName,
		})
	}
	connection, err := grpc.NewClient(
		parsed.Target,
		grpc.WithTransportCredentials(transport),
		grpc.WithDefaultCallOptions(
			grpc.MaxCallSendMsgSize(maxMessageBytes),
			grpc.MaxCallRecvMsgSize(maxMessageBytes),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("create TurboOCR gRPC client: %w", err)
	}
	return &turboClient{connection: connection, service: internalpb.NewOCRServiceClient(connection)}, nil
}

func (c *turboClient) Close() error {
	if c == nil || c.connection == nil {
		return nil
	}
	return c.connection.Close()
}

func (c *turboClient) Health(ctx context.Context) (*internalpb.HealthResponse, error) {
	var trailer metadata.MD
	response, err := c.service.Health(ctx, &internalpb.HealthRequest{}, grpc.Trailer(&trailer))
	return response, wrapRPCError(err, trailer)
}

func (c *turboClient) Recognize(ctx context.Context, request *internalpb.OCRRequest) (*internalpb.OCRResponse, error) {
	var trailer metadata.MD
	response, err := c.service.Recognize(ctx, request, grpc.Trailer(&trailer))
	return response, wrapRPCError(err, trailer)
}

func (c *turboClient) RecognizePDF(ctx context.Context, request *internalpb.OCRPDFRequest) (*internalpb.OCRPDFResponse, error) {
	var trailer metadata.MD
	response, err := c.service.RecognizePDF(ctx, request, grpc.Trailer(&trailer))
	return response, wrapRPCError(err, trailer)
}

func wrapRPCError(err error, trailer metadata.MD) error {
	if err == nil {
		return nil
	}
	grpcStatus, ok := status.FromError(err)
	if !ok {
		return err
	}
	return &rpcError{
		Code:       strings.TrimSpace(firstMetadataValue(trailer, "x-error-code")),
		StatusCode: grpcStatus.Code(),
		Message:    strings.TrimSpace(grpcStatus.Message()),
	}
}

func firstMetadataValue(values metadata.MD, key string) string {
	items := values.Get(key)
	if len(items) == 0 {
		return ""
	}
	return items[0]
}

// Validate checks the gRPC address without connecting.
func (p Turbo) Validate() error { _, err := parseEndpoint(p.Endpoint); return err }

// Health returns the service status, response mode and capability JSON.
func (p Turbo) Health(ctx context.Context) (string, string, string, error) {
	c, err := dialTurbo(p.Endpoint)
	if err != nil {
		return "", "", "", err
	}
	defer c.Close()
	v, err := c.Health(ctx)
	if err != nil {
		return "", "", "", err
	}
	return v.GetStatus(), v.GetResponseMode(), v.GetCapabilitiesJson(), nil
}
