// 本文件实现拆书流水线业务：创建运行、逐章拆解、六维汇总、断点续跑与创作资产沉淀。
// 拆书结果可沉淀为创作资产（文风画像 / 结构模板 / 人物模板 / 技巧清单等），跨项目复用。

package service

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/2132691342/NovelWorkbench/backend/internal/ai"
	"github.com/2132691342/NovelWorkbench/backend/internal/domain"
	"github.com/2132691342/NovelWorkbench/backend/internal/pkg"
	"github.com/2132691342/NovelWorkbench/backend/internal/repo"
)

// 拆书运行规模约束。
const (
	breakdownStepTimeout        = 10 * time.Minute // 单步模型调用超时
	breakdownChapterMaxRunes    = 8000             // 单章进入提示词的正文上限
	breakdownAggregateRunes     = 24000            // 汇总阶段进入提示词的章节摘要总上限
	breakdownChapterConcurrency = 2                // 逐章并发上限
	breakdownMaxAttempts        = 2                // 单章失败重试次数
	breakdownAssetTitleRunes    = 100              // 资产标题截断
)

// 汇总维度与提示词编码/资产类型的对应关系（六维全量清单）。
var breakdownDimensionList = []struct {
	DimensionCode string // 维度编码
	DimensionName string // 维度名称
	PromptCode    string // 汇总提示词编码
	AssetTypeCode string // 沉淀资产类型
}{
	{domain.BreakdownDimensionCharacter, "人物档案", "breakdown_character", domain.CraftAssetTypeCharacter},
	{domain.BreakdownDimensionStructure, "结构节拍", "breakdown_structure", domain.CraftAssetTypeStructure},
	{domain.BreakdownDimensionStyle, "文风画像", "breakdown_style", domain.CraftAssetTypeStyle},
	{domain.BreakdownDimensionCraft, "创作技巧", "breakdown_craft", domain.CraftAssetTypeCraft},
	{domain.BreakdownDimensionWorldview, "世界观分析", "breakdown_worldview", domain.CraftAssetTypeWorldview},
	{domain.BreakdownDimensionOverall, "全貌评估", "breakdown_overall", domain.CraftAssetTypeOverall},
}

// BreakdownService 拆书流水线业务：运行调度、逐章拆解、汇总与资产沉淀。
type BreakdownService struct {
	breakdownRepo *repo.BreakdownRepo
	projectRepo   *repo.ProjectRepo
	chapterRepo   *repo.ChapterRepo
	promptSvc     *PromptService
	providerSvc   *ModelProviderService
	aiClient      *ai.Client
	notifySvc     *NotificationService
	auditRecorder pkg.AuditRecorder
	mu            sync.Mutex
	activeSet     map[string]bool // 正在执行的运行 ULID
}

// NewBreakdownService 构造拆书服务。
func NewBreakdownService(breakdownRepo *repo.BreakdownRepo, projectRepo *repo.ProjectRepo,
	chapterRepo *repo.ChapterRepo, promptSvc *PromptService, providerSvc *ModelProviderService,
	aiClient *ai.Client, notifySvc *NotificationService) *BreakdownService {
	return &BreakdownService{
		breakdownRepo: breakdownRepo, projectRepo: projectRepo, chapterRepo: chapterRepo,
		promptSvc: promptSvc, providerSvc: providerSvc, aiClient: aiClient, notifySvc: notifySvc,
		activeSet: make(map[string]bool, 4),
	}
}

// SetAuditRecorder 注入审计写入器（拆书步骤留痕）。
func (s *BreakdownService) SetAuditRecorder(recorder pkg.AuditRecorder) {
	s.auditRecorder = recorder
}

