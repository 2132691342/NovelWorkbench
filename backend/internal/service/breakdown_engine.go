// 本文件实现拆书运行执行引擎：逐章并发拆解（断点续跑）、六维汇总生成与创作资产沉淀。
// 运行创建、控制与查询见 breakdown_service.go；资产 CRUD 与应用见 breakdown_asset_service.go。

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/cloudwego/eino/schema"

	"github.com/2132691342/NovelWorkbench/backend/internal/ai"
	"github.com/2132691342/NovelWorkbench/backend/internal/domain"
	"github.com/2132691342/NovelWorkbench/backend/internal/pkg"
)

// executeRun 执行一次拆书运行：逐章拆解（并发 + 断点续跑）→ 六维汇总 → 沉淀资产。
func (s *BreakdownService) executeRun(runULID string) {
	ctx := context.Background()
	runDO, err := s.breakdownRepo.GetRun(ctx, runULID)
	if err != nil || runDO == nil {
		return
	}
	if runDO.RunStatusCode != domain.BreakdownRunStatusQueued {
		return
	}
	config := unmarshalBreakdownConfig(runDO.ConfigJSON)
	if err := s.breakdownRepo.UpdateRun(ctx, runULID, map[string]any{
		"run_status_code": domain.BreakdownRunStatusRunning,
		"started_at":      time.Now(),
	}); err != nil {
		return
	}
	chapterList, err := s.breakdownRepo.ListChaptersByRun(ctx, runULID)
	if err != nil || len(chapterList) == 0 {
		s.failRun(ctx, runDO, "拆书章节明细读取失败")
		return
	}
	// 逐章并发拆解（限制并发数），已成功的章节跳过实现断点续跑
	semaphore := make(chan struct{}, breakdownChapterConcurrency)
	var waitGroup sync.WaitGroup
	for i := range chapterList {
		if chapterList[i].ChapterStatusCode == domain.BreakdownChapterStatusSuccess {
			continue
		}
		if s.stopRequested(ctx, runULID) {
			return
		}
		waitGroup.Add(1)
		semaphore <- struct{}{}
		go func(detail *domain.BreakdownChapterDO) {
			defer waitGroup.Done()
			defer func() { <-semaphore }()
			s.runChapter(ctx, runDO, config, detail)
		}(&chapterList[i])
	}
	waitGroup.Wait()
	if s.stopRequested(ctx, runULID) {
		return
	}
	// 检查是否全部成功
	updatedList, err := s.breakdownRepo.ListChaptersByRun(ctx, runULID)
	if err != nil {
		s.failRun(ctx, runDO, "拆书章节状态回读失败")
		return
	}
	successCount := 0
	for i := range updatedList {
		if updatedList[i].ChapterStatusCode == domain.BreakdownChapterStatusSuccess {
			successCount++
		}
	}
	if successCount == 0 {
		s.failRun(ctx, runDO, "全部章节拆解失败")
		return
	}
	// 进入六维汇总阶段
	if err := s.breakdownRepo.UpdateRun(ctx, runULID, map[string]any{
		"stage_code":             domain.BreakdownStageAggregate,
		"finished_chapter_count": successCount,
	}); err != nil {
		return
	}
	if err := s.runAggregate(ctx, runDO, config, updatedList); err != nil {
		s.failRun(ctx, runDO, "汇总阶段失败: "+err.Error())
		return
	}
	if err := s.breakdownRepo.UpdateRun(ctx, runULID, map[string]any{
		"run_status_code":        domain.BreakdownRunStatusSucceeded,
		"stage_code":             domain.BreakdownStageDone,
		"finished_chapter_count": successCount,
		"finished_at":            time.Now(),
	}); err != nil {
		return
	}
	s.notifyRunFinished(ctx, runDO, successCount)
}

// runChapter 拆解单章（失败最多重试 breakdownMaxAttempts 次）。
func (s *BreakdownService) runChapter(ctx context.Context, runDO *domain.BreakdownRunDO,
	config domain.BreakdownRunConfigDTO, detail *domain.BreakdownChapterDO) {
	chapter, err := s.chapterRepo.GetByULID(ctx, detail.ChapterULID)
	if err != nil || chapter == nil || strings.TrimSpace(chapter.ContentText) == "" {
		_ = s.breakdownRepo.UpdateChapter(ctx, detail.DetailULID, map[string]any{
			"chapter_status_code": domain.BreakdownChapterStatusFailed,
			"error_message":       "章节不存在或正文为空",
		})
		return
	}
	startedAt := time.Now()
	var lastErr error
	for attempt := 1; attempt <= breakdownMaxAttempts; attempt++ {
		_ = s.breakdownRepo.UpdateChapter(ctx, detail.DetailULID, map[string]any{
			"chapter_status_code": domain.BreakdownChapterStatusRunning,
			"attempt_count":       attempt,
		})
		outputText, callErr := s.deconstructChapter(ctx, runDO, config, chapter)
		if callErr == nil {
			dimensionJSON, _ := json.Marshal(map[string]any{
				"dimension":    domain.BreakdownDimensionChapter,
				"output_chars": len([]rune(outputText)),
			})
			_ = s.breakdownRepo.UpdateChapter(ctx, detail.DetailULID, map[string]any{
				"chapter_status_code": domain.BreakdownChapterStatusSuccess,
				"output_text":         pkg.TruncateText(outputText, 20000),
				"dimension_json":      string(dimensionJSON),
				"latency_ms":          time.Since(startedAt).Milliseconds(),
				"error_message":       "",
			})
			return
		}
		lastErr = callErr
	}
	_ = s.breakdownRepo.UpdateChapter(ctx, detail.DetailULID, map[string]any{
		"chapter_status_code": domain.BreakdownChapterStatusFailed,
		"error_message":       pkg.TruncateText(errTextOf(lastErr), 500),
		"latency_ms":          time.Since(startedAt).Milliseconds(),
	})
}

