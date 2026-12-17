// 正文实体识别链路回归：词表装配 → 确定性匹配 → 模型补齐合并 → 提及持久化与伏笔回填。
// 这条链决定编辑器高亮、关系发现与伏笔章节定位是否读同一份实体索引；偏移算错会让高亮错位。

package service

import (
	"context"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/2132691342/NovelWorkbench/backend/internal/ai"
	"github.com/2132691342/NovelWorkbench/backend/internal/domain"
	"github.com/2132691342/NovelWorkbench/backend/internal/repo"
)

// TestEntityExtractChain 覆盖实体识别从词表匹配到模型补齐合并的完整链路。
func TestEntityExtractChain(t *testing.T) {
	// 环节1：确定性匹配。最长名优先、别名置信度低、非重叠且按偏移升序。
	lexicon := []ai.EntityLexiconItem{
		{SurfaceText: "林澈", EntityTypeCode: domain.EntityTypeCharacter, EntityULID: "CHR_1", ConfidenceValue: 0.9},
		{SurfaceText: "林澈之母", EntityTypeCode: domain.EntityTypeCharacter, EntityULID: "CHR_2", ConfidenceValue: 0.9},
		{SurfaceText: "阿澈", EntityTypeCode: domain.EntityTypeCharacter, EntityULID: "CHR_1", ConfidenceValue: 0.75},
		{SurfaceText: "青冥剑", EntityTypeCode: domain.EntityTypeItem, EntityULID: "LOR_1", ConfidenceValue: 0.9},
	}
	contentText := "林澈之母把青冥剑交给阿澈，林澈没有回头。"
	mentionList := ai.ExtractEntityMentions(contentText, lexicon)
	if len(mentionList) != 4 {
		t.Fatalf("应命中 4 个实体，实际 %d：%+v", len(mentionList), mentionList)
	}
	if mentionList[0].SurfaceText != "林澈之母" || mentionList[0].EndOffset != 4 {
		t.Fatalf("最长名应优先命中：%+v", mentionList[0])
	}
	if mentionList[1].SurfaceText != "青冥剑" || mentionList[1].EntityULID != "LOR_1" {
		t.Fatalf("物品实体应指向设定 ULID：%+v", mentionList[1])
	}
	if mentionList[2].SurfaceText != "阿澈" || mentionList[2].ConfidenceValue != 0.75 {
		t.Fatalf("别名应低置信度命中：%+v", mentionList[2])
	}
	for i := 1; i < len(mentionList); i++ {
		if mentionList[i].StartOffset < mentionList[i-1].EndOffset {
			t.Fatalf("提及区间不应重叠：%+v", mentionList)
		}
	}
	runes := []rune(contentText)
	for i := range mentionList {
		got := string(runes[mentionList[i].StartOffset:mentionList[i].EndOffset])
		if got != mentionList[i].SurfaceText {
			t.Fatalf("偏移与原文不一致：偏移 %d-%d 得到 %q，期望 %q",
				mentionList[i].StartOffset, mentionList[i].EndOffset, got, mentionList[i].SurfaceText)
		}
	}

	// 环节2：模型补齐。容忍代码围栏与中文类型名，非法 JSON 返回空列表。
	items := ai.ParseModelEntityItems("```json\n[{\"surface_text\":\"雾港\",\"entity_type_code\":\"地点\",\"quote_text\":\"雾港的雾\"}," +
		"{\"surface_text\":\"\",\"entity_type_code\":\"item\"},{\"surface_text\":\"黑潮\",\"entity_type_code\":\"unknown\"}]\n```")
	if len(items) != 1 || items[0].SurfaceText != "雾港" || items[0].EntityTypeCode != domain.EntityTypePlace {
		t.Fatalf("模型补齐解析错误：%+v", items)
	}
	if got := ai.ParseModelEntityItems("不是 JSON"); len(got) != 0 {
		t.Fatalf("非法 JSON 应返回空列表：%+v", got)
	}

	// 环节3：合并。已存在实体不重复，新专名按原文定位，重叠区间跳过，置信度 0.6。
	merged := ai.MergeModelMentions(contentText, mentionList, []ai.ModelEntityItem{
		{SurfaceText: "林澈", EntityTypeCode: domain.EntityTypeCharacter},
		{SurfaceText: "青冥剑", EntityTypeCode: domain.EntityTypeItem},
		{SurfaceText: "雾港", EntityTypeCode: domain.EntityTypePlace},
	})
	if len(merged) != 4 {
		t.Fatalf("重复与未出现专名不应并入，实际 %d：%+v", len(merged), merged)
	}
	contentWithPlace := contentText + "雾港的雾漫过码头。"
	merged = ai.MergeModelMentions(contentWithPlace, mentionList, []ai.ModelEntityItem{
		{SurfaceText: "雾港", EntityTypeCode: domain.EntityTypePlace},
		{SurfaceText: "林澈之母", EntityTypeCode: domain.EntityTypeCharacter},
	})
	placeFound := false
	for i := range merged {
		if merged[i].SurfaceText == "雾港" && merged[i].EntityTypeCode == domain.EntityTypePlace {
			placeFound = true
			if merged[i].ConfidenceValue != 0.6 {
				t.Fatalf("模型补齐置信度应为 0.6：%+v", merged[i])
			}
			got := string([]rune(contentWithPlace)[merged[i].StartOffset:merged[i].EndOffset])
			if got != "雾港" {
				t.Fatalf("模型补齐偏移错误：%q", got)
			}
		}
	}
	if !placeFound {
		t.Fatalf("模型补齐专名应并入：%+v", merged)
	}

	// 环节4：别名拆分与伏笔回填判定。逗号/顿号/分号都算分隔符，双字以上专名才参与伏笔匹配。
	if aliasList := splitAliasText("阿澈，小澈、澈哥；林澈"); len(aliasList) != 4 || aliasList[2] != "澈哥" {
		t.Fatalf("别名拆分错误：%v", aliasList)
	}
	if !hookMatchesSurfaces("青冥剑的来历", []string{"青冥剑"}) ||
		hookMatchesSurfaces("单字", []string{"澈"}) {
		t.Fatal("伏笔回填匹配口径错误")
	}

	// 环节5：服务入口参数校验。项目不存在时直接拒绝，不读章节也不调模型。
	dryDB, err := gorm.Open(postgres.New(postgres.Config{DSN: "host=127.0.0.1 port=1 user=x dbname=x"}), &gorm.Config{
		DryRun: true, DisableAutomaticPing: true, Logger: logger.Discard,
	})
	if err != nil {
		t.Fatalf("打开 DryRun 数据库失败：%v", err)
	}
	svc := NewEntityService(repo.NewEntityRepo(dryDB), repo.NewProjectRepo(dryDB), repo.NewChapterRepo(dryDB),
		repo.NewCharacterRepo(dryDB), repo.NewLoreRepo(dryDB), repo.NewContinuityRepo(dryDB), nil, nil)
	if _, err := svc.Extract(context.Background(), "USR_1", &domain.EntityExtractREQ{
		ProjectULID: "PRJ_1", ChapterULID: "CHP_1",
	}); err == nil {
		t.Fatal("项目不存在时应返回错误而不是成功")
	}
}