// CreateRun 创建拆书运行：解析目标章节 → 落库运行与章节明细 → 按需启动执行。
func (s *BreakdownService) CreateRun(ctx context.Context, userULID string, req *domain.BreakdownRunCreateREQ) (domain.BreakdownRunVO, error) {
	project, err := mustOwnProject(ctx, s.projectRepo, userULID, req.ProjectULID)
	if err != nil {
		return domain.BreakdownRunVO{}, err
	}
	chapterList, err := s.resolveChapterList(ctx, project.ProjectULID, &req.BreakdownRunConfigDTO)
	if err != nil {
		return domain.BreakdownRunVO{}, err
	}
	if len(chapterList) == 0 {
		return domain.BreakdownRunVO{}, pkg.NewBizError(domain.RespCodeInvalidParam, "没有可拆解的章节，请先写正文或指定章节")
	}
	if req.BreakdownRunConfigDTO.MaxChapterCount > 0 && len(chapterList) > req.BreakdownRunConfigDTO.MaxChapterCount {
		chapterList = chapterList[:req.BreakdownRunConfigDTO.MaxChapterCount]
	}
	chapterULIDList := make([]string, 0, len(chapterList))
	for i := range chapterList {
		chapterULIDList = append(chapterULIDList, chapterList[i].ChapterULID)
	}
	config := req.BreakdownRunConfigDTO
	config.ChapterULIDList = chapterULIDList
	configJSON, err := json.Marshal(config)
	if err != nil {
		return domain.BreakdownRunVO{}, pkg.WrapBizError(domain.RespCodeInternalError, "拆书配置序列化失败", err)
	}
	runDO := &domain.BreakdownRunDO{
		RunULID:           pkg.NewULID(domain.IDPrefixBreakdownRun),
		ProjectULID:       project.ProjectULID,
		UserULID:          userULID,
		RunStatusCode:     domain.BreakdownRunStatusQueued,
		StageCode:         domain.BreakdownStageChapter,
		ConfigJSON:        string(configJSON),
		TotalChapterCount: len(chapterULIDList),
		TraceID:           firstNonEmpty(pkg.RequestIDFromContext(ctx), pkg.NewULID(domain.IDPrefixTrace)),
	}
	if err := s.breakdownRepo.CreateRun(ctx, runDO); err != nil {
		return domain.BreakdownRunVO{}, err
	}
	for i := range chapterList {
		detailDO := &domain.BreakdownChapterDO{
			DetailULID:        pkg.NewULID(domain.IDPrefixBreakdownChapter),
			RunULID:           runDO.RunULID,
			ProjectULID:       project.ProjectULID,
			ChapterULID:       chapterList[i].ChapterULID,
			ChapterIndex:      i,
			ChapterName:       chapterList[i].ChapterName,
			ChapterStatusCode: domain.BreakdownChapterStatusPending,
		}
		if err := s.breakdownRepo.CreateChapter(ctx, detailDO); err != nil {
			return domain.BreakdownRunVO{}, err
		}
	}
	vo := toBreakdownRunVO(runDO, project.ProjectName)
	if req.AutoStartFlag {
		s.startRun(runDO.RunULID)
	}
	return vo, nil
}

// resolveChapterList 解析目标章节：指定清单优先，否则全书按章序。
func (s *BreakdownService) resolveChapterList(ctx context.Context, projectULID string,
	config *domain.BreakdownRunConfigDTO) ([]domain.ChapterDO, error) {
	allChapters, err := s.chapterRepo.ListByProject(ctx, projectULID)
	if err != nil {
		return nil, err
	}
	if len(config.ChapterULIDList) == 0 {
		return allChapters, nil
	}
	byULID := make(map[string]domain.ChapterDO, len(allChapters))
	for i := range allChapters {
		byULID[allChapters[i].ChapterULID] = allChapters[i]
	}
	result := make([]domain.ChapterDO, 0, len(config.ChapterULIDList))
	for _, chapterULID := range config.ChapterULIDList {
		chapter, ok := byULID[chapterULID]
		if !ok {
			return nil, pkg.NewBizError(domain.RespCodeInvalidParam, "章节不属于该项目: "+chapterULID)
		}
		result = append(result, chapter)
	}
	return result, nil
}

// startRun 启动运行（已在进行中则忽略）。
func (s *BreakdownService) startRun(runULID string) {
	s.mu.Lock()
	if s.activeSet[runULID] {
		s.mu.Unlock()
		return
	}
	s.activeSet[runULID] = true
	s.mu.Unlock()
	go func() {
		defer func() {
			s.mu.Lock()
			delete(s.activeSet, runULID)
			s.mu.Unlock()
		}()
		s.executeRun(runULID)
	}()
}

// RecoverInterrupted 启动时恢复中断的拆书运行（running 退回 queued 并重新调度）。
func (s *BreakdownService) RecoverInterrupted(ctx context.Context) {
	dos, err := s.breakdownRepo.ListRunsByStatus(ctx, []string{domain.BreakdownRunStatusRunning})
	if err != nil {
		pkg.SLogger().Warnw("拆书中断恢复查询失败", "error", err)
		return
	}
	for i := range dos {
		if err := s.breakdownRepo.UpdateRun(ctx, dos[i].RunULID, map[string]any{
			"run_status_code": domain.BreakdownRunStatusQueued,
		}); err != nil {
			pkg.SLogger().Warnw("拆书中断恢复更新失败", "run_ulid", dos[i].RunULID, "error", err)
			continue
		}
		s.startRun(dos[i].RunULID)
	}
}

