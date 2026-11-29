// 工作流链路回归：模板形状 → 运行参数 → 状态机与章节范围 → 就绪度体检 → 上下文收敛与
// 前情摘要挑选 → 起草提示词契约 → 审核门禁收口。
// 这些环节决定「点一下就能跑」是否成立：参数越界会让模型跑飞，章节范围选错会覆盖作者已写正文，
// 上下文装错会让模型答非所问，门禁收口错会留下僵尸步骤让运行看起来卡死。

package service

import (
	"context"
	"strings"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/2132691342/NovelWorkbench/backend/internal/ai"
	"github.com/2132691342/NovelWorkbench/backend/internal/domain"
	"github.com/2132691342/NovelWorkbench/backend/internal/repo"
)

// draftOutputPromptCodeSet 输出会被直接写入章节正文的提示词编码。
var draftOutputPromptCodeSet = map[string]bool{
	"chapter":  true,
	"continue": true,
	"polish":   true,
	"deai":     true,
}

// TestWorkflowRunChain 覆盖一次运行从模板定义到可执行、可判就绪的完整链路。
func TestWorkflowRunChain(t *testing.T) {
	// 环节1：模板形状。编码唯一、有步骤，出稿必须排在入库之前，AI 步骤必须引用提示词。
	codeSet := map[string]bool{}
	for _, seed := range workflowTemplateSeedList {
		if seed.TemplateCode == "" || seed.TemplateName == "" || seed.DescriptionText == "" || len(seed.StepList) == 0 {
			t.Fatalf("模板缺少必填字段或步骤：%+v", seed)
		}
		if codeSet[seed.TemplateCode] {
			t.Fatalf("模板编码重复：%s", seed.TemplateCode)
		}
		codeSet[seed.TemplateCode] = true
		firstDraft, lastApply := -1, -1
		for i, step := range seed.StepList {
			if step.StepName == "" || step.StepTypeCode == "" {
				t.Fatalf("模板 %s 的步骤缺少名称或类型：%+v", seed.TemplateCode, step)
			}
			switch step.StepTypeCode {
			case domain.WorkflowStepTypeDraft:
				if firstDraft < 0 {
					firstDraft = i
				}
			case domain.WorkflowStepTypeApply:
				lastApply = i
			}
			if (step.StepTypeCode == domain.WorkflowStepTypeDraft ||
				step.StepTypeCode == domain.WorkflowStepTypeReview ||
				step.StepTypeCode == domain.WorkflowStepTypeSummary) && step.PromptCode == "" {
				t.Fatalf("模板 %s 的 AI 步骤 %s 缺少提示词编码", seed.TemplateCode, step.StepName)
			}
		}
		if firstDraft < 0 || lastApply < 0 || lastApply < firstDraft {
			t.Fatalf("模板 %s 步骤顺序不合法：出稿 %d，入库 %d", seed.TemplateCode, firstDraft, lastApply)
		}
		// 步骤以 JSON 落库，往返丢字段会让运行期拿到残缺步骤。
		if roundTrip := unmarshalWorkflowSteps(marshalWorkflowSteps(seed.StepList)); len(roundTrip) != len(seed.StepList) {
			t.Fatalf("模板 %s 步骤序列化往返丢失：%d → %d", seed.TemplateCode, len(seed.StepList), len(roundTrip))
		}
	}

	// 环节2：参数。默认值必须补齐到可跑状态；越界拒绝；显式关闭审核门禁不能被默认值覆盖。
	defaults := domain.WorkflowRunParamsDTO{}
	if err := normalizeWorkflowParams(&defaults); err != nil {
		t.Fatalf("默认参数应通过校验：%v", err)
	}
	if defaults.TargetWordCount != workflowDefaultTargetWords || defaults.GateScore != workflowDefaultGateScore ||
		defaults.ReviewGateFlag == nil || !*defaults.ReviewGateFlag {
		t.Fatalf("默认参数未补齐：%+v", defaults)
	}
	for _, bad := range []domain.WorkflowRunParamsDTO{
		{TargetWordCount: 10}, {TargetWordCount: 999999}, {GateScore: 10}, {GateScore: 200}, {NewChapterCount: 999},
	} {
		if err := normalizeWorkflowParams(&bad); err == nil {
			t.Fatalf("越界参数应被拒绝：%+v", bad)
		}
	}
	disabledFlag := false
	disabledParams := domain.WorkflowRunParamsDTO{ReviewGateFlag: &disabledFlag}
	if err := normalizeWorkflowParams(&disabledParams); err != nil {
		t.Fatalf("合法参数应通过：%v", err)
	}
	if disabledParams.ReviewGateFlag == nil || *disabledParams.ReviewGateFlag {
		t.Fatal("显式关闭的审核门禁被默认值覆盖")
	}

	// 环节3：状态机与章节游标。只有执行中与待审核是活跃运行；游标越界不得 panic。
	if !isWorkflowRunActive(domain.WorkflowRunStatusRunning) || !isWorkflowRunActive(domain.WorkflowRunStatusWaitingReview) {
		t.Fatal("执行中与待审核都应视为活跃运行")
	}
	if isWorkflowRunActive(domain.WorkflowRunStatusSucceeded) || isWorkflowRunActive(domain.WorkflowRunStatusFailed) {
		t.Fatal("已结束的运行不应视为活跃")
	}
	run := &domain.WorkflowRunDO{ChapterULIDListJSON: `["CHP_1","CHP_2"]`}
	if got := currentChapterULIDOfRun(run); got != "CHP_1" {
		t.Fatalf("首页应指向第一章，实际 %q", got)
	}
	run.CurrentIndex = 1
	if got := currentChapterULIDOfRun(run); got != "CHP_2" {
		t.Fatalf("第二页应指向第二章，实际 %q", got)
	}
	run.CurrentIndex = 2
	if got := currentChapterULIDOfRun(run); got != "" {
		t.Fatalf("越界下标应返回空章节，实际 %q", got)
	}
	if got := currentChapterULIDOfRun(&domain.WorkflowRunDO{}); got != "" {
		t.Fatalf("空章节列表应返回空串，实际 %q", got)
	}

	// 环节4：模板用途决定目标章节范围。规则错了会「静默做错事」：空跑一遍或覆盖已写正文。
	if !templateNeedsWrittenChapter(domain.WorkflowTemplateChapterPolish) ||
		!templateNeedsWrittenChapter(domain.WorkflowTemplateChapterDeai) ||
		templateNeedsWrittenChapter(domain.WorkflowTemplateChapterDraft) ||
		templateNeedsWrittenChapter("unknown_template") {
		t.Fatal("模板与目标章节范围的对应关系错误")
	}

	// 环节5：就绪度。评分向下取整；数量类未达标带补齐建议，文本类空白视为未就绪且不阻塞；
	// 提示词缺口文案必须点名具体编码（编码比数量更能指导补齐）。
	if readinessScoreOf(0, 0) != 0 || readinessScoreOf(9, 9) != 100 || readinessScoreOf(4, 9) != 44 {
		t.Fatal("就绪度评分口径错误")
	}
	notReady := readinessCountItem(readinessItemCharacter, "角色卡", 2, readinessCharacterMin, true,
		"先补角色卡", "/material/P1?tab=character")
	if notReady.ReadyFlag || !notReady.BlockingFlag || notReady.HintText != "先补角色卡" ||
		notReady.CurrentValue != "2 条" || notReady.TargetValue != "≥3 条" {
		t.Fatalf("数量类未就绪项错误：%+v", notReady)
	}
	if ready := readinessCountItem(readinessItemCharacter, "角色卡", readinessCharacterMin, readinessCharacterMin,
		true, "先补角色卡", "/material/P1"); !ready.ReadyFlag || ready.HintText != "已就绪" {
		t.Fatalf("达标后应收口：%+v", ready)
	}
	if blank := readinessTextItem(readinessItemProjectStyle, "文风设定", "   ", "补一句文风", "/dashboard"); blank.ReadyFlag || blank.BlockingFlag {
		t.Fatalf("空白文风应为未就绪且不阻塞：%+v", blank)
	}
	hintText := readinessPromptHint(false)
	for _, promptCode := range readinessPromptCodeList {
		if !strings.Contains(hintText, promptCode) {
			t.Fatalf("提示文案应点名编码 %s，实际 %q", promptCode, hintText)
		}
	}
}

