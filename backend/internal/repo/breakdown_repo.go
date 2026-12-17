// 本文件实现拆书运行、章节明细与创作资产的持久化仓储。

package repo

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/2132691342/NovelWorkbench/backend/internal/domain"
)

// BreakdownRepo 拆书流水线持久化仓储：运行、章节明细与创作资产。
type BreakdownRepo struct {
	db *gorm.DB // 事务入口
}

// NewBreakdownRepo 构造拆书仓储。
func NewBreakdownRepo(db *gorm.DB) *BreakdownRepo {
	return &BreakdownRepo{db: db}
}

// CreateRun 插入拆书运行记录。
func (r *BreakdownRepo) CreateRun(ctx context.Context, do *domain.BreakdownRunDO) error {
	if err := r.db.WithContext(ctx).Create(do).Error; err != nil {
		return fmt.Errorf("create breakdown run: %w", err)
	}
	return nil
}

// UpdateRun 按列名增量更新拆书运行（map 更新防零值丢失）。
func (r *BreakdownRepo) UpdateRun(ctx context.Context, runULID string, fields map[string]any) error {
	result := r.db.WithContext(ctx).Model(&domain.BreakdownRunDO{}).
		Where("run_ulid = ?", runULID).Updates(fields)
	if result.Error != nil {
		return fmt.Errorf("update breakdown run: %w", result.Error)
	}
	return nil
}

// GetRun 按 ULID 查询拆书运行，不存在时返回 (nil, nil)。
func (r *BreakdownRepo) GetRun(ctx context.Context, runULID string) (*domain.BreakdownRunDO, error) {
	var do domain.BreakdownRunDO
	err := r.db.WithContext(ctx).Where("run_ulid = ?", runULID).First(&do).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("get breakdown run: %w", err)
	}
	return &do, nil
}

// ListRuns 分页查询拆书运行（创建时间倒序）。
func (r *BreakdownRepo) ListRuns(ctx context.Context, req *domain.BreakdownRunListREQ) ([]domain.BreakdownRunDO, int64, error) {
	query := r.db.WithContext(ctx).Model(&domain.BreakdownRunDO{})
	if req.ProjectULID != "" {
		query = query.Where("project_ulid = ?", req.ProjectULID)
	}
	if req.RunStatusCode != "" {
		query = query.Where("run_status_code = ?", req.RunStatusCode)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count breakdown runs: %w", err)
	}
	var dos []domain.BreakdownRunDO
	if err := query.Order("created_at DESC").
		Offset((req.PageNum - 1) * req.PageSize).Limit(req.PageSize).
		Find(&dos).Error; err != nil {
		return nil, 0, fmt.Errorf("list breakdown runs: %w", err)
	}
	return dos, total, nil
}

// ListRunsByStatus 查询指定状态的拆书运行（启动恢复与取消检查）。
func (r *BreakdownRepo) ListRunsByStatus(ctx context.Context, statusCodeList []string) ([]domain.BreakdownRunDO, error) {
	var dos []domain.BreakdownRunDO
	if err := r.db.WithContext(ctx).Where("run_status_code IN ?", statusCodeList).
		Order("created_at ASC").Find(&dos).Error; err != nil {
		return nil, fmt.Errorf("list breakdown runs by status: %w", err)
	}
	return dos, nil
}

// DeleteRunsByProject 删除项目下的全部拆书运行与章节明细（项目级联删除用）。
func (r *BreakdownRepo) DeleteRunsByProject(ctx context.Context, projectULID string) error {
	if err := r.db.WithContext(ctx).Where("project_ulid = ?", projectULID).
		Delete(&domain.BreakdownChapterDO{}).Error; err != nil {
		return fmt.Errorf("delete breakdown chapters by project: %w", err)
	}
	if err := r.db.WithContext(ctx).Where("project_ulid = ?", projectULID).
		Delete(&domain.BreakdownRunDO{}).Error; err != nil {
		return fmt.Errorf("delete breakdown runs by project: %w", err)
	}
	return nil
}

// CreateChapter 插入章节明细记录。
func (r *BreakdownRepo) CreateChapter(ctx context.Context, do *domain.BreakdownChapterDO) error {
	if err := r.db.WithContext(ctx).Create(do).Error; err != nil {
		return fmt.Errorf("create breakdown chapter: %w", err)
	}
	return nil
}