// deconstructChapter 调用章节拆解提示词生成该章拆解正文。
func (s *BreakdownService) deconstructChapter(ctx context.Context, runDO *domain.BreakdownRunDO,
	config domain.BreakdownRunConfigDTO, chapter *domain.ChapterDO) (string, error) {
	promptCode := "deconstruct_chapter"
	if config.IncludeOpeningFlag && chapter.ChapterOrder <= 3 {
		promptCode = "deconstruct_opening"
	}
	promptText, err := s.promptSvc.PromptTextOf(ctx, runDO.ProjectULID, promptCode)
	if err != nil {
		return "", err
	}
	rendered := ai.RenderPrompt(promptText, map[string]string{
		"chapter_content": truncateRunes(chapter.ContentText, breakdownChapterMaxRunes),
		"context":         fmt.Sprintf("第 %d 章 %s", chapter.ChapterOrder, chapter.ChapterName),
		"user_input":      "",
		"prompt_code":     promptCode,
	})
	return s.generateOnce(ctx, runDO, config, "breakdown/"+domain.BreakdownDimensionChapter, rendered)
}

// runAggregate 六维汇总：把各章拆解摘要拼接后逐维生成，并按配置沉淀创作资产。
func (s *BreakdownService) runAggregate(ctx context.Context, runDO *domain.BreakdownRunDO,
	config domain.BreakdownRunConfigDTO, chapterList []domain.BreakdownChapterDO) error {
	var builder strings.Builder
	for i := range chapterList {
		if chapterList[i].ChapterStatusCode != domain.BreakdownChapterStatusSuccess {
			continue
		}
		builder.WriteString("【第 " + intToText(int64(chapterList[i].ChapterIndex+1)) + " 章 " + chapterList[i].ChapterName + "】\n")
		builder.WriteString(truncateRunes(chapterList[i].OutputText, 2000) + "\n\n")
	}
	summaryText := truncateRunes(builder.String(), breakdownAggregateRunes)
	if strings.TrimSpace(summaryText) == "" {
		return pkg.NewBizError(domain.RespCodeBizFailed, "没有可汇总的章节拆解结果")
	}
	dimensionSet := make(map[string]bool, len(config.DimensionCodeList))
	for _, dimensionCode := range config.DimensionCodeList {
		dimensionSet[dimensionCode] = true
	}
	saveAssetFlag := config.SaveAssetFlag == nil || *config.SaveAssetFlag
	for _, dimension := range breakdownDimensionList {
		if len(dimensionSet) > 0 && !dimensionSet[dimension.DimensionCode] {
			continue
		}
		if s.stopRequested(ctx, runDO.RunULID) {
			return nil
		}
		promptText, err := s.promptSvc.PromptTextOf(ctx, runDO.ProjectULID, dimension.PromptCode)
		if err != nil {
			return err
		}
		rendered := ai.RenderPrompt(promptText, map[string]string{
			"chapter_content": summaryText,
			"context":         "拆书汇总维度：" + dimension.DimensionName,
			"user_input":      "",
			"prompt_code":     dimension.PromptCode,
		})
		contentText, err := s.generateOnce(ctx, runDO, config, "breakdown/"+dimension.DimensionCode, rendered)
		if err != nil {
			pkg.SLogger().Warnw("拆书汇总维度生成失败", "run_ulid", runDO.RunULID,
				"dimension", dimension.DimensionCode, "error", err)
			continue
		}
		assetStatusCode := domain.CraftAssetStatusActive
		if !saveAssetFlag {
			assetStatusCode = domain.CraftAssetStatusArchived
		}
		if _, err := s.saveCraftAsset(ctx, runDO, dimension.AssetTypeCode, dimension.DimensionName, contentText,
			assetStatusCode); err != nil {
			pkg.SLogger().Warnw("创作资产沉淀失败", "run_ulid", runDO.RunULID, "error", err)
		}
	}
	return nil
}

