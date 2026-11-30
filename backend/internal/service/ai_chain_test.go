// AI 对话与提示词资产的链路回归：斜杠命令解析 → 提示词作用域与资产契约 → 上下文装配 → 消息序列 →
// 工具声明与流式事件 → 历史注入与归档 → 身份人格兜底，以及检索召回（切片 → 查询词 → RRF 融合 → 重排）。
// 这条链决定「作者点发送后模型看到什么」；任一环偏移都表现为「模型没按预期回答」，提示词错一个字就污染正文。

package service

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/2132691342/NovelWorkbench/backend/internal/ai"
	"github.com/2132691342/NovelWorkbench/backend/internal/domain"
	"github.com/2132691342/NovelWorkbench/backend/internal/infra"
	"github.com/2132691342/NovelWorkbench/backend/internal/repo"
)

// errTestQuery 模拟仓储查询失败，用于验证兜底不被错误打断。
var errTestQuery = errors.New("查询失败")

// promptDO 构造测试用提示词行。
func promptDO(ulid, scope, projectULID, code, kind string, enabled bool) domain.PromptDO {
	return domain.PromptDO{
		PromptULID: ulid, ScopeCode: scope, ProjectULID: projectULID,
		PromptCode: code, PromptKindCode: kind, EnabledFlag: enabled,
	}
}

// chatMessageOf 构造测试用聊天消息。
func chatMessageOf(ulid, roleCode, contentText string) domain.ChatMessageDO {
	return domain.ChatMessageDO{MessageULID: ulid, RoleCode: roleCode, ContentText: contentText}
}

// findBlock 按块键查找上下文块。
func findBlock(blocks []ai.ContextBlock, blockKey string) *ai.ContextBlock {
	for i := range blocks {
		if blocks[i].BlockKey == blockKey {
			return &blocks[i]
		}
	}
	return nil
}

// eventSink 收集 SSE 事件的测试替身。
type eventSink struct{ eventList []domain.ChatStreamEventDTO }

// Event 记录一条事件。
func (s *eventSink) Event(dto domain.ChatStreamEventDTO) error {
	s.eventList = append(s.eventList, dto)
	return nil
}

// Ping 记录一次心跳。
func (s *eventSink) Ping() error { return nil }