// TestWorkflowContextChain 覆盖上下文装配与审核门禁收口这两段最容易静默出错的环节。
func TestWorkflowContextChain(t *testing.T) {
	// 环节1：总量收敛。未超原样返回、恰好等于上限不省略、超出保留首尾并标注省略字数。
	shortText := "【本章】第 1 章 开端"
	if got := condenseContextText("  " + shortText + "\n"); got != shortText {
		t.Fatalf("短上下文应原样返回，实际：%q", got)
	}
	exactText := strings.Repeat("字", workflowContextTotalMaxRunes)
	if got := condenseContextText(exactText); got != exactText {
		t.Fatalf("等于上限时不应省略，实际长度：%d", len([]rune(got)))
	}
	longText := strings.Repeat("甲", workflowContextTotalMaxRunes-100) +
		strings.Repeat("乙", 400) + strings.Repeat("丙", workflowContextTotalMaxRunes-100)
	got := condenseContextText(longText)
	if !strings.Contains(got, "上下文过长") || !strings.HasPrefix(got, "甲") || !strings.HasSuffix(got, "丙") ||
		len([]rune(got)) > workflowContextTotalMaxRunes+60 {
		t.Fatalf("超长上下文应收敛为首尾加标注，实际长度 %d", len([]rune(got)))
	}

	// 环节2：前情摘要挑选。紧邻本章之前的章优先、按章序距离排，重做旧章摘要不插队。
	summaryOf := func(chapterULID, text string) domain.ChapterSummaryDO {
		return domain.ChapterSummaryDO{ChapterULID: chapterULID, SummaryText: text}
	}
	orderMap := map[string]int{"CHP_1": 1, "CHP_2": 2, "CHP_39": 39, "CHP_40": 40, "CHP_41": 41}
	summaries := []domain.ChapterSummaryDO{
		summaryOf("CHP_2", "第2章"), summaryOf("CHP_39", "第39章"), summaryOf("CHP_41", "第41章"),
		summaryOf("CHP_40", "本章"), summaryOf("CHP_1", "第1章"),
	}
	picked := pickNeighborSummaries(summaries, "CHP_40", orderMap, 2)
	if len(picked) != 2 || picked[0].ChapterULID != "CHP_39" || picked[1].ChapterULID != "CHP_2" {
		t.Fatalf("应取紧邻之前的第 39、2 章（跳过本章），实际 %+v", picked)
	}
	if picked = pickNeighborSummaries(summaries, "CHP_40", map[string]int{}, 3); len(picked) != 3 || picked[0].ChapterULID != "CHP_2" {
		t.Fatalf("章序未知应按输入顺序近者优先，实际 %+v", picked)
	}

	// 环节3：起草提示词契约。起草类输出会被原样写进章节，提示词正文不得要求输出过程文字。
	if !strings.Contains(workflowBodyOnlySystemPrompt, "只输出") || !strings.Contains(workflowBodyOnlySystemPrompt, "不要输出") {
		t.Fatalf("起草类系统提示词约束不足：%s", workflowBodyOnlySystemPrompt)
	}
	for _, domainItem := range ai.BuiltinDomains() {
		for _, command := range domainItem.CommandList {
			if !draftOutputPromptCodeSet[command.PromptCode] {
				continue
			}
			for _, forbidden := range []string{"先列", "再输出改写", "输出格式：", "1. 先"} {
				if strings.Contains(command.PromptText, forbidden) {
					t.Fatalf("提示词 %s 要求输出过程文字（%q），其输出会被当作正文入库", command.PromptCode, forbidden)
				}
			}
		}
	}

	// 环节4：门禁收口。命中进入门禁时写的那一行就原地更新，缺失才回退插入；
	// 多插一行会永久残留 running 僵尸步骤，前端看起来像卡住。
	if gateStepCloseAction(nil) != gateStepActionInsert ||
		gateStepCloseAction(&domain.WorkflowStepDO{
			StepULID: "WFS_TEST", StepTypeCode: domain.WorkflowStepTypeHumanReview,
			StepStatusCode: domain.WorkflowStepStatusRunning,
		}) != gateStepActionUpdate {
		t.Fatal("门禁收口分支选择错误")
	}
	capture := &sqlCapture{}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: "host=127.0.0.1 port=1 user=x dbname=x"}), &gorm.Config{
		DryRun: true, SkipDefaultTransaction: true, DisableAutomaticPing: true,
		Logger: logger.New(capture, logger.Config{LogLevel: logger.Info}),
	})
	if err != nil {
		t.Fatalf("打开 DryRun 数据库失败：%v", err)
	}
	workflowRepo := repo.NewWorkflowRepo(db)
	if _, err := workflowRepo.FindRunningGateStep(context.Background(), "WFR_TEST", "CH_TEST", 4); err != nil {
		t.Fatalf("门禁定位查询不应报错：%v", err)
	}
	sqlText := capture.joined()
	for _, expected := range []string{"run_ulid", "chapter_ulid", "step_index", "human_review", "running"} {
		if !strings.Contains(sqlText, expected) {
			t.Fatalf("门禁定位 SQL 缺少条件 %q：\n%s", expected, sqlText)
		}
	}
	if strings.Contains(sqlText, "INSERT") {
		t.Fatalf("门禁定位不应产生 INSERT：\n%s", sqlText)
	}
	// 历史数据缺门禁行时回退插入终态，不报错。
	fallbackCapture := &sqlCapture{}
	fallbackDB, err := gorm.Open(postgres.New(postgres.Config{DSN: "host=127.0.0.1 port=1 user=x dbname=x"}), &gorm.Config{
		DryRun: true, SkipDefaultTransaction: true, DisableAutomaticPing: true,
		Logger: logger.New(fallbackCapture, logger.Config{LogLevel: logger.Info}),
	})
	if err != nil {
		t.Fatalf("打开 DryRun 数据库失败：%v", err)
	}
	fallbackSvc := NewWorkflowService(repo.NewWorkflowRepo(fallbackDB), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	if err := fallbackSvc.closeGateStep(context.Background(), &domain.WorkflowRunDO{
		RunULID: "WFR_TEST", ChapterULIDListJSON: `["CH_TEST"]`, CurrentIndex: 0, CurrentStepIndex: 4,
	}, 4, domain.WorkflowStepTypeHumanReview, "人工审核", domain.WorkflowStepStatusSuccess, "审核通过"); err != nil {
		t.Fatalf("回退插入不应报错：%v", err)
	}
	if !strings.Contains(fallbackCapture.joined(), "INSERT") {
		t.Fatalf("找不到门禁行时应回退插入：\n%s", fallbackCapture.joined())
	}
}
