package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type stubListKBGrantService struct {
	interfaces.KBUserGrantService
	visible map[string]types.KBUserRole
	public  map[string]bool
	counts  map[string]int64
}

func (s *stubListKBGrantService) PermissionsByKnowledgeBaseIDs(
	context.Context, string, uint64, []string,
) (map[string]types.KBUserRole, error) {
	return s.visible, nil
}

func (s *stubListKBGrantService) PublicKnowledgeBaseIDs(
	context.Context, string, uint64, []string,
) (map[string]bool, error) {
	return s.public, nil
}

func (s *stubListKBGrantService) CountByKnowledgeBaseIDs(
	context.Context, []string,
) (map[string]int64, error) {
	return s.counts, nil
}

func listKBGrantRouter(t *testing.T, caller types.Caller, grants interfaces.KBUserGrantService) *gin.Engine {
	return listKBGrantRouterWithCtx(t, types.WithCaller(context.Background(), caller), grants)
}

func listKBGrantRouterWithCtx(t *testing.T, ctx context.Context, grants interfaces.KBUserGrantService) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	h := &KnowledgeBaseHandler{
		service:            &stubListKBService{kbs: listGrantKBs()},
		kbUserGrantService: grants,
	}
	r.GET("/knowledge-bases", h.ListKnowledgeBases)
	return r
}

func listGrantKBs() []*types.KnowledgeBase {
	return []*types.KnowledgeBase{
		{ID: "mine", Name: "mine", TenantID: 7, CreatorID: "me"},
		{ID: "granted", Name: "granted", TenantID: 7, CreatorID: "someone-else"},
		{ID: "hidden", Name: "hidden", TenantID: 7, CreatorID: "someone-else"},
	}
}

func listKBGrantRows(t *testing.T, r *gin.Engine) map[string]map[string]interface{} {
	t.Helper()
	return listKBGrantRowsAt(t, r, "/knowledge-bases")
}

func listKBGrantRowsAt(t *testing.T, r *gin.Engine, target string) map[string]map[string]interface{} {
	t.Helper()
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", w.Code, w.Body.String())
	}
	var envelope struct {
		Success bool                     `json:"success"`
		Data    []map[string]interface{} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode: %v body=%s", err, w.Body.String())
	}
	rows := make(map[string]map[string]interface{}, len(envelope.Data))
	for _, row := range envelope.Data {
		rows[row["id"].(string)] = row
	}
	return rows
}

// A plain Contributor only sees the KBs they created and the ones granted to
// them; every row carries my_permission/visibility for the list grouping.
func TestListKBFiltersByUserGrants(t *testing.T) {
	grants := &stubListKBGrantService{
		visible: map[string]types.KBUserRole{"granted": types.KBUserRoleEditor},
		counts:  map[string]int64{"mine": 1},
	}
	rows := listKBGrantRows(t, listKBGrantRouter(t, types.Caller{
		TenantID: 7, UserID: "me", Role: types.TenantRoleContributor,
	}, grants))

	if _, ok := rows["hidden"]; ok {
		t.Fatalf("KB without a grant must be hidden: %v", rows)
	}
	if len(rows) != 2 {
		t.Fatalf("expected mine + granted, got %v", rows)
	}
	if rows["mine"]["visibility"] != "created" || rows["mine"]["my_permission"] != string(types.KBUserRoleOwner) {
		t.Errorf("created KB projection wrong: %v", rows["mine"])
	}
	if rows["granted"]["visibility"] != "shared" || rows["granted"]["my_permission"] != string(types.KBUserRoleEditor) {
		t.Errorf("granted KB projection wrong: %v", rows["granted"])
	}
	if count, _ := rows["mine"]["share_count"].(float64); count != 1 {
		t.Errorf("expected share_count 1 on mine, got %v", rows["mine"]["share_count"])
	}
}

// Under the public policy, grant-less KBs stay in the workspace lists as
// read-only "public" rows instead of explicit shares.
func TestListKBPublicPolicyShowsGrantlessKB(t *testing.T) {
	grants := &stubListKBGrantService{
		visible: map[string]types.KBUserRole{
			"hidden":  types.KBUserRoleViewer,
			"granted": types.KBUserRoleEditor,
		},
		public: map[string]bool{"hidden": true},
		counts: map[string]int64{"mine": 1},
	}
	rows := listKBGrantRows(t, listKBGrantRouter(t, types.Caller{
		TenantID: 7, UserID: "me", Role: types.TenantRoleContributor,
	}, grants))

	if len(rows) != 3 {
		t.Fatalf("expected mine + granted + public, got %v", rows)
	}
	if rows["hidden"]["visibility"] != "public" || rows["hidden"]["my_permission"] != string(types.KBUserRoleViewer) {
		t.Errorf("public KB projection wrong: %v", rows["hidden"])
	}
	if rows["granted"]["visibility"] != "shared" || rows["granted"]["my_permission"] != string(types.KBUserRoleEditor) {
		t.Errorf("explicit grant projection wrong: %v", rows["granted"])
	}
}