// TestChatAssemblyChain 覆盖一次 AI 对话请求从输入到流式输出的装配链。
func TestChatAssemblyChain(t *testing.T) {
	// 环节1：斜杠命令解析。显式编码优先于正文首 token，命令不在开头不命中。
	for _, testCase := range []struct {
		caseName   string
		explicit   string
		content    string
		wantCode   string
		wantRemain string
	}{
		{"正文命令", "", "/continue 以林澈视角", "continue", "以林澈视角"},
		{"空白归一", "", "  /polish \t 加强画面感  \n", "polish", "加强画面感"},
		{"显式优先且正文不动", "polish", "/continue 以林澈视角", "polish", "/continue 以林澈视角"},
		{"命令不在开头", "", "续写 /continue", "", "续写 /continue"},
	} {
		code, remain := resolveSlashCode(testCase.explicit, testCase.content)
		if code != testCase.wantCode || remain != testCase.wantRemain {
			t.Fatalf("%s: resolveSlashCode = %q %q, want %q %q", testCase.caseName,
				code, remain, testCase.wantCode, testCase.wantRemain)
		}
	}

	// 环节2：提示词作用域。项目胜过全局，项目停用回退全局，全局停用不命中；
	// 未登记占位符必须拒绝，否则渲染后静默丢上下文。
	project := promptDO("PRM_P", domain.PromptScopeProject, "PRJ_1", "polish", domain.PromptKindCommand, true)
	global := promptDO("PRM_G", domain.PromptScopeGlobal, "", "polish", domain.PromptKindCommand, true)
	disabledProject := promptDO("PRM_P", domain.PromptScopeProject, "PRJ_1", "polish", domain.PromptKindCommand, false)
	disabledGlobal := promptDO("PRM_G", domain.PromptScopeGlobal, "", "polish", domain.PromptKindCommand, false)
	if got := pickPromptByScope(&project, &global); got.PromptULID != "PRM_P" {
		t.Fatalf("项目提示词应优先：%s", got.PromptULID)
	}
	if got := pickPromptByScope(&disabledProject, &global); got.PromptULID != "PRM_G" {
		t.Fatalf("停用项目提示词应回退全局：%s", got.PromptULID)
	}
	if got := pickPromptByScope(nil, &disabledGlobal); got != nil {
		t.Fatalf("停用全局提示词不应命中：%+v", got)
	}
	otherCode := promptDO("PRM_O", domain.PromptScopeProject, "PRJ_1", "continue", domain.PromptKindCommand, true)
	if !isOverriddenGlobalPrompt(&global, []domain.PromptDO{global, project}) ||
		isOverriddenGlobalPrompt(&global, []domain.PromptDO{global, disabledProject}) ||
		isOverriddenGlobalPrompt(&global, []domain.PromptDO{global, otherCode}) {
		t.Fatal("只有同编码且启用的项目提示词才标记全局已覆盖")
	}
	if err := validatePromptPlaceholders("续写 {{chapter_content}}，要求 {{user_input}}，依据 {{context}}"); err != nil {
		t.Fatalf("内置占位符不应报错：%v", err)
	}
	if err := validatePromptPlaceholders("续写 {{unknown_var}}"); err == nil {
		t.Fatal("未登记占位符必须被拒绝")
	}

	// 环节3：上下文块优先级与排除。当前章最高、显式引用次之、设定居中、私人笔记不进上下文。
	blocks := buildContextBlocks(chatContextInput{
		UserInput: "提问",
		ChapterList: []chapterSource{
			{ChapterName: "第一章", ContentText: "当前章正文", IsCurrent: true},
			{ChapterName: "第二章", ContentText: "引用章正文"},
		},
		DocList: []docSource{{DocName: "设定集", FullText: "文档全部切片拼接"}},
		LoreList: []domain.LoreDO{
			{LoreName: "灵力体系", LoreTypeCode: "rule", ContentText: "设定内容正文"},
			{LoreName: "私人笔记", LoreTypeCode: loreTypeCodeNote, ContentText: "笔记内容正文"},
		},
		RefSummaryList: []string{"第一章：主角取得钥匙"},
		SummaryList:    []string{"前章梗概"},
	})
	if got := findBlock(blocks, "current_chapter"); got == nil ||
		got.Priority != ai.PriorityCurrentChapter || !strings.Contains(got.ContentText, "当前章正文") {
		t.Fatalf("当前章块错误：%+v", got)
	}
	if got := findBlock(blocks, "ref_chapter"); got == nil ||
		got.Priority != ai.PriorityExplicitRef || !strings.Contains(got.ContentText, "引用章正文") {
		t.Fatalf("引用章块错误：%+v", got)
	}
	if got := findBlock(blocks, "ref_doc"); got == nil ||
		got.Priority != ai.PriorityExplicitRef || !strings.Contains(got.ContentText, "文档全部切片拼接") {
		t.Fatalf("引用文档块错误：%+v", got)
	}
	if got := findBlock(blocks, "ref_summary"); got == nil || got.Priority != ai.PriorityExplicitRef {
		t.Fatalf("引用摘要应走显式引用优先级：%+v", got)
	}
	if got := findBlock(blocks, "chapter_summary"); got == nil || got.Priority != ai.PriorityChapterSummary {
		t.Fatalf("自动梗概块应保留且优先级更低：%+v", got)
	}
	lore := findBlock(blocks, "lore")
	if lore == nil || lore.Priority != ai.PriorityCharacter || !strings.Contains(lore.ContentText, "设定内容正文") {
		t.Fatalf("lore 块错误：%+v", lore)
	}
	if strings.Contains(lore.ContentText, "笔记内容正文") {
		t.Fatalf("私人笔记不应注入：%q", lore.ContentText)
	}
	emptyBlocks := buildContextBlocks(chatContextInput{UserInput: "提问"})
	if findBlock(emptyBlocks, "ref_summary") != nil || findBlock(emptyBlocks, "ref_session") != nil {
		t.Fatal("未引用摘要/会话时不应产生对应块")
	}

	// 环节4：装配不丢块。同优先级保持输入顺序，未超单块上限时不做任何收敛，历史不进上下文块。
	orderBlocks := buildContextBlocks(chatContextInput{
		UserInput:     "提问",
		CharacterList: []domain.CharacterDO{{CharacterName: "林澈"}},
		LoreList:      []domain.LoreDO{{LoreName: "灵力体系", LoreTypeCode: "rule", ContentText: "设定内容正文"}},
	})
	if assembled, _ := ai.AssembleContext(orderBlocks); strings.Index(assembled, "林澈") > strings.Index(assembled, "灵力体系") {
		t.Fatalf("同优先级应保持输入顺序：%q", assembled)
	}
	wideBlocks := buildContextBlocks(chatContextInput{
		UserInput:   "提问",
		DocList:     []docSource{{DocName: "A", FullText: strings.Repeat("d", 100)}},
		RagList:     []domain.KnowledgeChunkVO{{DocName: "B", ChunkText: strings.Repeat("r", 100)}},
		SummaryList: []string{strings.Repeat("s", 100)},
		LoreList:    []domain.LoreDO{{LoreName: "L", ContentText: strings.Repeat("l", 100)}},
	})
	assembled, condensed := ai.AssembleContext(wideBlocks)
	if len(condensed) != 0 {
		t.Fatalf("未超单块上限时不应收敛任何块：%v", condensed)
	}
	for _, want := range []string{strings.Repeat("d", 100), strings.Repeat("r", 100), strings.Repeat("s", 100), strings.Repeat("l", 100)} {
		if !strings.Contains(assembled, want) {
			t.Fatalf("所有块都应进上下文，缺少 %q", want[:1])
		}
	}
	if strings.Contains(assembled, "【对话历史】") {
		t.Fatalf("历史不应注入上下文块：%q", assembled)
	}

	// 环节5：消息序列。身份（系统）→ 上下文（系统）→ 任务提示词（系统）→ 历史按原角色 → 用户输入。
	out := buildChatMessages(chatMessageInput{
		SystemPromptText: "你是连载作者",
		StyleText:        "文风约束",
		ContextText:      "装配文本",
		CommandText:      "续写指令",
		HistoryList: []domain.ChatMessageDO{
			chatMessageOf("MSG_1", domain.ChatRoleUser, "历史问"),
			chatMessageOf("MSG_2", domain.ChatRoleAssistant, "历史答"),
		},
		UserText: "写下去",
	})
	if len(out) != 6 {
		t.Fatalf("消息数 = %d, want 6", len(out))
	}
	if out[0].Role != "system" || !strings.Contains(out[0].Content, "文风约束") || !strings.Contains(out[0].Content, "你是连载作者") {
		t.Fatalf("首条应为身份提示词（含文风）：%+v", out[0])
	}
	if out[1].Role != "system" || !strings.HasPrefix(out[1].Content, "【上下文】") {
		t.Fatalf("第二条应为系统级上下文：%+v", out[1])
	}
	if out[2].Role != "system" || out[2].Content != "续写指令" {
		t.Fatalf("第三条应为系统级任务提示词：%+v", out[2])
	}
	if out[3].Role != "user" || out[4].Role != "assistant" || out[5].Role != "user" || out[5].Content != "写下去" {
		t.Fatalf("历史角色映射或用户输入错误：%+v", out[3:])
	}

	// 环节6：@ 素材来源。角色与设定进显式引用块，历史会话整段归档后注入。
	refBlocks := buildContextBlocks(chatContextInput{
		UserInput:        "提问",
		RefCharacterList: []domain.CharacterDO{{CharacterName: "林澈", PersonalityText: "寡言", BackgroundText: "邮差"}},
		RefLoreList:      []domain.LoreDO{{LoreName: "灵力体系", LoreTypeCode: "rule", ContentText: "设定正文"}},
		RefSessionList:   []sessionSource{{SessionName: "上一轮讨论", ContentText: "用户: 主角动机\nAI: 是赎罪"}},
	})
	if block := findBlock(refBlocks, "ref_character"); block == nil || block.Priority != ai.PriorityExplicitRef {
		t.Fatalf("引用角色应进显式引用块：%+v", block)
	}
	if block := findBlock(refBlocks, "ref_lore"); block == nil || !strings.Contains(block.ContentText, "灵力体系") {
		t.Fatalf("引用设定应进显式引用块：%+v", block)
	}
	if block := findBlock(refBlocks, "ref_session"); block == nil ||
		!strings.Contains(block.ContentText, "上一轮讨论") || !strings.Contains(block.ContentText, "赎罪") {
		t.Fatalf("引用会话应带会话名与归档正文：%+v", block)
	}

	// 环节7：工具声明与参数解码。工具编码即 function name，参数按字符串解出，非法 JSON 退化为空表。
	infoList := ai.ToolInfos([]ai.ToolSpec{{
		ToolCode: "chapter_digest", ToolName: "章节摘要", DescriptionText: "抽取式生成章节摘要",
		ParamList: []ai.ToolParam{{ParamName: "max_sentences", RequiredFlag: false, DescriptionText: "保留句数"}},
	}})
	if len(infoList) != 1 || infoList[0].Name != "chapter_digest" || infoList[0].ParamsOneOf == nil {
		t.Fatalf("工具声明应为工具编码并带参数声明：%+v", infoList)
	}
	if paramValue := ai.DecodeToolArguments(`{"content_text":"正文","max_sentences":6,"strict":true}`); paramValue["content_text"] != "正文" ||
		paramValue["max_sentences"] != "6" || paramValue["strict"] != "true" {
		t.Fatalf("参数解码错误：%v", paramValue)
	}
	if len(ai.DecodeToolArguments("not json")) != 0 {
		t.Fatal("非法参数 JSON 应退化为空表")
	}

	// 环节8：流式工具调用按 index 归并，参数跨分片拼接不能串到别的调用。
	index0, index1 := 0, 1
	mergedCalls, err := mergeToolCallChunks([]schema.ToolCall{
		{Index: &index0, ID: "call_1", Type: "function", Function: schema.FunctionCall{Name: "chapter_check"}},
		{Index: &index1, ID: "call_2", Type: "function", Function: schema.FunctionCall{Name: "deai_scan"}},
		{Index: &index0, Function: schema.FunctionCall{Arguments: `{"content_text":`}},
		{Index: &index0, Function: schema.FunctionCall{Arguments: `"正文"}`}},
	})
	if err != nil || len(mergedCalls) != 2 {
		t.Fatalf("工具调用归并失败：%v, err=%v", mergedCalls, err)
	}
	if mergedCalls[0].Function.Name != "chapter_check" || mergedCalls[0].Function.Arguments != `{"content_text":"正文"}` {
		t.Fatalf("首个调用应完整合并：%+v", mergedCalls[0])
	}
	if mergedCalls[1].Function.Name != "deai_scan" || mergedCalls[1].Function.Arguments != "" {
		t.Fatalf("第二个调用不应串到第一个的参数：%+v", mergedCalls[1])
	}

	// 环节9：流式事件契约。thinking → chunk → done，seq 从 1 递增，done 携带思考过程与本轮工具编码。
	sink := &eventSink{}
	writer := &chatEventWriter{writer: sink, sessionULID: "SES_1", messageULID: "MSG_1", toolCodeList: []string{"chapter_check"}}
	if err := writer.emit(domain.StreamEventThinking, "先想一步", "", nil); err != nil {
		t.Fatalf("thinking emit: %v", err)
	}
	if err := writer.emit(domain.StreamEventChunk, "正文", "", nil); err != nil {
		t.Fatalf("chunk emit: %v", err)
	}
	if err := writer.emitWithReasoning(domain.StreamEventDone, "正文完", "先想一步", "", nil); err != nil {
		t.Fatalf("done emit: %v", err)
	}
	if len(sink.eventList) != 3 || sink.eventList[0].EventType != domain.StreamEventThinking {
		t.Fatalf("事件序列错误：%+v", sink.eventList)
	}
	done := sink.eventList[2]
	if done.EventType != domain.StreamEventDone || done.ReasoningText != "先想一步" ||
		done.ReferenceList == nil || len(done.ToolCodeList) != 1 {
		t.Fatalf("done 应携带思考过程、空引用数组与本轮工具编码：%+v", done)
	}
	for i := range sink.eventList {
		if sink.eventList[i].Seq != int64(i+1) {
			t.Fatalf("seq 应单调递增：%+v", sink.eventList)
		}
	}

	// 环节10：历史全量注入。条数一条不删；单条超长只保留首尾并标注省略，不改写原消息。
	messages := []domain.ChatMessageDO{
		chatMessageOf("MSG_1", domain.ChatRoleUser, "一"),
		chatMessageOf("MSG_2", domain.ChatRoleAssistant, "二"),
		chatMessageOf("MSG_3", domain.ChatRoleUser, "三"),
	}
	if injected, condensedCount := condenseHistory(messages); len(injected) != 3 || condensedCount != 0 {
		t.Fatalf("短历史应全量原样注入：%v", injected)
	}
	longList := []domain.ChatMessageDO{
		chatMessageOf("MSG_1", domain.ChatRoleUser, strings.Repeat("甲", 5000)),
		chatMessageOf("MSG_2", domain.ChatRoleAssistant, "短回答"),
	}
	injected, condensedCount := condenseHistory(longList)
	if len(injected) != 2 || condensedCount != 1 {
		t.Fatalf("只应收敛超长的那一条：%d, %d", len(injected), condensedCount)
	}
	if !strings.HasPrefix(injected[0].ContentText, "甲甲") || !strings.Contains(injected[0].ContentText, "此处省略") {
		t.Fatalf("超长正文应保留首尾并标注省略：%q", injected[0].ContentText)
	}
	if longList[0].ContentText != strings.Repeat("甲", 5000) {
		t.Fatal("收敛不得改写原消息")
	}

	// 环节11：归档全量。逐条编号并保留角色、工具标签与时间。
	archiveList := make([]ai.ArchiveMessage, 0, 6)
	for i := range 6 {
		archiveList = append(archiveList, ai.ArchiveMessage{
			Seq: i + 1, RoleCode: domain.ChatRoleUser, ContentText: "内容",
			CreatedAt: "2026-11-25T10:00:00+08:00",
		})
	}
	archiveList[1].RoleCode = domain.ChatRoleAssistant
	archiveList[2].ToolCodeCSV = "chapter_check"
	archiveText := ai.ArchiveHistory(archiveList, ai.ArchiveConfig{WithHeader: true})
	for _, want := range []string{"共 6 条", "作者", "AI", "［工具：chapter_check］", "2026-11-25T10:00:00+08:00", strconv.Itoa(6) + ". "} {
		if !strings.Contains(archiveText, want) {
			t.Fatalf("归档缺少 %q：%q", want, archiveText)
		}
	}
	if ai.ArchiveHistory(nil, ai.ArchiveConfig{}) != "" {
		t.Fatal("空历史应返回空串")
	}
}

