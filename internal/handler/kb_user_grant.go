package handler

import (
	"errors"
	"net/http"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

func kbUserGrantActor(c *gin.Context) (string, uint64) {
	caller := types.CallerFromContext(c.Request.Context())
	tenantID := caller.TenantID
	if tenantID == 0 {
		tenantID = c.GetUint64(types.TenantIDContextKey.String())
	}
	return caller.UserID, tenantID
}

func kbUserGrantError(err error) error {
	switch {
	case errors.Is(err, service.ErrKBUserGrantNotFound):
		return apperrors.NewNotFoundError("user grant not found")
	case errors.Is(err, service.ErrKBNotFound):
		return apperrors.NewNotFoundError("knowledge base not found")
	case errors.Is(err, service.ErrKBUserGrantInvalidRole),
		errors.Is(err, service.ErrKBUserGrantTargetInvalid),
		errors.Is(err, service.ErrKBUserGrantTenantMismatch):
		return apperrors.NewBadRequestError(err.Error())
	case errors.Is(err, service.ErrKBUserGrantNotOwner):
		return apperrors.NewForbiddenError("Permission denied to manage knowledge base user grants")
	case errors.Is(err, service.ErrKBUserGrantLastOwner):
		return apperrors.NewBadRequestError(err.Error())
	default:
		return apperrors.NewInternalServerError(err.Error())
	}
}

// ListKBUserGrants lists the intra-tenant user grants of a knowledge base.
func (h *KnowledgeBaseHandler) ListKBUserGrants(c *gin.Context) {
	if h.kbUserGrantService == nil {
		_ = c.Error(apperrors.NewInternalServerError("user grants unavailable"))
		return
	}
	actorID, tenantID := kbUserGrantActor(c)
	grants, err := h.kbUserGrantService.ListByKnowledgeBase(c.Request.Context(), c.Param("id"), actorID, tenantID)
	if err != nil {
		_ = c.Error(kbUserGrantError(err))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": grants})
}

// CreateKBUserGrant grants a tenant member access to a knowledge base.
func (h *KnowledgeBaseHandler) CreateKBUserGrant(c *gin.Context) {
	if h.kbUserGrantService == nil {
		_ = c.Error(apperrors.NewInternalServerError("user grants unavailable"))
		return
	}
	var req types.CreateKBUserGrantRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(apperrors.NewBadRequestError(err.Error()))
		return
	}
	actorID, tenantID := kbUserGrantActor(c)
	grant, err := h.kbUserGrantService.Grant(
		c.Request.Context(), c.Param("id"), req.UserID, req.Role, actorID, tenantID,
	)
	if err != nil {
		_ = c.Error(kbUserGrantError(err))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": grant})
}

// UpdateKBUserGrant changes a grant's role.
func (h *KnowledgeBaseHandler) UpdateKBUserGrant(c *gin.Context) {
	if h.kbUserGrantService == nil {
		_ = c.Error(apperrors.NewInternalServerError("user grants unavailable"))
		return
	}
	var req types.UpdateKBUserGrantRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(apperrors.NewBadRequestError(err.Error()))
		return
	}
	actorID, tenantID := kbUserGrantActor(c)
	if err := h.kbUserGrantService.UpdatePermission(
		c.Request.Context(), c.Param("grant_id"), req.Role, actorID, tenantID,
	); err != nil {
		_ = c.Error(kbUserGrantError(err))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// DeleteKBUserGrant revokes a grant.
func (h *KnowledgeBaseHandler) DeleteKBUserGrant(c *gin.Context) {
	if h.kbUserGrantService == nil {
		_ = c.Error(apperrors.NewInternalServerError("user grants unavailable"))
		return
	}
	actorID, tenantID := kbUserGrantActor(c)
	if err := h.kbUserGrantService.Revoke(
		c.Request.Context(), c.Param("grant_id"), actorID, tenantID,
	); err != nil {
		_ = c.Error(kbUserGrantError(err))
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}
