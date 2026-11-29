// 可观测性链路回归：审计链路摘要汇总 → 步骤级别映射 → 模型用量缓冲累加。
// 三件事共同支撑「出问题时能定位到哪一步」：链路级别算错会让排障走向错误方向，
// 步骤级别误判会让每次健康运行都挂着橙色告警，用量记成两条会让统计出现伪数据。

package service

import (
	"context"
	"testing"
	"time"

	"github.com/2132691342/NovelWorkbench/backend/internal/ai"
	"github.com/2132691342/NovelWorkbench/backend/internal/domain"
	"github.com/2132691342/NovelWorkbench/backend/internal/repo"
)

// auditSpan 构造一条审计 span。
func auditSpan(actionCode string, spanTypeCode, logLevelCode, parentSpanCode string, latencyMs int64) domain.AuditLogDO {
	return domain.AuditLogDO{
		AuditULID: "AUD_" + actionCode, ActionCode: actionCode, SpanTypeCode: spanTypeCode,
		LogLevelCode: logLevelCode, ParentSpanCode: parentSpanCode, LatencyMs: latencyMs, HTTPStatus: 200,
		BaseDO: domain.BaseDO{CreatedAt: time.UnixMilli(1795796396962)},
	}
}

// TestObservabilityChain 覆盖链路摘要、步骤级别映射与用量累加。
func TestObservabilityChain(t *testing.T) {
	// 环节1：链路摘要。级别取最严重 span，根 span 提供状态，耗时取根耗时与首末跨度较大者，
	// 最慢一步可定位。入口请求秒回而真实耗时在后台 span 时，只有时间跨度为真。
	spanList := []domain.AuditLogDO{
		auditSpan("workflow/run/create", domain.AuditSpanTypeHTTP, domain.AuditLevelInfo, "", 12),
		auditSpan("workflow/step/draft", domain.AuditSpanTypeWorkflow, domain.AuditLevelInfo, "workflow/run/create", 900),
		auditSpan("ai/workflow/draft", domain.AuditSpanTypeAICall, domain.AuditLevelWarn, "workflow/run/create", 880),
		auditSpan("workflow/step/apply", domain.AuditSpanTypeWorkflow, domain.AuditLevelError, "workflow/run/create", 5),
	}
	vo := toAuditTraceSummaryVO("TRC_TEST", spanList, repo.AuditTraceAgg{
		SpanCount: 4, ErrorCount: 1, AICallCount: 1, TokenCount: 1200,
		StartTs: 1795796396962, EndTs: 1795796397974,
	})
	if vo.LogLevelCode != domain.AuditLevelError || vo.RootActionCode != "workflow/run/create" {
		t.Fatalf("级别或根动作错误：%+v", vo)
	}
	if vo.TotalLatencyMs != 1012 || vo.SlowestSpanMs != 900 || vo.SlowestActionName == "" {
		t.Fatalf("耗时或最慢 span 错误：%+v", vo)
	}
	if vo.AICallCount != 1 || vo.TokenCount != 1200 || vo.SpanCount != 4 {
		t.Fatalf("聚合指标透传错误：%+v", vo)
	}
	// 历史行可能缺根 span，此时用时间区间兜底。
	if fallback := toAuditTraceSummaryVO("TRC_TEST", []domain.AuditLogDO{
		auditSpan("workflow/step/check", domain.AuditSpanTypeWorkflow, domain.AuditLevelInfo, "workflow/run/create", 30),
	}, repo.AuditTraceAgg{SpanCount: 1, StartTs: 1000, EndTs: 3500}); fallback.TotalLatencyMs != 2500 ||
		fallback.LogLevelCode != domain.AuditLevelInfo {
		t.Fatalf("无根 span 时应按区间兜底：%+v", fallback)
	}

	// 环节2：步骤级别映射。只有失败与人工退回才是异常；skipped（体检达标跳过修订）
	// 是正常结果，记 warn 会让每次健康运行都顶着橙色级别。
	for _, testCase := range []struct {
		statusCode string
		wantLevel  string
		wantStatus int
	}{
		{domain.WorkflowStepStatusSuccess, domain.AuditLevelInfo, 200},
		{domain.WorkflowStepStatusSkipped, domain.AuditLevelInfo, 200},
		{domain.WorkflowStepStatusRejected, domain.AuditLevelWarn, 400},
		{domain.WorkflowStepStatusFailed, domain.AuditLevelError, 500},
	} {
		if httpStatus, levelCode := stepAuditLevelOf(testCase.statusCode); levelCode != testCase.wantLevel || httpStatus != testCase.wantStatus {
			t.Fatalf("%s: got (%s,%d)，want (%s,%d)", testCase.statusCode,
				levelCode, httpStatus, testCase.wantLevel, testCase.wantStatus)
		}
	}

	// 环节3：用量缓冲。成功/失败/未知用量在同一累加器上分别计数，token 只累加真实值，
	// 平均延迟按每日调用数加权（0 调用日不参与）。
	usageService := &ModelUsageService{pending: make(map[string]*domain.ModelUsageStatDO)}
	specRecord := func(success, known bool, promptTokens, completionTokens int) ai.UsageRecord {
		return ai.UsageRecord{
			ProviderULID: "PRV_1", ProviderName: "测试供应商", ModelName: "m1", CallTypeCode: ai.CallTypeChat,
			SuccessFlag: success, UsageKnownFlag: known,
			PromptTokens: promptTokens, CompletionTokens: completionTokens, LatencyMs: 100,
		}
	}
	usageService.RecordUsage(context.Background(), specRecord(true, true, 2214, 14))
	usageService.RecordUsage(context.Background(), specRecord(false, false, 0, 0))
	usageService.RecordUsage(context.Background(), specRecord(true, true, 100, 20))
	var accumulator *domain.ModelUsageStatDO
	for _, item := range usageService.pending {
		accumulator = item
	}
	if accumulator == nil || accumulator.CallCount != 3 || accumulator.SuccessCount != 2 || accumulator.FailCount != 1 ||
		accumulator.UnknownUsageCount != 1 || accumulator.PromptTokens != 2314 ||
		accumulator.CompletionTokens != 34 || accumulator.LatencyMsSum != 300 {
		t.Fatalf("用量累加错误：%+v", accumulator)
	}
	if got := weightedAvgLatency([]domain.ModelUsageDailyVO{
		{StatDate: "2026-11-25", CallCount: 2, AvgLatencyMs: 1000},
		{StatDate: "2026-11-26", CallCount: 0, AvgLatencyMs: 9999},
		{StatDate: "2026-11-27", CallCount: 6, AvgLatencyMs: 2000},
	}); got != 1750 {
		t.Fatalf("加权平均延迟错误：%d", got)
	}
	if got := weightedAvgLatency(nil); got != 0 {
		t.Fatalf("无调用时应返回 0，实际 %d", got)
	}
}