// A route-admitted principal (NS-SK) carries no data API-key scope, so a
// non-admin member must still be filtered by user grants. This pins the
// regression where NS-SK's synthetic full-access scope bypassed the filter.
func TestListKBOrionSKRouteAdmissionStillFiltersByGrants(t *testing.T) {
	grants := &stubListKBGrantService{
		visible: map[string]types.KBUserRole{"granted": types.KBUserRoleEditor},
		counts:  map[string]int64{"mine": 1},
	}
	ctx := types.WithRouteAdmission(
		types.WithCaller(context.Background(), types.Caller{
			TenantID: 7, UserID: "me", Role: types.TenantRoleContributor,
		}),
		types.RouteAdmission{WorkspaceFullAccess: true},
	)
	rows := listKBGrantRows(t, listKBGrantRouterWithCtx(t, ctx, grants))

	if _, ok := rows["hidden"]; ok {
		t.Fatalf("NS-SK route admission must not grant KB visibility: %v", rows)
	}
	if len(rows) != 2 {
		t.Fatalf("expected mine + granted, got %v", rows)
	}
}

// A genuine full-access API key keeps its privileged, grant-independent view.
func TestListKBFullAccessAPIKeySeesEveryKB(t *testing.T) {
	grants := &stubListKBGrantService{visible: map[string]types.KBUserRole{}}
	ctx := types.WithTenantAPIKeyScope(
		types.WithCaller(context.Background(), types.Caller{
			TenantID: 7, UserID: "me", Role: types.TenantRoleContributor,
		}),
		types.TenantAPIKeyScope{ScopeType: types.APIKeyScopeTenant, FullAccess: true},
	)
	rows := listKBGrantRows(t, listKBGrantRouterWithCtx(t, ctx, grants))

	if len(rows) != 3 {
		t.Fatalf("full-access API key should see all 3 KBs, got %v", rows)
	}
}

// Tenant Admins keep full visibility without consulting grants.
func TestListKBAdminSeesEveryKB(t *testing.T) {
	grants := &stubListKBGrantService{visible: map[string]types.KBUserRole{}}
	rows := listKBGrantRows(t, listKBGrantRouter(t, types.Caller{
		TenantID: 7, UserID: "admin", Role: types.TenantRoleAdmin,
	}, grants))

	if len(rows) != 3 {
		t.Fatalf("admin should see all 3 KBs, got %v", rows)
	}
	if rows["hidden"]["visibility"] != "admin" || rows["hidden"]["my_permission"] != string(types.KBUserRoleOwner) {
		t.Errorf("admin projection wrong: %v", rows["hidden"])
	}
}

// The permission filter keeps only KBs the caller can write to. Viewer-only
// rows stay in the default/all list but drop out under permission=editor.
func TestListKBPermissionEditorFiltersWritableOnly(t *testing.T) {
	grants := &stubListKBGrantService{
		visible: map[string]types.KBUserRole{
			"granted": types.KBUserRoleEditor,
			"hidden":  types.KBUserRoleViewer,
		},
		public: map[string]bool{"hidden": true},
	}
	r := listKBGrantRouter(t, types.Caller{
		TenantID: 7, UserID: "me", Role: types.TenantRoleContributor,
	}, grants)

	for _, target := range []string{"/knowledge-bases", "/knowledge-bases?permission=all", "/knowledge-bases?permission=bogus"} {
		rows := listKBGrantRowsAt(t, r, target)
		if len(rows) != 3 {
			t.Errorf("%s: expected all 3 visible KBs, got %v", target, rows)
		}
	}

	rows := listKBGrantRowsAt(t, r, "/knowledge-bases?permission=editor")
	if len(rows) != 2 {
		t.Fatalf("editor filter should keep mine + granted, got %v", rows)
	}
	if _, ok := rows["hidden"]; ok {
		t.Errorf("viewer-only KB must be filtered out: %v", rows)
	}
	if rows["mine"]["my_permission"] != string(types.KBUserRoleOwner) ||
		rows["granted"]["my_permission"] != string(types.KBUserRoleEditor) {
		t.Errorf("editor filter projection wrong: %v", rows)
	}
}
