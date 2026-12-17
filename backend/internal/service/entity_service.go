// 本文件实现正文实体识别业务：确定性匹配优先、模型补齐未命中专名、结果写回 entity_mentions。
// 抽取结果供编辑器高亮、角色关系自动发现、伏笔章节定位回填共用同一份索引。

package service

import (
	"context"
	"strings"
	"time"

	"github.com/cloudwego/eino/schema"

	"github.com/2132691342/NovelWorkbench/backend/internal/ai"
	"github.com/2132691342/NovelWorkbench/backend/internal/domain"
	"github.com/2132691342/NovelWorkbench/backend/internal/pkg"
	"github.com/2132691342/NovelWorkbench/backend/internal/repo"
)

// 实体抽取规模约束。
const (
	entityExtractModelTimeout = 90 * time.Second // 模型补齐调用超时
	entityExtractPromptRunes  = 12000            // 进入补齐提示词的正文上限
	entityExtractSystemPrompt = "你是小说正文实体抽取器。只输出 JSON 数组，不写任何解释或代码围栏。"
)

// EntityService 正文实体识别业务：词表装配、抽取、持久化与实体列表查询。
type EntityService struct {
	entityRepo     *repo.EntityRepo
	projectRepo    *repo.ProjectRepo
	chapterRepo    *repo.ChapterRepo
	characterRepo  *repo.CharacterRepo
	loreRepo       *repo.LoreRepo
	continuityRepo *repo.ContinuityRepo
	providerSvc    *ModelProviderService
	aiClient       *ai.Client
}

// NewEntityService 构造实体识别服务。
func NewEntityService(entityRepo *repo.EntityRepo, projectRepo *repo.ProjectRepo, chapterRepo *repo.ChapterRepo,
	characterRepo *repo.CharacterRepo, loreRepo *repo.LoreRepo, continuityRepo *repo.ContinuityRepo,
	providerSvc *ModelProviderService, aiClient *ai.Client) *EntityService {
	return &EntityService{
		entityRepo: entityRepo, projectRepo: projectRepo, chapterRepo: chapterRepo,
		characterRepo: characterRepo, loreRepo: loreRepo, continuityRepo: continuityRepo,
		providerSvc: providerSvc, aiClient: aiClient,
	}
}

// Extract 抽取章节正文中的实体：确定性词表匹配优先，UseModelFlag 为真时再让模型补未命中专名。
// PersistFlag 非 false 时整章覆盖写入 entity_mentions，并回填伏笔的埋设/回收章节定位。
func (s *EntityService) Extract(ctx context.Context, userULID string, req *domain.EntityExtractREQ) (domain.EntityExtractVO, error) {
	if _, err := mustOwnProject(ctx, s.projectRepo, userULID, req.ProjectULID); err != nil {
		return domain.EntityExtractVO{}, err
	}
	chapter, err := s.chapterRepo.GetByULID(ctx, req.ChapterULID)
	if err != nil {
		return domain.EntityExtractVO{}, err
	}
	if chapter == nil || chapter.ProjectULID != req.ProjectULID {
		return domain.EntityExtractVO{}, pkg.NewBizError(domain.RespCodeNotFound, "章节不存在")
	}
	contentText := req.ContentText
	if strings.TrimSpace(contentText) == "" {
		contentText = chapter.ContentText
	}
	if strings.TrimSpace(contentText) == "" {
		return domain.EntityExtractVO{ProjectULID: req.ProjectULID, ChapterULID: req.ChapterULID,
			MentionList: []domain.EntityMentionVO{}}, nil
	}
	lexicon, err := s.buildLexicon(ctx, req.ProjectULID)
	if err != nil {
		return domain.EntityExtractVO{}, err
	}
	mentionList := ai.ExtractEntityMentions(contentText, lexicon)
	modelUsedFlag := false
	if req.UseModelFlag && s.aiClient != nil && s.providerSvc != nil {
		modelItems, modelErr := s.extractByModel(ctx, userULID, contentText, mentionList)
		if modelErr != nil {
			pkg.SLogger().Warnw("实体模型补齐失败，保留规则匹配结果", "chapter_ulid", req.ChapterULID, "error", modelErr)
		} else {
			mentionList = ai.MergeModelMentions(contentText, mentionList, modelItems)
			modelUsedFlag = true
		}
	}
	vo := domain.EntityExtractVO{
		ProjectULID:   req.ProjectULID,
		ChapterULID:   req.ChapterULID,
		MentionList:   toEntityMentionVOList(mentionList, lexicon, req.ProjectULID, req.ChapterULID),
		MentionCount:  len(mentionList),
		EntityCount:   countDistinctEntities(mentionList),
		ModelUsedFlag: modelUsedFlag,
	}
	if req.PersistFlag == nil || *req.PersistFlag {
		doList := make([]domain.EntityMentionDO, 0, len(mentionList))
		for i := range mentionList {
			doList = append(doList, domain.EntityMentionDO{
				MentionULID:     pkg.NewULID(domain.IDPrefixEntityMention),
				ProjectULID:     req.ProjectULID,
				ChapterULID:     req.ChapterULID,
				SurfaceText:     mentionList[i].SurfaceText,
				EntityTypeCode:  mentionList[i].EntityTypeCode,
				EntityULID:      mentionList[i].EntityULID,
				StartOffset:     mentionList[i].StartOffset,
				EndOffset:       mentionList[i].EndOffset,
				ConfidenceValue: mentionList[i].ConfidenceValue,
				SourceQuoteText: mentionList[i].SourceQuoteText,
			})
		}
		if err := s.entityRepo.ReplaceByChapter(ctx, req.ProjectULID, req.ChapterULID, doList); err != nil {
			return domain.EntityExtractVO{}, pkg.WrapBizError(domain.RespCodeStorageError, "实体提及写入失败", err)
		}
		s.backfillHookChapters(ctx, req.ProjectULID, req.ChapterULID, mentionList)
	}
	return vo, nil
}

