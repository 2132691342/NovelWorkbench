// 本文件实现工作流实体抽取步骤：词表装配与实体提及写回（抽取规则见 ai/entity_extract.go）。

package service

import (
	"context"
	"fmt"

	"github.com/2132691342/NovelWorkbench/backend/internal/ai"
	"github.com/2132691342/NovelWorkbench/backend/internal/domain"
	"github.com/2132691342/NovelWorkbench/backend/internal/pkg"
	"github.com/2132691342/NovelWorkbench/backend/internal/repo"
)

// stepExtract 正文实体抽取：对章节当前正文（无候选）做确定性词表匹配并写回 entity_mentions。
// 失败不阻断运行：抽取是增强索引，缺了也不影响正文与门禁。
func (s *WorkflowService) stepExtract(ctx context.Context, chapter *domain.ChapterDO) (workflowStepResult, string, string, error) {
	if s.entityRepo == nil || s.characterRepo == nil || s.loreRepo == nil {
		return workflowStepResult{OutputText: "实体抽取未配置"}, "跳过：实体抽取未配置", `{}`, nil
	}
	lexicon, err := buildEntityLexicon(ctx, s.characterRepo, s.loreRepo, chapter.ProjectULID)
	if err != nil {
		return workflowStepResult{}, "", "", err
	}
	mentionList := ai.ExtractEntityMentions(chapter.ContentText, lexicon)
	doList := make([]domain.EntityMentionDO, 0, len(mentionList))
	for i := range mentionList {
		doList = append(doList, domain.EntityMentionDO{
			MentionULID:     pkg.NewULID(domain.IDPrefixEntityMention),
			ProjectULID:     chapter.ProjectULID,
			ChapterULID:     chapter.ChapterULID,
			SurfaceText:     mentionList[i].SurfaceText,
			EntityTypeCode:  mentionList[i].EntityTypeCode,
			EntityULID:      mentionList[i].EntityULID,
			StartOffset:     mentionList[i].StartOffset,
			EndOffset:       mentionList[i].EndOffset,
			ConfidenceValue: mentionList[i].ConfidenceValue,
			SourceQuoteText: mentionList[i].SourceQuoteText,
		})
	}
	if err := s.entityRepo.ReplaceByChapter(ctx, chapter.ProjectULID, chapter.ChapterULID, doList); err != nil {
		return workflowStepResult{}, "", "", err
	}
	summaryText := "实体提及 " + intToText(int64(len(mentionList))) + " 处"
	return workflowStepResult{OutputText: summaryText}, summaryText,
		fmt.Sprintf(`{"mention_count":%d}`, len(mentionList)), nil
}

// buildEntityLexicon 从角色卡与设定条目装配实体词表（抽取服务与工作流步骤共用）。
func buildEntityLexicon(ctx context.Context, characterRepo *repo.CharacterRepo, loreRepo *repo.LoreRepo,
	projectULID string) ([]ai.EntityLexiconItem, error) {
	characterList, err := characterRepo.ListByProject(ctx, projectULID, "", "")
	if err != nil {
		return nil, err
	}
	loreList, err := loreRepo.ListByProject(ctx, projectULID, "", "")
	if err != nil {
		return nil, err
	}
	lexicon := make([]ai.EntityLexiconItem, 0, len(characterList)*2+len(loreList))
	for i := range characterList {
		lexicon = append(lexicon, ai.EntityLexiconItem{
			SurfaceText: characterList[i].CharacterName, EntityTypeCode: domain.EntityTypeCharacter,
			EntityULID: characterList[i].CharacterULID, ConfidenceValue: 0.9,
		})
		for _, alias := range splitAliasText(characterList[i].AliasText) {
			lexicon = append(lexicon, ai.EntityLexiconItem{
				SurfaceText: alias, EntityTypeCode: domain.EntityTypeCharacter,
				EntityULID: characterList[i].CharacterULID, ConfidenceValue: 0.75,
			})
		}
	}
	for i := range loreList {
		if loreList[i].LoreTypeCode == domain.EntityTypeNote {
			continue
		}
		lexicon = append(lexicon, ai.EntityLexiconItem{
			SurfaceText: loreList[i].LoreName, EntityTypeCode: loreList[i].LoreTypeCode,
			EntityULID: loreList[i].LoreULID, ConfidenceValue: 0.9,
		})
	}
	return lexicon, nil
}