// UpdateChapter 按列名增量更新章节明细。
func (r *BreakdownRepo) UpdateChapter(ctx context.Context, detailULID string, fields map[string]any) error {
	result := r.db.WithContext(ctx).Model(&domain.BreakdownChapterDO{}).
		Where("detail_ulid = ?", detailULID).Updates(fields)
	if result.Error != nil {
		return fmt.Errorf("update breakdown chapter: %w", result.Error)
	}
	return nil
}

// ListChaptersByRun 查询运行的章节明细（按章节序号升序）。
func (r *BreakdownRepo) ListChaptersByRun(ctx context.Context, runULID string) ([]domain.BreakdownChapterDO, error) {
	var dos []domain.BreakdownChapterDO
	if err := r.db.WithContext(ctx).Where("run_ulid = ?", runULID).
		Order("chapter_index ASC").Find(&dos).Error; err != nil {
		return nil, fmt.Errorf("list breakdown chapters: %w", err)
	}
	return dos, nil
}

// CreateAsset 插入创作资产。
func (r *BreakdownRepo) CreateAsset(ctx context.Context, do *domain.CraftAssetDO) error {
	if err := r.db.WithContext(ctx).Create(do).Error; err != nil {
		return fmt.Errorf("create craft asset: %w", err)
	}
	return nil
}

// UpdateAsset 按列名增量更新创作资产。
func (r *BreakdownRepo) UpdateAsset(ctx context.Context, assetULID string, fields map[string]any) error {
	result := r.db.WithContext(ctx).Model(&domain.CraftAssetDO{}).
		Where("asset_ulid = ?", assetULID).Updates(fields)
	if result.Error != nil {
		return fmt.Errorf("update craft asset: %w", result.Error)
	}
	return nil
}

// DeleteAsset 删除创作资产。
func (r *BreakdownRepo) DeleteAsset(ctx context.Context, assetULID string) error {
	if err := r.db.WithContext(ctx).Where("asset_ulid = ?", assetULID).
		Delete(&domain.CraftAssetDO{}).Error; err != nil {
		return fmt.Errorf("delete craft asset: %w", err)
	}
	return nil
}

// GetAsset 按 ULID 查询创作资产，不存在时返回 (nil, nil)。
func (r *BreakdownRepo) GetAsset(ctx context.Context, assetULID string) (*domain.CraftAssetDO, error) {
	var do domain.CraftAssetDO
	err := r.db.WithContext(ctx).Where("asset_ulid = ?", assetULID).First(&do).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("get craft asset: %w", err)
	}
	return &do, nil
}

// ListAssets 查询创作资产（类型/状态/关键词过滤，创建时间倒序）。
func (r *BreakdownRepo) ListAssets(ctx context.Context, req *domain.CraftAssetListREQ) ([]domain.CraftAssetDO, error) {
	query := r.db.WithContext(ctx).Model(&domain.CraftAssetDO{})
	if req.AssetTypeCode != "" {
		query = query.Where("asset_type_code = ?", req.AssetTypeCode)
	}
	if req.AssetStatusCode != "" {
		query = query.Where("asset_status_code = ?", req.AssetStatusCode)
	}
	if req.KeywordText != "" {
		pattern := "%" + req.KeywordText + "%"
		query = query.Where("asset_title ILIKE ? OR content_text ILIKE ?", pattern, pattern)
	}
	var dos []domain.CraftAssetDO
	if err := query.Order("created_at DESC").Find(&dos).Error; err != nil {
		return nil, fmt.Errorf("list craft assets: %w", err)
	}
	return dos, nil
}

// ListAssetsByRun 查询某次拆书运行沉淀的资产（按类型排序）。
func (r *BreakdownRepo) ListAssetsByRun(ctx context.Context, runULID string) ([]domain.CraftAssetDO, error) {
	var dos []domain.CraftAssetDO
	if err := r.db.WithContext(ctx).Where("source_run_ulid = ?", runULID).
		Order("created_at ASC").Find(&dos).Error; err != nil {
		return nil, fmt.Errorf("list craft assets by run: %w", err)
	}
	return dos, nil
}