// generateOnce 单次流式生成（超时由 breakdownStepTimeout 控制）。
func (s *BreakdownService) generateOnce(ctx context.Context, runDO *domain.BreakdownRunDO,
	config domain.BreakdownRunConfigDTO, actionCode, promptText string) (string, error) {
	spec, err := s.providerSvc.ChatSpecOf(ctx, runDO.UserULID, config.ModelULID)
	if err != nil {
		return "", err
	}
	if spec.MaxTokens < 8000 {
		spec.MaxTokens = 8000
	}
	callCtx, cancel := context.WithTimeout(ctx, breakdownStepTimeout)
	defer cancel()
	startedAt := time.Now()
	stream, err := s.aiClient.Stream(callCtx, spec, []*schema.Message{
		{Role: schema.System, Content: "严格按用户给定的格式与约束输出，不写多余说明。"},
		{Role: schema.User, Content: promptText},
	})
	if err != nil {
		return "", pkg.WrapBizError(domain.RespCodeAIProviderError, "模型调用失败", err)
	}
	defer stream.Close()
	var builder strings.Builder
	var usage ai.StreamUsage
	firstChunkAt := time.Time{}
	for {
		chunk, recvErr := stream.Recv()
		if recvErr != nil {
			if strings.Contains(recvErr.Error(), "EOF") {
				break
			}
			s.aiClient.RecordStreamFailure(spec, usage.TokenUsage(), time.Since(startedAt))
			return "", pkg.WrapBizError(domain.RespCodeAIProviderError, "模型输出中断", recvErr)
		}
		if chunk == nil {
			continue
		}
		if firstChunkAt.IsZero() {
			firstChunkAt = time.Now()
		}
		usage.Add(chunk)
		builder.WriteString(chunk.Content)
	}
	latency := time.Since(startedAt)
	if !firstChunkAt.IsZero() {
		latency = time.Since(firstChunkAt)
	}
	s.aiClient.RecordStreamUsage(spec, usage.TokenUsage(), latency)
	s.recordBreakdownAudit(ctx, runDO, actionCode, spec.ChatModelName, promptText, builder.String(), time.Since(startedAt))
	return strings.TrimSpace(builder.String()), nil
}

// saveCraftAsset 把汇总产物沉淀为创作资产（跨项目复用）。
func (s *BreakdownService) saveCraftAsset(ctx context.Context, runDO *domain.BreakdownRunDO,
	assetTypeCode, titleText, contentText, assetStatusCode string) (string, error) {
	project, _ := s.projectRepo.GetByULID(ctx, runDO.ProjectULID)
	projectName := ""
	if project != nil {
		projectName = project.ProjectName
	}
	assetDO := &domain.CraftAssetDO{
		AssetULID:         pkg.NewULID(domain.IDPrefixCraftAsset),
		AssetTypeCode:     assetTypeCode,
		AssetTitle:        pkg.TruncateText(titleText+" · "+projectName, breakdownAssetTitleRunes),
		ContentText:       contentText,
		SourceProjectULID: runDO.ProjectULID,
		SourceProjectName: projectName,
		SourceRunULID:     runDO.RunULID,
		AssetStatusCode:   assetStatusCode,
	}
	if err := s.breakdownRepo.CreateAsset(ctx, assetDO); err != nil {
		return "", err
	}
	return assetDO.AssetULID, nil
}

// stopRequested 判断是否收到暂停或取消请求。
func (s *BreakdownService) stopRequested(ctx context.Context, runULID string) bool {
	runDO, err := s.breakdownRepo.GetRun(ctx, runULID)
	if err != nil || runDO == nil {
		return true
	}
	return runDO.CancelRequestedFlag || runDO.PauseRequestedFlag
}

// failRun 标记运行失败并发出站内通知。
func (s *BreakdownService) failRun(ctx context.Context, runDO *domain.BreakdownRunDO, message string) {
	message = pkg.TruncateText(message, 500)
	_ = s.breakdownRepo.UpdateRun(ctx, runDO.RunULID, map[string]any{
		"run_status_code": domain.BreakdownRunStatusFailed,
		"error_message":   message,
		"finished_at":     time.Now(),
	})
	if s.notifySvc != nil {
		_ = s.notifySvc.Notify(ctx, domain.NotificationCreateDTO{
			UserULID:              runDO.UserULID,
			NotificationTypeCode:  domain.NotificationTypeTask,
			NotificationTitleText: "拆书运行失败",
			NotificationBodyText:  message,
			RefTypeCode:           "breakdown_run",
			RefULID:               runDO.RunULID,
		})
	}
}

// notifyRunFinished 标记运行完成并通知用户。
func (s *BreakdownService) notifyRunFinished(ctx context.Context, runDO *domain.BreakdownRunDO, successCount int) {
	if s.notifySvc != nil {
		_ = s.notifySvc.Notify(ctx, domain.NotificationCreateDTO{
			UserULID:              runDO.UserULID,
			NotificationTypeCode:  domain.NotificationTypeTask,
			NotificationTitleText: "拆书运行已完成",
			NotificationBodyText:  fmt.Sprintf("已拆解 %d 章并生成六维汇总与创作资产。", successCount),
			RefTypeCode:           "breakdown_run",
			RefULID:               runDO.RunULID,
		})
	}
}
