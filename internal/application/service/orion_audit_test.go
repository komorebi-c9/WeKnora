package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
)

func TestOrionKnowledgeAuditEvent(t *testing.T) {
	cases := []struct {
		action types.AuditAction
		name   string
		event  string
		level  string
		ok     bool
	}{
		{types.AuditActionKBCreated, " Demo ", "创建知识库-Demo", OrionAuditLevelInfo, true},
		{types.AuditActionKBDeleted, "Demo", "删除知识库-Demo", OrionAuditLevelWarning, true},
		{types.AuditActionKnowledgeCreated, "需求.pdf", "上传文件-需求.pdf", OrionAuditLevelInfo, true},
		{types.AuditActionKnowledgeDeleted, "需求.pdf", "删除文件-需求.pdf", OrionAuditLevelWarning, true},
		{types.AuditActionKBUpdated, "Demo", "", "", false},
		{types.AuditActionMemberAdded, "x", "", "", false},
	}
	for _, tc := range cases {
		event, level, ok := orionKnowledgeAuditEvent(tc.action, tc.name)
		if ok != tc.ok || event != tc.event || level != tc.level {
			t.Errorf("action %s: got (%q, %q, %v), want (%q, %q, %v)",
				tc.action, event, level, ok, tc.event, tc.level, tc.ok)
		}
	}
}

type orionAuditTestUsers struct{ user *types.User }

func (f orionAuditTestUsers) GetUserByID(context.Context, string) (*types.User, error) {
	return f.user, nil
}

type captureOrionAudit struct {
	captureKBActivityAudit
	action types.AuditAction
	name   string
}

func (c *captureOrionAudit) PublishKnowledgeAudit(_ context.Context, action types.AuditAction, name string) {
	c.action = action
	c.name = name
}

func TestPublishOrionKnowledgeAuditUsesOptionalSink(t *testing.T) {
	audit := &captureOrionAudit{}
	publishOrionKnowledgeAudit(context.Background(), audit, types.AuditActionKBDeleted, "Demo")
	if audit.action != types.AuditActionKBDeleted || audit.name != "Demo" {
		t.Fatalf("got (%q, %q), want (%q, Demo)",
			audit.action, audit.name, types.AuditActionKBDeleted)
	}

	// A plain AuditLogService (no Orion capability) must be a safe no-op.
	publishOrionKnowledgeAudit(context.Background(), &captureKBActivityAudit{}, types.AuditActionKBDeleted, "Demo")
}

func TestOrionAuditPushSendsFixedContract(t *testing.T) {
	var gotPath string
	var gotInput map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&gotInput); err != nil {
			t.Errorf("decode body: %v", err)
		}
		_, _ = w.Write([]byte(`{"code":200,"message":"ok"}`))
	}))
	defer server.Close()

	svc := &OrionAuditService{
		cfg: &config.Config{OrionAuth: &config.OrionAuthConfig{BaseURL: server.URL}},
		getAPIKey: func(context.Context) (string, error) {
			return "sk-license", nil
		},
		users: orionAuditTestUsers{user: &types.User{ID: "u1", Username: "张三"}},
	}

	if err := svc.push(context.Background(), "上传文件-需求.pdf", OrionAuditLevelInfo, "u1"); err != nil {
		t.Fatalf("push: %v", err)
	}

	if gotPath != "/orion/v1/audit/logs" {
		t.Errorf("path = %q, want /orion/v1/audit/logs", gotPath)
	}
	for key, want := range map[string]string{
		"category":       OrionAuditCategory,
		"event":          "上传文件-需求.pdf",
		"level":          OrionAuditLevelInfo,
		"operatorUserId": "u1",
		"operatorName":   "张三",
	} {
		if got := gotInput[key]; got != want {
			t.Errorf("%s = %v, want %q", key, got, want)
		}
	}
}

func TestOrionAuditPushSkipsWithoutKey(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		_, _ = w.Write([]byte(`{"code":200}`))
	}))
	defer server.Close()

	svc := &OrionAuditService{
		cfg: &config.Config{OrionAuth: &config.OrionAuthConfig{BaseURL: server.URL}},
		getAPIKey: func(context.Context) (string, error) {
			return "", nil
		},
	}
	if err := svc.push(context.Background(), "创建知识库-Demo", OrionAuditLevelInfo, "u1"); err != nil {
		t.Fatalf("push: %v", err)
	}
	if called {
		t.Fatal("push must not call Orion when no API key is configured")
	}
}

func TestOrionAuditPushForwardsClientIPFromContext(t *testing.T) {
	var gotXFF string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotXFF = r.Header.Get("X-Forwarded-For")
		_, _ = w.Write([]byte(`{"code":200,"message":"ok"}`))
	}))
	defer server.Close()

	svc := &OrionAuditService{
		cfg: &config.Config{OrionAuth: &config.OrionAuthConfig{BaseURL: server.URL}},
		getAPIKey: func(context.Context) (string, error) {
			return "sk-license", nil
		},
		users: orionAuditTestUsers{user: &types.User{ID: "u1", Username: "张三"}},
	}

	// Simulate the worker path: the inbound request context carries the
	// operator IP, TaskInitiator snapshots it, Apply restores it, and push
	// forwards it in X-Forwarded-For.
	requestCtx := types.WithClientIP(context.Background(), "203.0.113.9")
	requestCtx = context.WithValue(requestCtx, types.UserIDContextKey, "u1")
	workerCtx := types.TaskInitiatorFromContext(requestCtx).Apply(context.Background())

	if err := svc.push(workerCtx, "上传文件-需求.pdf", OrionAuditLevelInfo, "u1"); err != nil {
		t.Fatalf("push: %v", err)
	}
	if gotXFF != "203.0.113.9" {
		t.Fatalf("X-Forwarded-For = %q, want 203.0.113.9", gotXFF)
	}
}

func TestOrionAuditPushOmitsHeaderWithoutClientIP(t *testing.T) {
	var gotXFF string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotXFF = r.Header.Get("X-Forwarded-For")
		_, _ = w.Write([]byte(`{"code":200,"message":"ok"}`))
	}))
	defer server.Close()

	svc := &OrionAuditService{
		cfg: &config.Config{OrionAuth: &config.OrionAuthConfig{BaseURL: server.URL}},
		getAPIKey: func(context.Context) (string, error) {
			return "sk-license", nil
		},
		users: orionAuditTestUsers{user: &types.User{ID: "u1", Username: "张三"}},
	}
	if err := svc.push(context.Background(), "创建知识库-Demo", OrionAuditLevelInfo, "u1"); err != nil {
		t.Fatalf("push: %v", err)
	}
	if gotXFF != "" {
		t.Fatalf("X-Forwarded-For = %q, want empty", gotXFF)
	}
}
