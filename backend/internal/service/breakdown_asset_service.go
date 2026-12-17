// 本文件实现拆书创作资产的 CRUD、应用与视图组装（运行调度见 breakdown_service.go）。
// 资产与源项目解耦：源项目删除后资产仍可复用；文风资产应用后写入目标项目文风设定。

package service

import (
	"context"
	"encoding/json"

	"github.com/2132691342/NovelWorkbench/backend/internal/domain"
	"github.com/2132691342/NovelWorkbench/backend/internal/pkg"
)

// ListAssets 查询创作资产列表（类型/状态/关键词过滤）。
func (s *BreakdownService) ListAssets(ctx context.Context, req *domain.CraftAssetListREQ) ([]domain.CraftAssetVO, error) {
	dos, err := s.breakdownRepo.ListAssets(ctx, req)
	if err != nil {
		return nil, err
	}
	vos := make([]domain.CraftAssetVO, 0, len(dos))
	for i := range dos {
		vos = append(vos, toCraftAssetVO(&dos[i]))
	}
	return vos, nil
}

// SaveAsset 新建或更新创作资产。
func (s *BreakdownService) SaveAsset(ctx context.Context, req *domain.CraftAssetSaveREQ) (domain.CraftAssetVO, error) {
	if req.AssetULID == "" {
		do := &domain.CraftAssetDO{
			AssetULID:       pkg.NewULID(domain.IDPrefixCraftAsset),
			AssetTypeCode:   req.AssetTypeCode,
			AssetTitle:      req.AssetTitle,
			ContentText:     req.ContentText,
			AssetStatusCode: domain.CraftAssetStatusActive,
		}
		if err := s.breakdownRepo.CreateAsset(ctx, do); err != nil {
			return domain.CraftAssetVO{}, err
		}
		return toCraftAssetVO(do), nil
	}
	current, err := s.breakdownRepo.GetAsset(ctx, req.AssetULID)
	if err != nil {
		return domain.CraftAssetVO{}, err
	}
	if current == nil {
		return domain.CraftAssetVO{}, pkg.NewBizError(domain.RespCodeNotFound, "创作资产不存在")
	}
	fields := map[string]any{
		"asset_type_code": req.AssetTypeCode,
		"asset_title":     req.AssetTitle,
		"content_text":    req.ContentText,
	}
	if err := s.breakdownRepo.UpdateAsset(ctx, req.AssetULID, fields); err != nil {
		return domain.CraftAssetVO{}, err
	}
	updated, err := s.breakdownRepo.GetAsset(ctx, req.AssetULID)
	if err != nil || updated == nil {
		return domain.CraftAssetVO{}, pkg.WrapBizError(domain.RespCodeStorageError, "创作资产回读失败", err)
	}
	return toCraftAssetVO(updated), nil
}

// DeleteAsset 删除创作资产（幂等：目标已不存在视为成功）。
func (s *BreakdownService) DeleteAsset(ctx context.Context, req *domain.CraftAssetDeleteREQ) error {
	current, err := s.breakdownRepo.GetAsset(ctx, req.AssetULID)
	if err != nil {
		return err
	}
	if current == nil {
		return nil
	}
	return s.breakdownRepo.DeleteAsset(ctx, req.AssetULID)
}

// ApplyAsset 把创作资产应用到目标项目：文风资产写入项目 style_text，其余记录应用计数。
func (s *BreakdownService) ApplyAsset(ctx context.Context, userULID string, req *domain.CraftAssetApplyREQ) (domain.CraftAssetVO, error) {
	if _, err := mustOwnProject(ctx, s.projectRepo, userULID, req.ProjectULID); err != nil {
		return domain.CraftAssetVO{}, err
	}
	asset, err := s.breakdownRepo.GetAsset(ctx, req.AssetULID)
	if err != nil {
		return domain.CraftAssetVO{}, err
	}
	if asset == nil {
		return domain.CraftAssetVO{}, pkg.NewBizError(domain.RespCodeNotFound, "创作资产不存在")
	}
	applyMode := req.ApplyModeCode
	if applyMode == "" {
		if asset.AssetTypeCode == domain.CraftAssetTypeStyle {
			applyMode = "style_prompt"
		} else {
			applyMode = "asset_copy"
		}
	}
	if applyMode == "style_prompt" {
		// 文风资产应用后成为该项目的写作风格指引（截断到项目字段上限）
		styleText := pkg.TruncateText(asset.ContentText, 1000)
		if err := s.projectRepo.Update(ctx, req.ProjectULID, map[string]any{"style_text": styleText}); err != nil {
			return domain.CraftAssetVO{}, err
		}
	}
	fields := map[string]any{
		"apply_count":        asset.ApplyCount + 1,
		"apply_project_ulid": req.ProjectULID,
	}
	if err := s.breakdownRepo.UpdateAsset(ctx, req.AssetULID, fields); err != nil {
		return domain.CraftAssetVO{}, err
	}
	updated, err := s.breakdownRepo.GetAsset(ctx, req.AssetULID)
	if err != nil || updated == nil {
		return domain.CraftAssetVO{}, pkg.WrapBizError(domain.RespCodeStorageError, "创作资产回读失败", err)
	}
	return toCraftAssetVO(updated), nil
}