// List 查询章节已落库的实体提及（带实体名称回填）。
func (s *EntityService) List(ctx context.Context, userULID string, req *domain.EntityMentionListREQ) ([]domain.EntityMentionVO, error) {
	if _, err := mustOwnProject(ctx, s.projectRepo, userULID, req.ProjectULID); err != nil {
		return nil, err
	}
	dos, err := s.entityRepo.ListByChapter(ctx, req.ProjectULID, req.ChapterULID, req.EntityTypeCode)
	if err != nil {
		return nil, err
	}
	lexicon, err := s.buildLexicon(ctx, req.ProjectULID)
	if err != nil {
		return nil, err
	}
	nameMap := make(map[string]string, len(lexicon))
	for i := range lexicon {
		if lexicon[i].EntityULID != "" {
			nameMap[lexicon[i].EntityULID] = lexicon[i].SurfaceText
		}
	}
	vos := make([]domain.EntityMentionVO, 0, len(dos))
	for i := range dos {
		vos = append(vos, domain.EntityMentionVO{
			MentionULID:     dos[i].MentionULID,
			ProjectULID:     dos[i].ProjectULID,
			ChapterULID:     dos[i].ChapterULID,
			SurfaceText:     dos[i].SurfaceText,
			EntityTypeCode:  dos[i].EntityTypeCode,
			EntityULID:      dos[i].EntityULID,
			EntityName:      nameMap[dos[i].EntityULID],
			StartOffset:     dos[i].StartOffset,
			EndOffset:       dos[i].EndOffset,
			ConfidenceValue: dos[i].ConfidenceValue,
			SourceQuoteText: dos[i].SourceQuoteText,
		})
	}
	return vos, nil
}

// buildLexicon 从项目角色卡与设定条目构造词表（角色名 0.9、别名 0.75、设定名 0.9）。
func (s *EntityService) buildLexicon(ctx context.Context, projectULID string) ([]ai.EntityLexiconItem, error) {
	return buildEntityLexicon(ctx, s.characterRepo, s.loreRepo, projectULID)
}

// extractByModel 让模型补齐规则未命中的专名（失败返回错误，调用方保留规则结果）。
func (s *EntityService) extractByModel(ctx context.Context, userULID, contentText string,
	existing []ai.ExtractedMention) ([]ai.ModelEntityItem, error) {
	spec, err := s.providerSvc.ChatSpecOf(ctx, userULID, "")
	if err != nil {
		return nil, err
	}
	existingText := make([]string, 0, len(existing))
	for i := range existing {
		existingText = append(existingText, existing[i].SurfaceText)
	}
	promptText := "从正文中找出所有专名（角色、地点、物品、规则/体系、事件），已有清单不要重复：\n" +
		"已有：" + strings.Join(existingText, "、") + "\n" +
		"输出 JSON 数组，每项 {\"surface_text\":\"原文专名\",\"entity_type_code\":\"character|world|rule|item|place|event\",\"quote_text\":\"原文短引\"}。\n" +
		"正文：\n" + truncateRunes(contentText, entityExtractPromptRunes)
	callCtx, cancel := context.WithTimeout(ctx, entityExtractModelTimeout)
	defer cancel()
	reply, err := s.aiClient.Generate(callCtx, spec, []*schema.Message{
		{Role: schema.System, Content: entityExtractSystemPrompt},
		{Role: schema.User, Content: promptText},
	})
	if err != nil {
		return nil, err
	}
	if reply == nil {
		return nil, nil
	}
	return ai.ParseModelEntityItems(reply.Content), nil
}

