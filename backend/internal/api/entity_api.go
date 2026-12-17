// 本文件实现正文实体识别模块的 HTTP 处理器：章节实体抽取与已落库实体列表查询。

package api

import (
	"github.com/gin-gonic/gin"

	"github.com/2132691342/NovelWorkbench/backend/internal/domain"
	"github.com/2132691342/NovelWorkbench/backend/internal/pkg"
	"github.com/2132691342/NovelWorkbench/backend/internal/service"
)

// EntityAPI 正文实体识别模块 HTTP 处理器。
type EntityAPI struct {
	svc *service.EntityService
}

// NewEntityAPI 构造实体识别处理器。
func NewEntityAPI(s *service.EntityService) *EntityAPI {
	return &EntityAPI{svc: s}
}

// Extract 抽取章节正文实体（POST /entity/extract）。
func (a *EntityAPI) Extract(c *gin.Context) {
	var req domain.EntityExtractREQ
	if err := c.ShouldBindJSON(&req); err != nil {
		respondErr(c, "entity.extract", bindErr(err))
		return
	}
	vo, err := a.svc.Extract(c.Request.Context(), c.GetString(pkg.ContextKeyUserULID), &req)
	if err != nil {
		respondErr(c, "entity.extract", err)
		return
	}
	pkg.Ok(c, vo)
}

// List 查询章节已落库实体提及（POST /entity/list）。
func (a *EntityAPI) List(c *gin.Context) {
	var req domain.EntityMentionListREQ
	if err := c.ShouldBindJSON(&req); err != nil {
		respondErr(c, "entity.list", bindErr(err))
		return
	}
	vos, err := a.svc.List(c.Request.Context(), c.GetString(pkg.ContextKeyUserULID), &req)
	if err != nil {
		respondErr(c, "entity.list", err)
		return
	}
	pkg.Ok(c, vos)
}