// unmarshalBreakdownConfig 反序列化拆书配置（损坏数据返回零值配置）。
func unmarshalBreakdownConfig(configJSON string) domain.BreakdownRunConfigDTO {
	config := domain.BreakdownRunConfigDTO{}
	if configJSON == "" {
		return config
	}
	_ = json.Unmarshal([]byte(configJSON), &config)
	return config
}

// isBreakdownRunActive 判断拆书运行是否活跃。
func isBreakdownRunActive(statusCode string) bool {
	return statusCode == domain.BreakdownRunStatusQueued || statusCode == domain.BreakdownRunStatusRunning ||
		statusCode == domain.BreakdownRunStatusPaused
}

// dimensionCodeOfAssetType 资产类型反查维度编码。
func dimensionCodeOfAssetType(assetTypeCode string) string {
	switch assetTypeCode {
	case domain.CraftAssetTypeCharacter:
		return domain.BreakdownDimensionCharacter
	case domain.CraftAssetTypeStructure:
		return domain.BreakdownDimensionStructure
	case domain.CraftAssetTypeStyle:
		return domain.BreakdownDimensionStyle
	case domain.CraftAssetTypeCraft:
		return domain.BreakdownDimensionCraft
	case domain.CraftAssetTypeWorldview:
		return domain.BreakdownDimensionWorldview
	case domain.CraftAssetTypeOverall:
		return domain.BreakdownDimensionOverall
	case domain.CraftAssetTypeOpening:
		return domain.BreakdownDimensionOpening
	default:
		return assetTypeCode
	}
}

// dimensionNameOfAssetType 资产类型反查维度名称。
func dimensionNameOfAssetType(assetTypeCode string) string {
	for _, dimension := range breakdownDimensionList {
		if dimension.AssetTypeCode == assetTypeCode {
			return dimension.DimensionName
		}
	}
	return assetTypeCode
}

// toBreakdownRunVO 组装拆书运行视图对象。
func toBreakdownRunVO(do *domain.BreakdownRunDO, projectName string) domain.BreakdownRunVO {
	return domain.BreakdownRunVO{
		RunULID:              do.RunULID,
		ProjectULID:          do.ProjectULID,
		ProjectName:          projectName,
		RunStatusCode:        do.RunStatusCode,
		StageCode:            do.StageCode,
		TotalChapterCount:    do.TotalChapterCount,
		FinishedChapterCount: do.FinishedChapterCount,
		CurrentIndex:         do.CurrentIndex,
		TraceID:              do.TraceID,
		ErrorMessage:         do.ErrorMessage,
		CreatedAt:            pkg.FormatTime(do.CreatedAt),
		StartedAt:            pkg.FormatTime(do.StartedAt),
		FinishedAt:           pkg.FormatTime(do.FinishedAt),
	}
}

// toCraftAssetVO 组装创作资产视图对象。
func toCraftAssetVO(do *domain.CraftAssetDO) domain.CraftAssetVO {
	return domain.CraftAssetVO{
		AssetULID:         do.AssetULID,
		AssetTypeCode:     do.AssetTypeCode,
		AssetTitle:        do.AssetTitle,
		ContentText:       do.ContentText,
		SourceProjectULID: do.SourceProjectULID,
		SourceProjectName: do.SourceProjectName,
		SourceRunULID:     do.SourceRunULID,
		ApplyCount:        do.ApplyCount,
		AssetStatusCode:   do.AssetStatusCode,
		ApplyProjectULID:  do.ApplyProjectULID,
		CreatedAt:         pkg.FormatTime(do.CreatedAt),
		UpdatedAt:         pkg.FormatTime(do.UpdatedAt),
	}
}

// errTextOf 安全取错误文本。
func errTextOf(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
