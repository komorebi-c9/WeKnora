package types

import (
	"context"
	"encoding/json"
	"testing"
)

func TestClientIPContext(t *testing.T) {
	cases := []struct {
		name string
		ip   string
		want string
	}{
		{"empty", "", ""},
		{"invalid", "not-an-ip", ""},
		{"ipv4 with whitespace", " 203.0.113.9 ", "203.0.113.9"},
		{"ipv6 canonicalized", "2001:0db8:0000:0000:0000:0000:0000:0001", "2001:db8::1"},
		{"ipv4 mapped ipv6", "::ffff:203.0.113.9", "203.0.113.9"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := WithClientIP(context.Background(), tc.ip)
			if got := ClientIPFromContext(ctx); got != tc.want {
				t.Fatalf("ClientIPFromContext() = %q, want %q", got, tc.want)
			}
		})
	}
	if got := ClientIPFromContext(nil); got != "" {
		t.Fatalf("ClientIPFromContext(nil) = %q, want empty", got)
	}
}

func TestTaskInitiatorRoundTripsClientIP(t *testing.T) {
	requestCtx := WithClientIP(context.Background(), "203.0.113.9")
	requestCtx = context.WithValue(requestCtx, UserIDContextKey, "user-1")
	requestCtx = context.WithValue(requestCtx, TenantRoleContextKey, TenantRoleAdmin)

	initiator := TaskInitiatorFromContext(requestCtx)
	if initiator.ClientIP != "203.0.113.9" {
		t.Fatalf("TaskInitiatorFromContext() ClientIP = %q, want 203.0.113.9", initiator.ClientIP)
	}

	payload, err := json.Marshal(initiator)
	if err != nil {
		t.Fatalf("marshal initiator: %v", err)
	}
	var restored TaskInitiator
	if err := json.Unmarshal(payload, &restored); err != nil {
		t.Fatalf("unmarshal initiator: %v", err)
	}
	workerCtx := restored.Apply(context.Background())
	if got := ClientIPFromContext(workerCtx); got != "203.0.113.9" {
		t.Fatalf("restored ClientIP = %q, want 203.0.113.9", got)
	}
}

func TestTaskInitiatorKeepsClientIPForServiceActor(t *testing.T) {
	// Synthetic service actors still snapshot the client IP even though
	// UserID is intentionally left empty.
	requestCtx := WithClientIP(context.Background(), "198.51.100.7")
	requestCtx = context.WithValue(requestCtx, UserIDContextKey, "system-42")

	initiator := TaskInitiatorFromContext(requestCtx)
	if initiator.UserID != "" {
		t.Fatalf("synthetic user should stay empty, got %#v", initiator)
	}
	if initiator.ClientIP != "198.51.100.7" {
		t.Fatalf("ClientIP = %q, want 198.51.100.7", initiator.ClientIP)
	}
}

func TestTaskInitiatorLegacyPayloadHasNoClientIP(t *testing.T) {
	workerCtx := (TaskInitiator{}).Apply(context.Background())
	if got := ClientIPFromContext(workerCtx); got != "" {
		t.Fatalf("legacy ClientIP = %q, want empty", got)
	}
}
