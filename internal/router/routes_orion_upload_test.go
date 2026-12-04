package router

import (
	"net/http"
	"testing"

	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/gin-gonic/gin"
)

func TestRegisterOrionSKRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	params := RouterParams{
		KnowledgeHandler: &handler.KnowledgeHandler{},
		KBHandler:        &handler.KnowledgeBaseHandler{},
	}
	resolver := middleware.NewOrionIdentityResolver(nil)
	guards := &rbacGuards{}

	RegisterOrionSKUploadRoutes(r, params, resolver, guards)
	RegisterOrionSKKnowledgeBaseRoutes(r, params, resolver, guards)

	registered := map[string]bool{}
	for _, route := range r.Routes() {
		registered[route.Method+" "+route.Path] = true
	}
	for _, want := range []string{
		http.MethodPost + " " + OrionKnowledgeFilePath,
		http.MethodGet + " " + OrionKnowledgeBasesPath,
	} {
		if !registered[want] {
			t.Errorf("%s was not registered", want)
		}
	}
}
