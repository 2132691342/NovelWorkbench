// 本文件实现正文实体提及的持久化仓储。

package repo

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/2132691342/NovelWorkbench/backend/internal/domain"
)

// EntityRepo 正文实体提及持久化仓储。
type EntityRepo struct {
	db *gorm.DB // 事务入口
}

// NewEntityRepo 构造实体提及仓储。
func NewEntityRepo(db *gorm.DB) *EntityRepo {
	return &EntityRepo{db: db}
}

// ReplaceByChapter 整章覆盖写入实体提及（单事务先删后插，空列表等价于清空）。
func (r *EntityRepo) ReplaceByChapter(ctx context.Context, projectULID, chapterULID string,
	mentionList []domain.EntityMentionDO) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("chapter_ulid = ?", chapterULID).
			Delete(&domain.EntityMentionDO{}).Error; err != nil {
			return fmt.Errorf("delete entity mentions by chapter: %w", err)
		}
		if len(mentionList) == 0 {
			return nil
		}
		if err := tx.Create(&mentionList).Error; err != nil {
			return fmt.Errorf("create entity mentions: %w", err)
		}
		return nil
	})
}

// ListByChapter 查询章节的实体提及（按起始偏移升序）。
func (r *EntityRepo) ListByChapter(ctx context.Context, projectULID, chapterULID, entityTypeCode string) ([]domain.EntityMentionDO, error) {
	query := r.db.WithContext(ctx).Model(&domain.EntityMentionDO{}).
		Where("project_ulid = ? AND chapter_ulid = ?", projectULID, chapterULID)
	if entityTypeCode != "" {
		query = query.Where("entity_type_code = ?", entityTypeCode)
	}
	var dos []domain.EntityMentionDO
	if err := query.Order("start_offset ASC, end_offset ASC").Find(&dos).Error; err != nil {
		return nil, fmt.Errorf("list entity mentions: %w", err)
	}
	return dos, nil
}

// DeleteByProject 删除项目下全部实体提及（项目级联删除用）。
func (r *EntityRepo) DeleteByProject(ctx context.Context, projectULID string) error {
	if err := r.db.WithContext(ctx).
		Where("project_ulid = ?", projectULID).Delete(&domain.EntityMentionDO{}).Error; err != nil {
		return fmt.Errorf("delete entity mentions by project: %w", err)
	}
	return nil
}

// DeleteByChapter 删除章节下全部实体提及（章节删除用）。
func (r *EntityRepo) DeleteByChapter(ctx context.Context, chapterULID string) error {
	if err := r.db.WithContext(ctx).
		Where("chapter_ulid = ?", chapterULID).Delete(&domain.EntityMentionDO{}).Error; err != nil {
		return fmt.Errorf("delete entity mentions by chapter: %w", err)
	}
	return nil
}