// ListRuns 分页查询拆书运行。
func (s *BreakdownService) ListRuns(ctx context.Context, userULID string, req *domain.BreakdownRunListREQ) (domain.PageDTO[domain.BreakdownRunVO], error) {
	req.Normalize()
	dos, total, err := s.breakdownRepo.ListRuns(ctx, req)
	if err != nil {
		return domain.PageDTO[domain.BreakdownRunVO]{}, err
	}
	vos := make([]domain.BreakdownRunVO, 0, len(dos))
	for i := range dos {
		projectName := ""
		if project, _ := s.projectRepo.GetByULID(ctx, dos[i].ProjectULID); project != nil {
			projectName = project.ProjectName
		}
		vos = append(vos, toBreakdownRunVO(&dos[i], projectName))
	}
	return domain.NewPageDTO(total, req.PageREQ, vos), nil
}

// Detail 查询拆书运行详情（含章节明细、汇总产物与热力图）。
func (s *BreakdownService) Detail(ctx context.Context, userULID, runULID string) (domain.BreakdownRunDetailVO, error) {
	runDO, err := s.breakdownRepo.GetRun(ctx, runULID)
	if err != nil {
		return domain.BreakdownRunDetailVO{}, err
	}
	if runDO == nil {
		return domain.BreakdownRunDetailVO{}, pkg.NewBizError(domain.RespCodeNotFound, "拆书运行不存在")
	}
	if _, err := mustOwnProject(ctx, s.projectRepo, userULID, runDO.ProjectULID); err != nil {
		return domain.BreakdownRunDetailVO{}, err
	}
	projectName := ""
	if project, _ := s.projectRepo.GetByULID(ctx, runDO.ProjectULID); project != nil {
		projectName = project.ProjectName
	}
	chapterList, err := s.breakdownRepo.ListChaptersByRun(ctx, runULID)
	if err != nil {
		return domain.BreakdownRunDetailVO{}, err
	}
	chapterVOs := make([]domain.BreakdownChapterVO, 0, len(chapterList))
	heatmap := make([]int, 0, len(chapterList))
	for i := range chapterList {
		chapterVOs = append(chapterVOs, domain.BreakdownChapterVO{
			DetailULID:        chapterList[i].DetailULID,
			RunULID:           chapterList[i].RunULID,
			ChapterULID:       chapterList[i].ChapterULID,
			ChapterIndex:      chapterList[i].ChapterIndex,
			ChapterName:       chapterList[i].ChapterName,
			ChapterStatusCode: chapterList[i].ChapterStatusCode,
			OutputText:        chapterList[i].OutputText,
			ErrorMessage:      chapterList[i].ErrorMessage,
			AttemptCount:      chapterList[i].AttemptCount,
			LatencyMs:         chapterList[i].LatencyMs,
		})
		heatmap = append(heatmap, len([]rune(chapterList[i].OutputText)))
	}
	assetList, _ := s.breakdownRepo.ListAssetsByRun(ctx, runULID)
	aggregateList := make([]domain.BreakdownAggregateVO, 0, len(assetList))
	for i := range assetList {
		aggregateList = append(aggregateList, domain.BreakdownAggregateVO{
			DimensionCode: dimensionCodeOfAssetType(assetList[i].AssetTypeCode),
			DimensionName: dimensionNameOfAssetType(assetList[i].AssetTypeCode),
			ContentText:   assetList[i].ContentText,
			AssetULID:     assetList[i].AssetULID,
		})
	}
	return domain.BreakdownRunDetailVO{
		BreakdownRunVO:   toBreakdownRunVO(runDO, projectName),
		ChapterList:      chapterVOs,
		AggregateList:    aggregateList,
		HeatmapValueList: heatmap,
	}, nil
}

// Pause 请求暂停拆书运行。
func (s *BreakdownService) Pause(ctx context.Context, userULID, runULID string) (domain.BreakdownRunVO, error) {
	runDO, err := s.mustOwnRun(ctx, userULID, runULID)
	if err != nil {
		return domain.BreakdownRunVO{}, err
	}
	if !isBreakdownRunActive(runDO.RunStatusCode) {
		return domain.BreakdownRunVO{}, pkg.NewBizError(domain.RespCodeBizFailed, "当前状态不允许暂停")
	}
	_ = s.breakdownRepo.UpdateRun(ctx, runULID, map[string]any{"pause_requested_flag": true})
	return toBreakdownRunVO(runDO, ""), nil
}