// TestPromptAssetChain 覆盖提示词资产从播种、下线清理到身份兜底的完整链路。
func TestPromptAssetChain(t *testing.T) {
	codeSet := ai.BuiltinCommandCodeSet()

	// 环节1：现行任务提示词一律保留，旧身份提示词与清单外编码一律清理。
	// 内置身份提示词即使编码与任务同名（种类不同）也必须清理，否则库里残留点不动的僵尸条目。
	for _, command := range ai.BuiltinCommandPrompts() {
		live := &domain.PromptDO{PromptCode: command.PromptCode, PromptKindCode: domain.PromptKindCommand}
		if isRetiredBuiltin(live, codeSet) {
			t.Fatalf("现行任务提示词被误判为下线：%s", command.PromptCode)
		}
	}
	for _, retired := range []*domain.PromptDO{
		{PromptCode: "novelist", PromptKindCode: domain.PromptKindSystem},
		{PromptCode: "polish", PromptKindCode: domain.PromptKindSystem},
		{PromptCode: "outline_v0", PromptKindCode: domain.PromptKindCommand},
	} {
		if !isRetiredBuiltin(retired, codeSet) {
			t.Fatalf("旧内置提示词未被清理：%s/%s", retired.PromptCode, retired.PromptKindCode)
		}
	}

	// 环节2：身份提示词兜底。库内没有、查询失败、正文空白三种情况都回退内置人格。
	if got := pickSystemPromptText(nil, nil); got != ai.BaseSystemPrompt {
		t.Fatalf("无库内身份提示词应回退 BaseSystemPrompt：%q", got)
	}
	if got := pickSystemPromptText(nil, errTestQuery); got != ai.BaseSystemPrompt {
		t.Fatalf("查询失败应回退 BaseSystemPrompt：%q", got)
	}
	if got := pickSystemPromptText(&domain.PromptDO{PromptText: "   "}, nil); got != ai.BaseSystemPrompt {
		t.Fatalf("空正文应回退 BaseSystemPrompt：%q", got)
	}
	custom := &domain.PromptDO{PromptText: "你是一位冷峻风格的作者。"}
	if got := pickSystemPromptText(custom, nil); got != custom.PromptText {
		t.Fatalf("应使用库内身份提示词：%q", got)
	}

	// 环节3：走真实服务入口验证兜底不被错误或缺失编码打断。
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: "host=127.0.0.1 port=1 user=x dbname=x"}), &gorm.Config{
		DryRun: true, DisableAutomaticPing: true, Logger: logger.Discard,
	})
	if err != nil {
		t.Fatalf("打开 DryRun 数据库失败：%v", err)
	}
	promptService := NewPromptService(repo.NewPromptRepo(db), nil)
	if got := promptService.SystemPromptOf(context.Background(), "", ""); got != ai.BaseSystemPrompt {
		t.Fatalf("库内无身份提示词时应回退 BaseSystemPrompt：%q", got)
	}
	if got := promptService.SystemPromptOf(context.Background(), "", "not_exists"); got != ai.BaseSystemPrompt {
		t.Fatalf("显式编码解析失败时应回退 BaseSystemPrompt：%q", got)
	}
}

