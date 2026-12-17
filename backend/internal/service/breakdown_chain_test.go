// 拆书流水线链路回归：维度清单 → 提示词契约 → 配置反序列化 → 资产类型映射 → 运行状态判定。
// 这条链保证「逐章拆解 → 六维汇总 → 资产沉淀 → 应用到项目」读同一份维度与编码契约。

package service

import (
	"testing"

	"github.com/2132691342/NovelWorkbench/backend/internal/ai"
	"github.com/2132691342/NovelWorkbench/backend/internal/domain"
)

// TestBreakdownChain 覆盖拆书流水线从维度定义到资产应用的完整契约链。
func TestBreakdownChain(t *testing.T) {
	// 环节1：维度清单。六个汇总维度编码唯一、提示词编码全部存在于内置提示词清单、资产类型映射互逆。
	dimensionCodeSet := map[string]bool{}
	promptCodeSet := ai.BuiltinCommandCodeSet()
	for _, dimension := range breakdownDimensionList {
		if dimensionCodeSet[dimension.DimensionCode] {
			t.Fatalf("维度编码重复：%s", dimension.DimensionCode)
		}
		dimensionCodeSet[dimension.DimensionCode] = true
		if dimension.DimensionName == "" || dimension.AssetTypeCode == "" {
			t.Fatalf("维度缺少名称或资产类型：%+v", dimension)
		}
		if !promptCodeSet[dimension.PromptCode] {
			t.Fatalf("维度 %s 的汇总提示词 %s 未在内置清单中", dimension.DimensionCode, dimension.PromptCode)
		}
		if got := dimensionCodeOfAssetType(dimension.AssetTypeCode); got != dimension.DimensionCode {
			t.Fatalf("资产类型 %s 反查维度 = %s，期望 %s", dimension.AssetTypeCode, got, dimension.DimensionCode)
		}
		if got := dimensionNameOfAssetType(dimension.AssetTypeCode); got != dimension.DimensionName {
			t.Fatalf("资产类型 %s 反查名称 = %s，期望 %s", dimension.AssetTypeCode, got, dimension.DimensionName)
		}
	}
	if len(breakdownDimensionList) != 6 {
		t.Fatalf("汇总维度应为 6 个，实际 %d", len(breakdownDimensionList))
	}

	// 环节2：配置反序列化。空串返回零值；合法 JSON 保留维度子集与资产开关；损坏 JSON 不 panic。
	if empty := unmarshalBreakdownConfig(""); empty.MaxChapterCount != 0 || empty.IncludeOpeningFlag {
		t.Fatalf("空配置应返回零值：%+v", empty)
	}
	config := unmarshalBreakdownConfig(`{"max_chapter_count":5,"include_opening_flag":true,"dimension_code_list":["style","overall"],"save_asset_flag":false}`)
	if config.MaxChapterCount != 5 || !config.IncludeOpeningFlag || len(config.DimensionCodeList) != 2 ||
		config.SaveAssetFlag == nil || *config.SaveAssetFlag {
		t.Fatalf("配置反序列化错误：%+v", config)
	}
	if broken := unmarshalBreakdownConfig("{not json"); broken.MaxChapterCount != 0 {
		t.Fatalf("损坏配置应返回零值：%+v", broken)
	}

	// 环节3：运行状态判定。queued/running/paused 视为活跃，终态不活跃。
	for _, activeCode := range []string{domain.BreakdownRunStatusQueued, domain.BreakdownRunStatusRunning, domain.BreakdownRunStatusPaused} {
		if !isBreakdownRunActive(activeCode) {
			t.Fatalf("状态 %s 应视为活跃", activeCode)
		}
	}
	for _, finalCode := range []string{domain.BreakdownRunStatusSucceeded, domain.BreakdownRunStatusFailed, domain.BreakdownRunStatusCanceled} {
		if isBreakdownRunActive(finalCode) {
			t.Fatalf("状态 %s 不应视为活跃", finalCode)
		}
	}

	// 环节4：视图组装。运行与资产 VO 字段映射完整，时间字段为 RFC3339 字符串。
	runVO := toBreakdownRunVO(&domain.BreakdownRunDO{
		RunULID: "BKR_1", ProjectULID: "PRJ_1", RunStatusCode: domain.BreakdownRunStatusRunning,
		StageCode: domain.BreakdownStageChapter, TotalChapterCount: 3, FinishedChapterCount: 1,
	}, "测试书")
	if runVO.ProjectName != "测试书" || runVO.TotalChapterCount != 3 || runVO.FinishedChapterCount != 1 {
		t.Fatalf("运行视图组装错误：%+v", runVO)
	}
	assetVO := toCraftAssetVO(&domain.CraftAssetDO{
		AssetULID: "AST_1", AssetTypeCode: domain.CraftAssetTypeStyle, AssetTitle: "文风画像",
		ContentText: "硬约束", SourceProjectName: "测试书", ApplyCount: 2,
	})
	if assetVO.AssetTypeCode != domain.CraftAssetTypeStyle || assetVO.ApplyCount != 2 {
		t.Fatalf("资产视图组装错误：%+v", assetVO)
	}
}
