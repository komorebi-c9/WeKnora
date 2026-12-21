package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

func runClientIPProbe(t *testing.T, remoteAddr, xff string, trusted []string) string {
	t.Helper()
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	if len(trusted) > 0 {
		if err := engine.SetTrustedProxies(trusted); err != nil {
			t.Fatalf("SetTrustedProxies: %v", err)
		}
	}
	engine.Use(ClientIPContext())

	var got string
	engine.GET("/probe", func(c *gin.Context) {
		got = types.ClientIPFromContext(c.Request.Context())
		c.Status(http.StatusNoContent)
	})

	req := httptest.NewRequest(http.MethodGet, "/probe", nil)
	req.RemoteAddr = remoteAddr
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
	}
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
	return got
}

func TestClientIPContextPicksLeftmostForwardedIPAcrossDynamicHops(t *testing.T) {
	// 100.125.x.x is a cloud NAT/LB hop whose address may change at any time;
	// the leftmost entry is the operator's real IP.
	got := runClientIPProbe(t, "10.0.0.2:12345", "123.115.86.194, 100.125.229.8", []string{"10.0.0.0/8"})
	if got != "123.115.86.194" {
		t.Fatalf("ClientIPFromContext() = %q, want 123.115.86.194", got)
	}
}

func TestClientIPContextSkipsInvalidForwardedEntries(t *testing.T) {
	got := runClientIPProbe(t, "10.0.0.2:12345", "unknown, 123.115.86.194, 100.125.228.18", []string{"10.0.0.0/8"})
	if got != "123.115.86.194" {
		t.Fatalf("ClientIPFromContext() = %q, want 123.115.86.194", got)
	}
}

func TestClientIPContextFallsBackToRemoteAddrWithoutForwardedHeader(t *testing.T) {
	got := runClientIPProbe(t, "198.51.100.7:12345", "", nil)
	if got != "198.51.100.7" {
		t.Fatalf("ClientIPFromContext() = %q, want 198.51.100.7", got)
	}
}

func TestClientIPContextNormalizesIPv4MappedIPv6(t *testing.T) {
	got := runClientIPProbe(t, "10.0.0.2:12345", "::ffff:123.115.86.194, 100.125.229.8", []string{"10.0.0.0/8"})
	if got != "123.115.86.194" {
		t.Fatalf("ClientIPFromContext() = %q, want 123.115.86.194", got)
	}
}
