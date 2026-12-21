package orion

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestPushAuditLogSendsContract pins the wire contract of
// POST /v1/audit/logs: the Orion API Key travels in both headers and the body
// uses the console API's camelCase field names.
func TestPushAuditLogSendsContract(t *testing.T) {
	var gotPath, gotMethod, gotKey, gotSK, gotContentType string
	var gotInput map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotMethod = r.Method
		gotKey = r.Header.Get(apiKeyHeader)
		gotSK = r.Header.Get(apiKeyHeaderSK)
		gotContentType = r.Header.Get("Content-Type")
		if err := json.NewDecoder(r.Body).Decode(&gotInput); err != nil {
			t.Errorf("decode body: %v", err)
		}
		_, _ = w.Write([]byte(`{"code":200,"message":"成功","data":null}`))
	}))
	defer server.Close()

	input := AuditLogInput{
		Category:       "orion-知识库",
		Event:          "上传文件-需求文档.pdf",
		Level:          "info",
		OperatorUserID: "1234567890123456789",
		OperatorName:   "张三",
	}
	if err := PushAuditLog(context.Background(), server.URL+"/orion/", "  sk-license  ", input); err != nil {
		t.Fatalf("PushAuditLog: %v", err)
	}

	if gotPath != "/orion/v1/audit/logs" {
		t.Errorf("path = %q, want /orion/v1/audit/logs", gotPath)
	}
	if gotMethod != http.MethodPost {
		t.Errorf("method = %q, want POST", gotMethod)
	}
	if gotKey != "sk-license" {
		t.Errorf("NS-APIKEY = %q, want the trimmed key", gotKey)
	}
	if gotSK != "sk-license" {
		t.Errorf("NS-SK = %q, want the trimmed key", gotSK)
	}
	if gotContentType != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", gotContentType)
	}

	for key, want := range map[string]string{
		"category":       input.Category,
		"event":          input.Event,
		"level":          input.Level,
		"operatorUserId": input.OperatorUserID,
		"operatorName":   input.OperatorName,
	} {
		if got := gotInput[key]; got != want {
			t.Errorf("%s = %v, want %q", key, got, want)
		}
	}
}

// TestPushAuditLogRejectsFailedEnvelope keeps an Orion-side rejection
// distinguishable from a transport failure.
func TestPushAuditLogRejectsFailedEnvelope(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"code":400,"message":"invalid operator"}`))
	}))
	defer server.Close()

	err := PushAuditLog(context.Background(), server.URL+"/orion", "sk-license", AuditLogInput{})
	if !errors.Is(err, ErrUpstream) {
		t.Fatalf("err = %v, want ErrUpstream", err)
	}
	if !strings.Contains(err.Error(), "invalid operator") {
		t.Fatalf("err = %v, want Orion's message", err)
	}
}

// TestPushAuditLogMapsHTTPFailures mirrors the identity and asset clients.
func TestPushAuditLogMapsHTTPFailures(t *testing.T) {
	cases := []struct {
		status int
		want   error
	}{
		{http.StatusUnauthorized, ErrUnauthorized},
		{http.StatusForbidden, ErrUnauthorized},
		{http.StatusInternalServerError, ErrUnavailable},
		{http.StatusBadGateway, ErrUnavailable},
		{http.StatusBadRequest, ErrUpstream},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
			}))
			defer server.Close()

			err := PushAuditLog(context.Background(), server.URL+"/orion", "sk-license", AuditLogInput{})
			if !errors.Is(err, tc.want) {
				t.Fatalf("status %d: err = %v, want %v", tc.status, err, tc.want)
			}
		})
	}
}

// TestPushAuditLogRequiresCredentials makes sure an unconfigured deployment
// never issues an outbound request.
func TestPushAuditLogRequiresCredentials(t *testing.T) {
	if err := PushAuditLog(context.Background(), "", "sk-license", AuditLogInput{}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("empty root: err = %v, want ErrUnavailable", err)
	}
	if err := PushAuditLog(context.Background(), "http://orion.example", "   ", AuditLogInput{}); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("empty key: err = %v, want ErrUnauthorized", err)
	}
}

// TestPushAuditLogForwardsClientIP pins the transport for the operator IP:
// Orion reads client_ip from the request context, so the IP travels in
// X-Forwarded-For and never in the JSON body.
func TestPushAuditLogForwardsClientIP(t *testing.T) {
	var gotXFF string
	var gotInput map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotXFF = r.Header.Get("X-Forwarded-For")
		if err := json.NewDecoder(r.Body).Decode(&gotInput); err != nil {
			t.Errorf("decode body: %v", err)
		}
		_, _ = w.Write([]byte(`{"code":200,"message":"ok"}`))
	}))
	defer server.Close()

	input := AuditLogInput{
		Category:       "orion-知识库",
		Event:          "创建知识库-Demo",
		Level:          "info",
		OperatorUserID: "u1",
		OperatorName:   "张三",
		ClientIP:       " 203.0.113.9 ",
	}
	if err := PushAuditLog(context.Background(), server.URL+"/orion", "sk-license", input); err != nil {
		t.Fatalf("PushAuditLog: %v", err)
	}
	if gotXFF != "203.0.113.9" {
		t.Fatalf("X-Forwarded-For = %q, want 203.0.113.9", gotXFF)
	}
	if len(gotInput) != 5 {
		t.Fatalf("body keys = %v, want the fixed 5-field contract", gotInput)
	}
	for _, key := range []string{"clientIp", "client_ip", "clientIP"} {
		if _, exists := gotInput[key]; exists {
			t.Fatalf("body must not carry %q", key)
		}
	}
}

func TestPushAuditLogOmitsInvalidClientIP(t *testing.T) {
	for _, raw := range []string{"", "not-an-ip", "203.0.113.9\r\nX-Evil: 1", "203.0.113.9:8080"} {
		t.Run(raw, func(t *testing.T) {
			var gotXFF string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotXFF = r.Header.Get("X-Forwarded-For")
				_, _ = w.Write([]byte(`{"code":200,"message":"ok"}`))
			}))
			defer server.Close()

			if err := PushAuditLog(context.Background(), server.URL+"/orion", "sk-license", AuditLogInput{
				Category: "orion-知识库",
				Event:    "创建知识库-Demo",
				Level:    "info",
				ClientIP: raw,
			}); err != nil {
				t.Fatalf("PushAuditLog: %v", err)
			}
			if gotXFF != "" {
				t.Fatalf("X-Forwarded-For = %q, want empty", gotXFF)
			}
		})
	}
}
