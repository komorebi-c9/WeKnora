package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
)

type fakeMCPEndpointHandlerService struct {
	interfaces.MCPEndpointService
	current *types.MCPEndpoint
	updates int
	rotates int
}

func (f *fakeMCPEndpointHandlerService) Update(
	_ context.Context, _ uint64, _ string, upd interfaces.MCPEndpointUpdate,
) (*types.MCPEndpoint, error) {
	f.updates++
	// Mirror the real service: the shared flag is provisioned by the system and
	// cannot be toggled by an update.
	if upd.Shared != nil && *upd.Shared != f.current.Shared {
		return nil, apperrors.NewBadRequestError(
			"the shared MCP endpoint is provisioned automatically and cannot be converted")
	}
	if upd.Name != nil {
		f.current.Name = *upd.Name
	}
	return f.current, nil
}

func (f *fakeMCPEndpointHandlerService) RotateToken(
	_ context.Context, _ uint64, _ string,
) (*types.MCPEndpoint, string, error) {
	f.rotates++
	f.current.TokenHash = "rotated-hash"
	return f.current, "mcp_rotated_token", nil
}

func TestMCPEndpointResponseUsesStaticSharedPath(t *testing.T) {
	shared := mcpEndpointResponse(&types.MCPEndpoint{ID: "ep-1", TenantID: 7, Shared: true}, "")
	if shared["path"] != "/mcp" {
		t.Fatalf("shared path = %v, want /mcp", shared["path"])
	}
	if _, ok := shared["shared_path"]; ok {
		t.Fatal("shared_path is no longer part of the response")
	}
	if shared["shared"] != true {
		t.Fatalf("shared flag = %v", shared["shared"])
	}

	plain := mcpEndpointResponse(&types.MCPEndpoint{ID: "ep-1", TenantID: 7}, "")
	if plain["path"] != "/mcp/ep-1" {
		t.Fatalf("endpoint path = %v, want /mcp/ep-1", plain["path"])
	}
}

func newMCPEndpointUpdateEngine(t *testing.T, svc *fakeMCPEndpointHandlerService) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := NewMCPEndpointHandler(svc, nil, nil, nil)
	r.Use(func(c *gin.Context) {
		c.Set(types.TenantIDContextKey.String(), uint64(7))
		c.Next()
	})
	r.PUT("/api/v1/mcp-endpoints/:endpoint_id", h.UpdateMCPEndpoint)
	return r
}

func putMCPEndpoint(t *testing.T, r *gin.Engine, payload string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/mcp-endpoints/ep-1", bytes.NewBufferString(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response %q: %v", w.Body.String(), err)
	}
	data, _ := body["data"].(map[string]any)
	return w.Code, data
}

// A normal endpoint is saved with shared=false by the UI. That must not rotate
// its token, otherwise every save silently disconnects the clients.
func TestUpdateMCPEndpointKeepsTokenWhenSharedIsAlreadyFalse(t *testing.T) {
	svc := &fakeMCPEndpointHandlerService{current: &types.MCPEndpoint{
		ID: "ep-1", TenantID: 7, Name: "normal", Enabled: true, TokenHash: "existing-hash",
	}}
	r := newMCPEndpointUpdateEngine(t, svc)

	code, data := putMCPEndpoint(t, r, `{"name":"renamed","shared":false}`)
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	if svc.rotates != 0 {
		t.Fatalf("a normal endpoint must not rotate on save, got %d rotations", svc.rotates)
	}
	if _, ok := data["token"]; ok {
		t.Fatal("response must not carry a token when nothing was rotated")
	}
}

func TestUpdateMCPEndpointRejectsDemotingTheSharedRow(t *testing.T) {
	svc := &fakeMCPEndpointHandlerService{current: &types.MCPEndpoint{
		ID: "ep-1", TenantID: 7, Name: "shared", Enabled: true, Shared: true,
	}}
	r := newMCPEndpointUpdateEngine(t, svc)

	code, _ := putMCPEndpoint(t, r, `{"shared":false}`)
	if code != http.StatusBadRequest {
		t.Fatalf("status %d, want 400", code)
	}
	if svc.rotates != 0 {
		t.Fatalf("a rejected conversion must not rotate, got %d", svc.rotates)
	}
}

func TestUpdateMCPEndpointDoesNotRotateWhileStayingShared(t *testing.T) {
	svc := &fakeMCPEndpointHandlerService{current: &types.MCPEndpoint{
		ID: "ep-1", TenantID: 7, Name: "shared", Enabled: true, Shared: true,
	}}
	r := newMCPEndpointUpdateEngine(t, svc)

	code, data := putMCPEndpoint(t, r, `{"shared":true,"name":"team"}`)
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	if svc.rotates != 0 {
		t.Fatalf("staying shared must not rotate, got %d", svc.rotates)
	}
	if _, ok := data["token"]; ok {
		t.Fatal("shared endpoint must not return a token")
	}
	if data["shared"] != true {
		t.Fatalf("endpoint must stay shared: %v", data)
	}
}
