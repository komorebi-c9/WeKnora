package orion

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	// DefaultAuditTimeout bounds one audit-log push round trip.
	DefaultAuditTimeout = 10 * time.Second

	// auditLogsPath is appended to the Orion service root, i.e. the origin
	// plus the "/orion" prefix (http://host:9298/orion).
	auditLogsPath = "/v1/audit/logs"
)

// AuditLogInput is the body of POST /orion/v1/audit/logs. Field names follow
// the console API's camelCase serialisation.
type AuditLogInput struct {
	Category       string `json:"category"`
	Event          string `json:"event"`
	Level          string `json:"level"`
	OperatorUserID string `json:"operatorUserId"`
	OperatorName   string `json:"operatorName"`
	// ClientIP is the operator's resolved client IP. It is not part of the
	// Orion request body: Orion reads client_ip from the request context, so
	// PushAuditLog sends it in X-Forwarded-For instead.
	ClientIP string `json:"-"`
}

// PushAuditLog writes one audit event to Orion.
//
// serviceRoot is the Orion service root including the "/orion" prefix, so the
// request goes to {serviceRoot}/v1/audit/logs. apiKey is the platform-wide
// Orion API Key and travels in both NS-APIKEY and NS-SK (setAPIKeyHeaders), the
// same headers the model and asset sides use.
//
// The response envelope is read only to decide success: Orion answers
// {code,message,data} with code 200 on success.
func PushAuditLog(ctx context.Context, serviceRoot, apiKey string, in AuditLogInput) error {
	root := strings.TrimRight(strings.TrimSpace(serviceRoot), "/")
	apiKey = strings.TrimSpace(apiKey)
	switch {
	case root == "":
		return fmt.Errorf("%w: orion service root is empty", ErrUnavailable)
	case apiKey == "":
		return ErrUnauthorized
	}

	payload, err := json.Marshal(in)
	if err != nil {
		return fmt.Errorf("%w: encode audit log: %v", ErrUpstream, err)
	}

	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, DefaultAuditTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(
		ctx, http.MethodPost, root+auditLogsPath, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	setAPIKeyHeaders(req, apiKey)
	if ip := net.ParseIP(strings.TrimSpace(in.ClientIP)); ip != nil {
		req.Header.Set("X-Forwarded-For", ip.String())
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")

	resp, err := (&http.Client{Timeout: DefaultAuditTimeout}).Do(req)
	if err != nil {
		// The error text never contains the request headers, so the key cannot
		// leak through this path.
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()

	switch {
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden:
		return ErrUnauthorized
	case resp.StatusCode >= http.StatusInternalServerError:
		return fmt.Errorf("%w: http %d", ErrUnavailable, resp.StatusCode)
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return fmt.Errorf("%w: http %d", ErrUpstream, resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return fmt.Errorf("%w: reading response: %v", ErrUnavailable, err)
	}
	if len(body) > maxResponseBytes {
		return fmt.Errorf("%w: response exceeds %d bytes", ErrUpstream, maxResponseBytes)
	}

	var env envelope
	if err := json.Unmarshal(body, &env); err != nil {
		return fmt.Errorf("%w: malformed envelope: %v", ErrUpstream, err)
	}
	if env.Code != http.StatusOK {
		return fmt.Errorf("%w: code %d: %s", ErrUpstream, env.Code, strings.TrimSpace(env.Message))
	}
	return nil
}
