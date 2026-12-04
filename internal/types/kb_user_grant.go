package types

import (
	"time"

	"gorm.io/gorm"
)

// KBUserRole is the grant level a user holds on one knowledge base inside the
// knowledge base's own tenant. It is intentionally separate from OrgMemberRole:
// organization sharing is tenant-to-tenant and has different cap rules.
type KBUserRole string

const (
	KBUserRoleViewer KBUserRole = "viewer"
	KBUserRoleEditor KBUserRole = "editor"
	KBUserRoleOwner  KBUserRole = "owner"
)

var kbUserRoleLevel = map[KBUserRole]int{
	KBUserRoleViewer: 1,
	KBUserRoleEditor: 2,
	KBUserRoleOwner:  3,
}

func (r KBUserRole) IsValid() bool {
	_, ok := kbUserRoleLevel[r]
	return ok
}

func (r KBUserRole) HasPermission(required KBUserRole) bool {
	return kbUserRoleLevel[r] >= kbUserRoleLevel[required]
}

// KBUserGrant is one (knowledge base, user) ACL row. Grants are only
// meaningful for users with an active membership in TenantID.
type KBUserGrant struct {
	ID              string         `json:"id" gorm:"type:varchar(36);primaryKey"`
	KnowledgeBaseID string         `json:"knowledge_base_id" gorm:"type:varchar(36);not null;index"`
	TenantID        uint64         `json:"tenant_id" gorm:"not null;index"`
	UserID          string         `json:"user_id" gorm:"type:varchar(36);not null;index"`
	Role            KBUserRole     `json:"role" gorm:"type:varchar(16);not null;default:'viewer'"`
	GrantedByUserID string         `json:"granted_by_user_id" gorm:"type:varchar(36);not null;default:''"`
	CreatedAt       time.Time      `json:"created_at"`
	UpdatedAt       time.Time      `json:"updated_at"`
	DeletedAt       gorm.DeletedAt `json:"deleted_at" gorm:"index"`

	KnowledgeBase *KnowledgeBase `json:"knowledge_base,omitempty" gorm:"foreignKey:KnowledgeBaseID"`
	User          *User          `json:"user,omitempty" gorm:"foreignKey:UserID"`
}

func (KBUserGrant) TableName() string {
	return "kb_user_grants"
}

// KBUserGrantResponse is the API projection. It never exposes GORM internals.
type KBUserGrantResponse struct {
	ID                string     `json:"id"`
	KnowledgeBaseID   string     `json:"knowledge_base_id"`
	UserID            string     `json:"user_id"`
	Username          string     `json:"username"`
	Email             string     `json:"email"`
	Avatar            string     `json:"avatar,omitempty"`
	Role              KBUserRole `json:"role"`
	GrantedByUserID   string     `json:"granted_by_user_id,omitempty"`
	GrantedByUsername string     `json:"granted_by_username,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
}

// CreateKBUserGrantRequest grants a tenant member access to a KB.
type CreateKBUserGrantRequest struct {
	UserID string     `json:"user_id" binding:"required"`
	Role   KBUserRole `json:"role" binding:"required"`
}

// UpdateKBUserGrantRequest changes an existing grant's role.
type UpdateKBUserGrantRequest struct {
	Role KBUserRole `json:"role" binding:"required"`
}