// searchHit 构造检索命中。
func searchHit(chunkULID string) domain.KnowledgeChunkVO {
	return domain.KnowledgeChunkVO{ChunkULID: chunkULID, ChunkText: chunkULID}
}

// TestKnowledgeRetrievalChain 覆盖一次检索从原文到排序结果，以及启动时的索引迁移。
func TestKnowledgeRetrievalChain(t *testing.T) {
	// 环节1：切片。重叠窗口保留上下文，非法 overlap 收敛防死循环，空白不产出切片。
	if chunks := chunkText("   \n  ", 100, 10); len(chunks) != 0 {
		t.Fatalf("空白文本不应产出切片：%v", chunks)
	}
	chunks := chunkText("abcdefghijklmnopqrstuvwxy", 10, 3)
	want := []string{"abcdefghij", "hijklmnopq", "opqrstuvwx", "vwxy"}
	if len(chunks) != len(want) {
		t.Fatalf("切片数 = %d，want %d：%v", len(chunks), len(want), chunks)
	}
	for i := range want {
		if chunks[i] != want[i] {
			t.Fatalf("切片[%d] = %q，want %q", i, chunks[i], want[i])
		}
	}
	if chunks := chunkText(strings.Repeat("x", 10), 4, 99); len(chunks) < 3 {
		t.Fatalf("overlap ≥ chunkSize 应收敛：%v", chunks)
	}

	// 环节2：查询词抽取。CJK 切 2-gram，拉丁词去重去标点。
	if terms := strings.Join(extractQueryTerms("主角的名字与命运"), ","); !strings.Contains(terms, "主角") || !strings.Contains(terms, "名字") {
		t.Fatalf("CJK 应切为 2-gram：%v", terms)
	}
	if latin := extractQueryTerms("Hello, world! hello"); len(latin) != 2 || latin[0] != "hello" || latin[1] != "world" {
		t.Fatalf("拉丁词应去重去标点：%v", latin)
	}

	// 环节3：RRF 双通道融合。跨通道命中累加得分并标 hybrid，单通道按 1/(60+rank) 降序，TopK 截断。
	results := fuseSearchResults(
		[]domain.KnowledgeChunkVO{searchHit("T1"), searchHit("T2")},
		[]domain.KnowledgeChunkVO{searchHit("T2"), searchHit("T3")}, 2,
	)
	if wantScore := 1.0/62.0 + 1.0/61.0; len(results) != 2 || results[0].ChunkULID != "T2" ||
		math.Abs(results[0].ScoreValue-wantScore) > 1e-12 || results[0].SourceMode != domain.SearchModeHybrid ||
		results[1].ChunkULID != "T1" || results[1].SourceMode != "term" {
		t.Fatalf("跨通道融合错误：%+v", results)
	}
	if results = fuseSearchResults([]domain.KnowledgeChunkVO{searchHit("T1"), searchHit("T2"), searchHit("T3")}, nil, 2); len(results) != 2 ||
		results[0].ChunkULID != "T1" || results[1].ChunkULID != "T2" {
		t.Fatalf("单通道排序错误：%+v", results)
	}

	// 环节4：重排解析。合法结果重排并补齐尾部；重复、越界、非 JSON、代码围栏一律失败降级。
	allowed := []string{"C1", "C2", "C3"}
	if ids, err := ai.ParseRerankIDs(`{"ids":["C2","C1"]}`, allowed); err != nil || len(ids) != 3 || ids[0] != "C2" || ids[2] != "C3" {
		t.Fatalf("重排应重排并补齐尾部：%v, err=%v", ids, err)
	}
	for _, bad := range []string{`{"ids":["C1","C1"]}`, `{"ids":["C9"]}`, "not json", "```json {\"ids\":[]} ```"} {
		if _, err := ai.ParseRerankIDs(bad, allowed); err == nil {
			t.Fatalf("非法重排结果应报错：%q", bad)
		}
	}

	// 环节5：索引结构迁移。旧中文 ngram 结构启动时重建并回灌一次，新结构不重建。
	var queries []string
	legacy := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.FormValue("query")
		queries = append(queries, query)
		switch {
		case strings.HasPrefix(query, "SHOW CREATE TABLE"):
			if legacy {
				_, _ = w.Write([]byte(`[{"Create Table":"min_infix_len='3' morphology='none'"}]`))
			} else {
				_, _ = w.Write([]byte(`[{"Create Table":"ngram_len='1' ngram_chars='cjk'"}]`))
			}
		case strings.HasPrefix(query, "DROP TABLE"):
			legacy = false
			_, _ = w.Write([]byte(`[{"total":0}]`))
		default:
			_, _ = w.Write([]byte(`[{"total":0}]`))
		}
	}))
	defer server.Close()
	client := infra.NewManticore(&infra.ManticoreConfig{BaseURL: server.URL})

	rebuilt, err := ensureManticoreSchema(context.Background(), client, "nw_chunks")
	if err != nil || !rebuilt {
		t.Fatalf("legacy 表应重建：rebuilt=%v err=%v", rebuilt, err)
	}
	if len(queries) != 4 || !strings.HasPrefix(queries[1], "SHOW CREATE TABLE") ||
		!strings.HasPrefix(queries[2], "DROP TABLE") || !strings.Contains(queries[3], "ngram_len='1'") {
		t.Fatalf("迁移语句序列错误：%v", queries)
	}
	if rebuilt, err := ensureManticoreSchema(context.Background(), client, "nw_chunks"); err != nil || rebuilt {
		t.Fatalf("新结构不应重建：rebuilt=%v err=%v", rebuilt, err)
	}
}
