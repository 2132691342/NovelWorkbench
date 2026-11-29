// 模型目录去重链路回归：分组键 → 保留行选择 → 授权迁移 → 默认标记收敛 → 供应商合并计划。
// 规则直接决定「删哪一行」：删错会丢授权或丢历史默认模型，保留行选错会让唯一索引
// (provider_ulid, model_name) 建不起来，整个服务起不来。

package service

import (
	"testing"
	"time"

	"github.com/2132691342/NovelWorkbench/backend/internal/repo"
)

// dedupeRow 构造去重候选行。
func dedupeRow(modelULID, createdBy string, updatedAt time.Time, hasGrant, hasUsage, defaultFlag bool) catalogDedupeCandidate {
	return catalogDedupeCandidate{
		Row: repo.DedupeCatalogRow{
			ModelULID: modelULID, ModelName: "mcode/MiniMax-M3.1-Flash", ProviderULID: "MPR_1",
			DefaultFlag: defaultFlag, CreatedBy: createdBy, UpdatedAt: updatedAt,
		},
		HasGrant: hasGrant, HasUsage: hasUsage,
	}
}

// TestModelCatalogDedupeChain 覆盖模型目录去重的完整判定链。
func TestModelCatalogDedupeChain(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	// 环节1：分组键与唯一索引维度一致（供应商 + 模型名）。
	if catalogGroupKey("MPR_1", "m1") == catalogGroupKey("MPR_2", "m1") || catalogGroupKey("MPR_1", "m1") == catalogGroupKey("MPR_1", "m2") {
		t.Fatal("分组键必须同时包含供应商与模型名")
	}

	// 环节2：保留行优先级。被授权或用量引用的行优先；无引用时手工创建 > 更新更晚 > ULID 升序兜底。
	referenced := []catalogDedupeCandidate{
		dedupeRow("MDL_MANUAL_NEW", "USR_ADMIN", base.Add(48*time.Hour), false, false, true),
		dedupeRow("MDL_SEED_OLD", "", base, true, false, false),
	}
	if got := referenced[pickKeeper(referenced)].Row.ModelULID; got != "MDL_SEED_OLD" {
		t.Fatalf("被授权引用的行应保留，实际 %s", got)
	}
	referenced[0].HasUsage, referenced[1].HasGrant = true, false
	if got := referenced[pickKeeper(referenced)].Row.ModelULID; got != "MDL_MANUAL_NEW" {
		t.Fatalf("被用量引用的行应保留，实际 %s", got)
	}
	manual := []catalogDedupeCandidate{
		dedupeRow("MDL_SEED", "", base.Add(72*time.Hour), false, false, false),
		dedupeRow("MDL_MANUAL", "USR_ADMIN", base, false, false, false),
	}
	if got := manual[pickKeeper(manual)].Row.ModelULID; got != "MDL_MANUAL" {
		t.Fatalf("手工创建的行应优先保留，实际 %s", got)
	}
	manual[0].Row.CreatedBy, manual[0].Row.UpdatedAt = "USR_OTHER", base.Add(72*time.Hour)
	manual[1].Row.UpdatedAt = base.Add(96 * time.Hour)
	if got := manual[pickKeeper(manual)].Row.ModelULID; got != "MDL_MANUAL" {
		t.Fatalf("updated_at 更晚的行应保留，实际 %s", got)
	}
	if pickKeeper(nil) != -1 {
		t.Fatal("空候选应返回 -1")
	}

	// 环节3：授权迁移。只迁保留行没有的键，重复键跳过，空键忽略，保持原顺序。
	if moved := grantsToMove([]string{"ROL_ADMIN"}, []string{"ROL_ADMIN", "ROL_EDITOR", "", "ROL_EDITOR", "ROL_VIEWER"}); len(moved) != 2 ||
		moved[0] != "ROL_EDITOR" || moved[1] != "ROL_VIEWER" {
		t.Fatalf("应只迁移保留行没有的授权键，实际 %v", moved)
	}
	if moved := grantsToMove(nil, []string{"ROL_ADMIN"}); len(moved) != 1 || moved[0] != "ROL_ADMIN" {
		t.Fatalf("保留行无授权时应全部迁移，实际 %v", moved)
	}

	// 环节4：默认标记收敛。多行为真时只保留优先级最高的一行。
	defaultRows := []catalogDedupeCandidate{
		dedupeRow("MDL_A", "", base, false, false, true),
		dedupeRow("MDL_B", "USR_ADMIN", base, false, false, true),
		dedupeRow("MDL_C", "", base.Add(time.Hour), false, false, true),
	}
	clearList := defaultsToClear(defaultRows)
	if len(clearList) != 2 {
		t.Fatalf("三行默认应清除两行，实际 %v", clearList)
	}
	for _, modelULID := range clearList {
		if modelULID == "MDL_B" {
			t.Fatal("手工创建且被引用的默认行不应被清除")
		}
	}

	// 环节5：供应商合并。有模型挂载优先 > 手工创建优先 > 更新更晚优先；空名供应商同样合并。
	seedProvider := repo.DedupeProviderRow{ProviderULID: "MPR_SEED", ProviderName: "默认模型网关", UpdatedAt: base.Add(48 * time.Hour)}
	manualProvider := repo.DedupeProviderRow{ProviderULID: "MPR_MANUAL", ProviderName: "默认模型网关", CreatedBy: "USR_ADMIN", UpdatedAt: base}
	if !providerPreferred(manualProvider, seedProvider, map[string]int{"MPR_MANUAL": 1}, nil) ||
		providerPreferred(seedProvider, manualProvider, nil, nil) ||
		!providerPreferred(seedProvider, manualProvider, nil, map[string]map[string]bool{"MPR_SEED": {"m": true}}) {
		t.Fatal("供应商保留优先级错误")
	}
	providers := []repo.DedupeProviderRow{
		{ProviderULID: "MPR_SEED", ProviderName: "默认模型网关", UpdatedAt: base.Add(72 * time.Hour)},
		{ProviderULID: "MPR_MANUAL", ProviderName: "默认模型网关", CreatedBy: "USR_ADMIN", UpdatedAt: base},
		{ProviderULID: "MPR_OTHER", ProviderName: "另一网关", UpdatedAt: base},
	}
	catalogs := []repo.DedupeCatalogRow{
		{ModelULID: "MDL_SEED", ProviderULID: "MPR_SEED", ModelName: "mcode/MiniMax-M3.1-Flash", DefaultFlag: true},
		{ModelULID: "MDL_MANUAL", ProviderULID: "MPR_MANUAL", ModelName: "mcode/MiniMax-M3.1-Flash"},
	}
	plan := planProviderMerge(providers, catalogs, nil)
	if plan.canonical["MPR_SEED"] != "MPR_MANUAL" || len(plan.duplicates) != 1 ||
		plan.duplicates[0].ProviderULID != "MPR_SEED" || plan.canonicalProvider("MPR_OTHER") != "MPR_OTHER" ||
		plan.keeperName["MPR_MANUAL"] != "默认模型网关" {
		t.Fatalf("供应商合并计划错误：%+v", plan)
	}

	// 环节6：跨供应商同名模型必须并进同一组，否则唯一索引仍会冲突。
	groupIndex := map[string][]int{}
	for i := range catalogs {
		key := catalogGroupKey(plan.canonicalProvider(catalogs[i].ProviderULID), catalogs[i].ModelName)
		groupIndex[key] = append(groupIndex[key], i)
	}
	if len(groupIndex) != 1 {
		t.Fatalf("跨供应商的同名模型应并成一组，实际 %v", groupIndex)
	}
	group := []catalogDedupeCandidate{{Row: catalogs[0]}, {Row: catalogs[1]}}
	if keeper := group[pickKeeper(group)]; keeper.Row.ModelULID != "MDL_MANUAL" {
		t.Fatalf("手工创建的行应保留，实际 %s", keeper.Row.ModelULID)
	}
	if clearList := defaultsToClear(group); len(clearList) != 1 || clearList[0] != "MDL_SEED" {
		t.Fatalf("多行默认为真时应只清除被删行，实际 %v", clearList)
	}
	emptyPlan := planProviderMerge([]repo.DedupeProviderRow{
		{ProviderULID: "MPR_A", ProviderName: ""},
		{ProviderULID: "MPR_B", ProviderName: "  "},
	}, nil, nil)
	if len(emptyPlan.duplicates) != 1 || emptyPlan.canonicalProvider("MPR_B") == "MPR_B" {
		t.Fatalf("空名供应商应合并成一条，实际 %+v", emptyPlan)
	}
}
