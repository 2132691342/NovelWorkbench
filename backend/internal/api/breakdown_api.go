// 本文件实现拆书流水线与创作资产的 HTTP 处理器。

package api

import (
	"context"

	"github.com/gin-gonic/gin"

	"github.com/2132691342/NovelWorkbench/backend/internal/domain"
	"github.com/2132691342/NovelWorkbench/backend/internal/pkg"
	"github.com/2132691342/NovelWorkbench/backend/internal/service"
)

// BreakdownAPI 拆书流水线与创作资产 HTTP 处理器。
type BreakdownAPI struct {
	svc *service.BreakdownService
}

// NewBreakdownAPI 构造拆书处理器。
func NewBreakdownAPI(s *service.BreakdownService) *BreakdownAPI {
	return &BreakdownAPI{svc: s}
}

// RunCreate 创建拆书运行（POST /breakdown/run/create）。
func (a *BreakdownAPI) RunCreate(c *gin.Context) {
	var req domain.BreakdownRunCreateREQ
	if err := c.ShouldBindJSON(&req); err != nil {
		respondErr(c, "breakdown.run.create", bindErr(err))
		return
	}
	vo, err := a.svc.CreateRun(c.Request.Context(), c.GetString(pkg.ContextKeyUserULID), &req)
	if err != nil {
		respondErr(c, "breakdown.run.create", err)
		return
	}
	pkg.Ok(c, vo)
}

// RunList 分页查询拆书运行（POST /breakdown/run/list）。
func (a *BreakdownAPI) RunList(c *gin.Context) {
	var req domain.BreakdownRunListREQ
	if err := c.ShouldBindJSON(&req); err != nil {
		respondErr(c, "breakdown.run.list", bindErr(err))
		return
	}
	page, err := a.svc.ListRuns(c.Request.Context(), c.GetString(pkg.ContextKeyUserULID), &req)
	if err != nil {
		respondErr(c, "breakdown.run.list", err)
		return
	}
	pkg.Ok(c, page)
}

// RunDetail 查询拆书运行详情（GET /breakdown/run/detail/{RunULID}）。
func (a *BreakdownAPI) RunDetail(c *gin.Context) {
	vo, err := a.svc.Detail(c.Request.Context(), c.GetString(pkg.ContextKeyUserULID), c.Param("RunULID"))
	if err != nil {
		respondErr(c, "breakdown.run.detail", err)
		return
	}
	pkg.Ok(c, vo)
}

// RunPause 暂停拆书运行（POST /breakdown/run/pause）。
func (a *BreakdownAPI) RunPause(c *gin.Context) {
	a.runAction(c, "breakdown.run.pause", a.svc.Pause)
}

// RunResume 继续拆书运行（POST /breakdown/run/resume）。
func (a *BreakdownAPI) RunResume(c *gin.Context) {
	a.runAction(c, "breakdown.run.resume", a.svc.Resume)
}

// RunCancel 取消拆书运行（POST /breakdown/run/cancel）。
func (a *BreakdownAPI) RunCancel(c *gin.Context) {
	a.runAction(c, "breakdown.run.cancel", a.svc.Cancel)
}

// RunRetry 重试拆书运行（POST /breakdown/run/retry）。
func (a *BreakdownAPI) RunRetry(c *gin.Context) {
	a.runAction(c, "breakdown.run.retry", a.svc.Retry)
}

// runAction 拆书运行状态操作通用处理。
func (a *BreakdownAPI) runAction(c *gin.Context, opName string,
	action func(ctx context.Context, userULID, runULID string) (domain.BreakdownRunVO, error)) {
	var req domain.BreakdownRunIDREQ
	if err := c.ShouldBindJSON(&req); err != nil {
		respondErr(c, opName, bindErr(err))
		return
	}
	vo, err := action(c.Request.Context(), c.GetString(pkg.ContextKeyUserULID), req.RunULID)
	if err != nil {
		respondErr(c, opName, err)
		return
	}
	pkg.Ok(c, vo)
}

// AssetList 查询创作资产列表（POST /craft/asset/list）。
func (a *BreakdownAPI) AssetList(c *gin.Context) {
	var req domain.CraftAssetListREQ
	if err := c.ShouldBindJSON(&req); err != nil {
		respondErr(c, "craft.asset.list", bindErr(err))
		return
	}
	vos, err := a.svc.ListAssets(c.Request.Context(), &req)
	if err != nil {
		respondErr(c, "craft.asset.list", err)
		return
	}
	pkg.Ok(c, vos)
}

// AssetSave 新建/更新创作资产（POST /craft/asset/save）。
func (a *BreakdownAPI) AssetSave(c *gin.Context) {
	var req domain.CraftAssetSaveREQ
	if err := c.ShouldBindJSON(&req); err != nil {
		respondErr(c, "craft.asset.save", bindErr(err))
		return
	}
	vo, err := a.svc.SaveAsset(c.Request.Context(), &req)
	if err != nil {
		respondErr(c, "craft.asset.save", err)
		return
	}
	pkg.Ok(c, vo)
}

// AssetDelete 删除创作资产（POST /craft/asset/delete）。
func (a *BreakdownAPI) AssetDelete(c *gin.Context) {
	var req domain.CraftAssetDeleteREQ
	if err := c.ShouldBindJSON(&req); err != nil {
		respondErr(c, "craft.asset.delete", bindErr(err))
		return
	}
	if err := a.svc.DeleteAsset(c.Request.Context(), &req); err != nil {
		respondErr(c, "craft.asset.delete", err)
		return
	}
	pkg.Ok(c, nil)
}

// AssetApply 把创作资产应用到项目（POST /craft/asset/apply）。
func (a *BreakdownAPI) AssetApply(c *gin.Context) {
	var req domain.CraftAssetApplyREQ
	if err := c.ShouldBindJSON(&req); err != nil {
		respondErr(c, "craft.asset.apply", bindErr(err))
		return
	}
	vo, err := a.svc.ApplyAsset(c.Request.Context(), c.GetString(pkg.ContextKeyUserULID), &req)
	if err != nil {
		respondErr(c, "craft.asset.apply", err)
		return
	}
	pkg.Ok(c, vo)
}
