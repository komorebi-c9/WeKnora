package service

import (
	"context"
	"strings"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/infrastructure/orion"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

const (
	// OrionAuditCategory is the fixed Orion category for knowledge-base
	// activity. Every event pushed by OrionAuditService uses it.
	OrionAuditCategory = "orion-知识库"

	OrionAuditLevelInfo    = "info"
	OrionAuditLevelWarning = "warning"
)

// orionAuditUserLookup is the narrow slice of the user repository this service
// needs. It keeps the publisher unit-testable without a full repository fake.
type orionAuditUserLookup interface {
	GetUserByID(ctx context.Context, id string) (*types.User, error)
}

// OrionAuditService mirrors knowledge-base audit events to the Orion platform
// (POST {ORION_BASE_URL}/orion/v1/audit/logs).
//
// Pushes are detached from the business request: failure to reach Orion must
// never block or roll back a knowledge-base mutation, so every push runs in
// its own goroutine with a bounded timeout and only logs on error.
type OrionAuditService struct {
	cfg *config.Config
	// getAPIKey is a function rather than the concrete store so tests can
	// supply a key without a database. Nil means "not configured".
	getAPIKey func(context.Context) (string, error)
	users     orionAuditUserLookup
}

// NewOrionAuditService builds the publisher. A nil credential store leaves the
// service inert (every push is a no-op).
func NewOrionAuditService(
	cfg *config.Config,
	credentials *OrionCredentialStore,
	users interfaces.UserRepository,
) *OrionAuditService {
	svc := &OrionAuditService{cfg: cfg, users: users}
	if credentials != nil {
		svc.getAPIKey = credentials.GetAPIKey
	}
	return svc
}

// PublishKnowledgeAudit asynchronously mirrors one of the four audited
// knowledge-base operations: upload file, delete file, create knowledge base,
// delete knowledge base. Other actions are ignored.
//
// The actor is read from ctx (the worker path restores the original initiator
// via TaskInitiator.Apply). Operations without a human actor — background
// datasource syncs, system tasks — are not attributed to anyone and therefore
// skipped.
func (s *OrionAuditService) PublishKnowledgeAudit(
	ctx context.Context, action types.AuditAction, targetName string,
) {
	if s == nil || s.getAPIKey == nil {
		return
	}
	event, level, ok := orionKnowledgeAuditEvent(action, targetName)
	if !ok {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	actorID, _ := types.UserIDFromContext(ctx)
	actorID = strings.TrimSpace(actorID)
	if actorID == "" {
		return
	}

	// Keep context values (tenant, actor) but drop the request deadline and
	// cancellation: the handler may return before Orion answers.
	base := context.WithoutCancel(ctx)
	go func() {
		pushCtx, cancel := context.WithTimeout(base, orion.DefaultAuditTimeout)
		defer cancel()
		clientIP := types.ClientIPFromContext(pushCtx)
		logger.Infof(pushCtx,
			"[orion-audit] pushing event %q operator=%q client_ip=%q",
			event, actorID, clientIP)
		defer func() {
			if recovered := recover(); recovered != nil {
				logger.Warnf(pushCtx, "[orion-audit] push panicked for event %q client_ip=%q: %v",
					event, clientIP, recovered)
			}
		}()
		if err := s.push(pushCtx, event, level, actorID); err != nil {
			logger.Warnf(pushCtx, "[orion-audit] push failed for event %q client_ip=%q: %v",
				event, clientIP, err)
		}
	}()
}

// push performs the synchronous round trip. It is separate from
// PublishKnowledgeAudit so the wire behaviour can be tested deterministically.
func (s *OrionAuditService) push(
	ctx context.Context, event, level, actorUserID string,
) error {
	if s == nil || s.getAPIKey == nil {
		return nil
	}
	apiKey, err := s.getAPIKey(ctx)
	if err != nil {
		return err
	}
	if apiKey == "" {
		// Orion is not configured; nothing to push to.
		return nil
	}
	serviceRoot := ""
	if s.cfg != nil {
		serviceRoot = strings.TrimRight(strings.TrimSpace(s.cfg.OrionBaseURL()), "/")
	}
	if serviceRoot == "" {
		return nil
	}
	if !strings.HasSuffix(serviceRoot, OrionGatewayPath) {
		serviceRoot += OrionGatewayPath
	}
	return orion.PushAuditLog(ctx, serviceRoot, apiKey, orion.AuditLogInput{
		Category:       OrionAuditCategory,
		Event:          event,
		Level:          level,
		OperatorUserID: actorUserID,
		OperatorName:   s.operatorName(ctx, actorUserID),
		ClientIP:       types.ClientIPFromContext(ctx),
	})
}

// operatorName resolves the actor's display name. A missing row (deleted
// user) or a detached worker context falls back to the id so the remote log
// still carries a stable operator reference.
func (s *OrionAuditService) operatorName(ctx context.Context, actorUserID string) string {
	if s.users == nil {
		return actorUserID
	}
	user, err := s.users.GetUserByID(ctx, actorUserID)
	if err != nil || user == nil {
		return actorUserID
	}
	if name := strings.TrimSpace(user.Username); name != "" {
		return name
	}
	return actorUserID
}

// orionKnowledgeAuditEvent maps a local audit action to the fixed Orion event
// text and severity. Only the four knowledge-base operations are mirrored.
func orionKnowledgeAuditEvent(
	action types.AuditAction, targetName string,
) (event, level string, ok bool) {
	name := strings.TrimSpace(targetName)
	switch action {
	case types.AuditActionKBCreated:
		return "创建知识库-" + name, OrionAuditLevelInfo, true
	case types.AuditActionKBDeleted:
		return "删除知识库-" + name, OrionAuditLevelWarning, true
	case types.AuditActionKnowledgeCreated:
		return "上传文件-" + name, OrionAuditLevelInfo, true
	case types.AuditActionKnowledgeDeleted:
		return "删除文件-" + name, OrionAuditLevelWarning, true
	default:
		return "", "", false
	}
}