// backfillHookChapters 用抽取到的实体文本回填伏笔的埋设/回收章节定位（只补空字段，不覆盖人工填写）。
func (s *EntityService) backfillHookChapters(ctx context.Context, projectULID, chapterULID string,
	mentionList []ai.ExtractedMention) {
	if len(mentionList) == 0 || s.continuityRepo == nil {
		return
	}
	hookList, err := s.continuityRepo.ListHooksByProject(ctx, projectULID, "")
	if err != nil || len(hookList) == 0 {
		return
	}
	surfaceText := make([]string, 0, len(mentionList))
	for i := range mentionList {
		surfaceText = append(surfaceText, mentionList[i].SurfaceText)
	}
	for i := range hookList {
		hook := &hookList[i]
		related := hookMatchesSurfaces(hook.DescriptionText, surfaceText)
		if !related {
			continue
		}
		fields := map[string]any{}
		if hook.SetupChapterULID == "" && hook.HookStatusCode == domain.HookStatusCodePlanned {
			fields["setup_chapter_ulid"] = chapterULID
			fields["hook_status_code"] = domain.HookStatusCodePlanted
		}
		if hook.PayoffChapterULID == "" && (hook.HookStatusCode == domain.HookStatusCodePlanted ||
			hook.HookStatusCode == domain.HookStatusCodeEchoed) {
			fields["payoff_chapter_ulid"] = chapterULID
			fields["hook_status_code"] = domain.HookStatusCodeEchoed
		}
		if len(fields) == 0 {
			continue
		}
		if err := s.continuityRepo.UpdateHook(ctx, hook.HookULID, fields); err != nil {
			pkg.SLogger().Warnw("伏笔章节定位回填失败", "hook_ulid", hook.HookULID, "error", err)
		}
	}
}

// hookMatchesSurfaces 判断伏笔描述是否提到任一实体表面名（双字以上专名直接包含匹配）。
func hookMatchesSurfaces(descriptionText string, surfaceList []string) bool {
	for _, surface := range surfaceList {
		if len([]rune(surface)) >= 2 && strings.Contains(descriptionText, surface) {
			return true
		}
	}
	return false
}

// splitAliasText 拆分逗号/顿号分隔的别名文本。
func splitAliasText(aliasText string) []string {
	fields := strings.FieldsFunc(aliasText, func(r rune) bool {
		return r == ',' || r == '，' || r == '、' || r == ';' || r == '；'
	})
	result := make([]string, 0, len(fields))
	for _, item := range fields {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

// countDistinctEntities 统计去重实体数（有实体 ULID 按 ULID，否则按类型+表面名）。
func countDistinctEntities(mentionList []ai.ExtractedMention) int {
	seen := make(map[string]bool, len(mentionList))
	for i := range mentionList {
		key := mentionList[i].EntityULID
		if key == "" {
			key = mentionList[i].EntityTypeCode + "\x1f" + mentionList[i].SurfaceText
		}
		seen[key] = true
	}
	return len(seen)
}

// toEntityMentionVOList 把抽取结果组装为视图对象（回填实体名称与归属）。
func toEntityMentionVOList(mentionList []ai.ExtractedMention, lexicon []ai.EntityLexiconItem,
	projectULID, chapterULID string) []domain.EntityMentionVO {
	nameMap := make(map[string]string, len(lexicon))
	for i := range lexicon {
		if lexicon[i].EntityULID != "" {
			nameMap[lexicon[i].EntityULID] = lexicon[i].SurfaceText
		}
	}
	vos := make([]domain.EntityMentionVO, 0, len(mentionList))
	for i := range mentionList {
		vos = append(vos, domain.EntityMentionVO{
			ProjectULID:     projectULID,
			ChapterULID:     chapterULID,
			SurfaceText:     mentionList[i].SurfaceText,
			EntityTypeCode:  mentionList[i].EntityTypeCode,
			EntityULID:      mentionList[i].EntityULID,
			EntityName:      nameMap[mentionList[i].EntityULID],
			StartOffset:     mentionList[i].StartOffset,
			EndOffset:       mentionList[i].EndOffset,
			ConfidenceValue: mentionList[i].ConfidenceValue,
			SourceQuoteText: mentionList[i].SourceQuoteText,
		})
	}
	return vos
}
