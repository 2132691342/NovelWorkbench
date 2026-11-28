// 本文件实现发布导出模块的 HTTP 处理器：番茄分类表与整书发布包导出。

package api

import (
	"github.com/gin-gonic/gin"

	"github.com/2132691342/NovelWorkbench/backend/internal/domain"
	"github.com/2132691342/NovelWorkbench/backend/internal/pkg"
	"github.com/2132691342/NovelWorkbench/backend/internal/service"
)

// PublishAPI 发布导出模块 HTTP 处理器。
type PublishAPI struct {
	svc *service.PublishService
}

// NewPublishAPI 构造发布导出处理器。
func NewPublishAPI(s *service.PublishService) *PublishAPI {
	return &PublishAPI{svc: s}
}

// GenreList 番茄分类表（GET /publish/genre/list）。
func (a *PublishAPI) GenreList(c *gin.Context) {
	pkg.Ok(c, a.svc.GenreList())
}

// Export 导出整书发布包（POST /publish/export）。
func (a *PublishAPI) Export(c *gin.Context) {
	var req domain.PublishExportREQ
	if err := c.ShouldBindJSON(&req); err != nil {
		respondErr(c, "publish.export", bindErr(err))
		return
	}
	vo, err := a.svc.Export(c.Request.Context(), c.GetString(pkg.ContextKeyUserULID), &req)
	if err != nil {
		respondErr(c, "publish.export", err)
		return
	}
	pkg.Ok(c, vo)
}