// Resume 继续暂停的拆书运行。
func (s *BreakdownService) Resume(ctx context.Context, userULID, runULID string) (domain.BreakdownRunVO, error) {
	runDO, err := s.mustOwnRun(ctx, userULID, runULID)
	if err != nil {
		return domain.BreakdownRunVO{}, err
	}
	if runDO.RunStatusCode != domain.BreakdownRunStatusPaused {
		return domain.BreakdownRunVO{}, pkg.NewBizError(domain.RespCodeBizFailed, "只有暂停中的运行可以继续")
	}
	_ = s.breakdownRepo.UpdateRun(ctx, runULID, map[string]any{
		"run_status_code":       domain.BreakdownRunStatusQueued,
		"pause_requested_flag":  false,
		"cancel_requested_flag": false,
	})
	s.startRun(runULID)
	return toBreakdownRunVO(runDO, ""), nil
}

// Cancel 取消拆书运行。
func (s *BreakdownService) Cancel(ctx context.Context, userULID, runULID string) (domain.BreakdownRunVO, error) {
	runDO, err := s.mustOwnRun(ctx, userULID, runULID)
	if err != nil {
		return domain.BreakdownRunVO{}, err
	}
	if !isBreakdownRunActive(runDO.RunStatusCode) {
		return domain.BreakdownRunVO{}, pkg.NewBizError(domain.RespCodeBizFailed, "当前状态不允许取消")
	}
	_ = s.breakdownRepo.UpdateRun(ctx, runULID, map[string]any{
		"run_status_code":       domain.BreakdownRunStatusCanceled,
		"cancel_requested_flag": true,
		"finished_at":           time.Now(),
	})
	return toBreakdownRunVO(runDO, ""), nil
}

// Retry 重试失败的拆书运行（未成功章节重置为 pending 后重新入队）。
func (s *BreakdownService) Retry(ctx context.Context, userULID, runULID string) (domain.BreakdownRunVO, error) {
	runDO, err := s.mustOwnRun(ctx, userULID, runULID)
	if err != nil {
		return domain.BreakdownRunVO{}, err
	}
	if runDO.RunStatusCode != domain.BreakdownRunStatusFailed {
		return domain.BreakdownRunVO{}, pkg.NewBizError(domain.RespCodeBizFailed, "只有失败的运行可以重试")
	}
	chapterList, err := s.breakdownRepo.ListChaptersByRun(ctx, runULID)
	if err != nil {
		return domain.BreakdownRunVO{}, err
	}
	for i := range chapterList {
		if chapterList[i].ChapterStatusCode == domain.BreakdownChapterStatusFailed {
			_ = s.breakdownRepo.UpdateChapter(ctx, chapterList[i].DetailULID, map[string]any{
				"chapter_status_code": domain.BreakdownChapterStatusPending,
				"error_message":       "",
			})
		}
	}
	_ = s.breakdownRepo.UpdateRun(ctx, runULID, map[string]any{
		"run_status_code":       domain.BreakdownRunStatusQueued,
		"stage_code":            domain.BreakdownStageChapter,
		"error_message":         "",
		"pause_requested_flag":  false,
		"cancel_requested_flag": false,
	})
	s.startRun(runULID)
	return toBreakdownRunVO(runDO, ""), nil
}

// mustOwnRun 校验运行存在且属于当前用户的项目。
func (s *BreakdownService) mustOwnRun(ctx context.Context, userULID, runULID string) (*domain.BreakdownRunDO, error) {
	runDO, err := s.breakdownRepo.GetRun(ctx, runULID)
	if err != nil {
		return nil, err
	}
	if runDO == nil {
		return nil, pkg.NewBizError(domain.RespCodeNotFound, "拆书运行不存在")
	}
	if _, err := mustOwnProject(ctx, s.projectRepo, userULID, runDO.ProjectULID); err != nil {
		return nil, err
	}
	return runDO, nil
}

// recordBreakdownAudit 记录拆书 AI 调用审计（挂在运行的链路下）。
func (s *BreakdownService) recordBreakdownAudit(ctx context.Context, runDO *domain.BreakdownRunDO,
	actionCode, modelName, promptText, replyText string, latency time.Duration) {
	recordAICall(ctx, s.auditRecorder, aiCallMeta{
		ActionCode:     actionCode,
		ActionName:     pkg.AuditActionLabel(actionCode),
		ParentSpanCode: "breakdown/run/create",
		TraceID:        runDO.TraceID,
		TargetType:     "breakdown_run",
		TargetULID:     runDO.RunULID,
		ModelName:      modelName,
		PromptChars:    len([]rune(promptText)),
	}, latency, estimateTokenCount(len([]rune(promptText)), len([]rune(replyText))), nil)
}
