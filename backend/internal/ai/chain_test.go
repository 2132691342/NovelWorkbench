// AI 出厂资产与模型网关的链路回归：提示词/人格资产 → 开书方案解析 → 模型实例与用量记账。
// 资产编码是前端入口与工作流步骤的硬契约；网关缓存键漏维度会换密钥后复用旧实例，
// 用量记错会让统计出现伪数据。

package ai

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// builtinCommandCodeMap 内置任务编码：流程编码 → 该流程的两条任务编码。
var builtinCommandCodeMap = map[string][]string{
	"market":      {"topic_eval", "book_package"},
	"plan":        {"outline", "chapter_plan"},
	"character":   {"character_card", "world_rule"},
	"draft":       {"chapter", "continue"},
	"revise":      {"polish", "deai"},
	"check":       {"review", "summary"},
	"deconstruct": {"deconstruct_chapter", "deconstruct_opening"},
	"breakdown":   {"breakdown_character", "breakdown_structure", "breakdown_style", "breakdown_craft", "breakdown_worldview", "breakdown_overall"},
	"adapt":       {"to_short_drama", "to_storyboard"},
}

// TestBuiltinAssetChain 覆盖出厂资产从定义到可播种、可解析的完整链路。
func TestBuiltinAssetChain(t *testing.T) {
	commandList := BuiltinCommandPrompts()

	// 环节1：编码契约。流程与任务编码被前端入口与工作流步骤引用，改名即失效。
	codeSet := map[string]bool{}
	for flowCode, commandCodes := range builtinCommandCodeMap {
		if DomainNameOf(flowCode) == "" {
			t.Fatalf("流程编码 %s 无法反查名称", flowCode)
		}
		for _, commandCode := range commandCodes {
			if codeSet[commandCode] {
				t.Fatalf("提示词编码重复：%s", commandCode)
			}
			codeSet[commandCode] = true
		}
	}
	if len(commandList) != len(codeSet) {
		t.Fatalf("内置任务提示词应为 %d 条，实际 %d", len(codeSet), len(commandList))
	}
	for _, command := range commandList {
		if !codeSet[command.PromptCode] {
			t.Fatalf("出现未登记的编码：%s", command.PromptCode)
		}
		flowCode, _ := BuiltinDomainOf(command.PromptCode)
		if !containsString(builtinCommandCodeMap[flowCode], command.PromptCode) {
			t.Fatalf("编码 %s 归属流程 %s 不匹配", command.PromptCode, flowCode)
		}
	}
	// 下线集合与现行清单同源，否则清理逻辑会误删正在使用的提示词。
	for code := range BuiltinCommandCodeSet() {
		if !codeSet[code] {
			t.Fatalf("下线集合含未知编码：%s", code)
		}
	}

	// 环节2：任务块结构。每份只讲「这一单活怎么干」，必须声明输入与输出格式，占位符必须已登记。
	for _, command := range commandList {
		for _, section := range []string{"【输入】", "【输出格式】"} {
			if !strings.Contains(command.PromptText, section) {
				t.Fatalf("提示词 %s 缺少段落 %s", command.PromptCode, section)
			}
		}
		if unknown := TemplatePlaceholders(command.PromptText, BuiltinPlaceholders); len(unknown) > 0 {
			t.Fatalf("提示词 %s 使用了未登记的占位符：%v", command.PromptCode, unknown)
		}
	}

	// 环节3：人格兜底。文风与禁则收敛在这里，缺失会让精简后的任务提示词失去约束。
	if strings.TrimSpace(BaseSystemPrompt) == "" {
		t.Fatal("BaseSystemPrompt 不能为空")
	}
	for _, ruleText := range []string{"不写定性", "对称排比", "万能词", "章末", "能力边界"} {
		if !strings.Contains(BaseSystemPrompt, ruleText) {
			t.Fatalf("BaseSystemPrompt 缺少关键规则：%s", ruleText)
		}
	}
	if !strings.Contains(ComposeSystemPrompt("", "冷峻"), BaseSystemPrompt) {
		t.Fatal("无身份提示词时应回退到 BaseSystemPrompt")
	}

	// 环节4：开书方案解析。模型常在 JSON 外包解释文字或代码围栏，必须仍能取出完整结构。
	content := "方案如下：\n```json\n" +
		`{"project_name":"长夜行","genre_code":"fantasy","selling_point_text":"废柴弟子三年筑基","synopsis_text":"简介","style_text":"冷峻",
"volume_list":[{"volume_name":"第一卷","summary_text":"入门","chapter_list":[{"chapter_name":"第一章 钥匙","summary_text":"捡到小瓶"}]}],
"character_list":[{"character_name":"韩立","role_type_code":"protagonist","personality_text":"谨慎","goal_text":"筑基","background_text":"外门弟子"}],
"lore_list":[{"lore_name":"催熟小瓶","lore_type_code":"rule","content_text":"规则/边界/代价"}]}` +
		"\n```\n希望有帮助。"
	plan, err := ParseBootstrapPlan(content)
	if err != nil {
		t.Fatalf("解析失败：%v", err)
	}
	if plan.ProjectName != "长夜行" || len(plan.VolumeList) != 1 || len(plan.VolumeList[0].ChapterList) != 1 ||
		plan.VolumeList[0].ChapterList[0].ChapterName != "第一章 钥匙" ||
		len(plan.CharacterList) != 1 || len(plan.LoreList) != 1 {
		t.Fatalf("解析结果不符：%+v", plan)
	}
	for name, bad := range map[string]string{
		"无 JSON":  "抱歉，我无法完成。",
		"缺书名":     `{"project_name":"","volume_list":[{"volume_name":"第一卷","chapter_list":[]}]}`,
		"缺卷章结构":   `{"project_name":"长夜行","volume_list":[]}`,
		"非法 JSON": `{"project_name":"长夜行","volume_list":[}`,
	} {
		if _, err := ParseBootstrapPlan(bad); err == nil {
			t.Fatalf("%s：期望解析失败，实际成功", name)
		}
	}
}

// containsString 判断列表是否包含指定值。
func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// fakeRecorder 收集用量记录（不连库）。
type fakeRecorder struct{ records []UsageRecord }

// RecordUsage 记录一次上报。
func (r *fakeRecorder) RecordUsage(_ context.Context, record UsageRecord) {
	r.records = append(r.records, record)
}

// fakeChatModel 可控的对话模型：分别给出流式分片与非流式回复。
type fakeChatModel struct {
	chunks []*schema.Message
	reply  *schema.Message
	reader *schema.StreamReader[*schema.Message]
}

// Generate 返回预置的非流式回复。
func (f *fakeChatModel) Generate(_ context.Context, _ []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	return f.reply, nil
}

// Stream 返回预置的流。
func (f *fakeChatModel) Stream(_ context.Context, _ []*schema.Message, _ ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	if f.reader != nil {
		return f.reader, nil
	}
	return schema.StreamReaderFromArray(f.chunks), nil
}

// chunkWithUsage 构造带用量元信息的分片。
func chunkWithUsage(content string, promptTokens, completionTokens int) *schema.Message {
	return &schema.Message{
		Role:    schema.Assistant,
		Content: content,
		ResponseMeta: &schema.ResponseMeta{Usage: &schema.TokenUsage{
			PromptTokens: promptTokens, CompletionTokens: completionTokens,
			TotalTokens: promptTokens + completionTokens,
		}},
	}
}

// consumeStream 模拟调用方读完整条流并汇总用量。
func consumeStream(t *testing.T, stream *schema.StreamReader[*schema.Message]) (StreamUsage, error) {
	t.Helper()
	defer stream.Close()
	var usage StreamUsage
	for {
		chunk, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return usage, nil
		}
		if err != nil {
			return usage, err
		}
		usage.Add(chunk)
	}
}

// TestModelGatewayChain 覆盖模型网关的实例构造与用量记账。
func TestModelGatewayChain(t *testing.T) {
	// 环节1：缓存键。任一配置变化都必须换键，否则换密钥后继续复用旧实例。
	base := ProviderSpec{
		ProviderULID: "PRV_1", ProtocolCode: ProtocolOpenAI, BaseURL: "https://gw.example.com",
		APIKey: "key-a", ChatModelName: "m1", Temperature: 0.7, MaxTokens: 2048, Timeout: 120 * time.Second,
	}
	for _, mutate := range []func(spec *ProviderSpec){
		func(spec *ProviderSpec) { spec.APIKey = "key-b" },
		func(spec *ProviderSpec) { spec.ProtocolCode = ProtocolAnthropic },
		func(spec *ProviderSpec) { spec.BaseURL = "https://gw2.example.com" },
		func(spec *ProviderSpec) { spec.ChatModelName = "m2" },
		func(spec *ProviderSpec) { spec.Temperature = 0.9 },
		func(spec *ProviderSpec) { spec.MaxTokens = 4096 },
		func(spec *ProviderSpec) { spec.Timeout = 60 * time.Second },
	} {
		changed := base
		mutate(&changed)
		if base.cacheKey() == changed.cacheKey() {
			t.Fatalf("配置变更后缓存键未变化，实例会被错误复用：%+v", changed)
		}
	}

	// 环节2：流式成功只记一条用量，取流阶段不记。
	spec := ProviderSpec{ProviderULID: "PRV_1", ProviderName: "测试供应商", ChatModelName: "m1"}
	recorder := &fakeRecorder{}
	aiClient := NewClient()
	aiClient.SetUsageRecorder(recorder)
	stream, err := aiClient.streamWith(context.Background(), spec, &fakeChatModel{chunks: []*schema.Message{
		{Role: schema.Assistant, Content: "你好"},
		chunkWithUsage("", 2214, 14),
	}}, nil)
	if err != nil {
		t.Fatalf("取流失败：%v", err)
	}
	if len(recorder.records) != 0 {
		t.Fatalf("取流阶段不应产生用量记录，实际 %d 条", len(recorder.records))
	}
	usage, err := consumeStream(t, stream)
	if err != nil {
		t.Fatalf("读流失败：%v", err)
	}
	aiClient.RecordStreamUsage(spec, usage.TokenUsage(), 1500*time.Millisecond)
	if len(recorder.records) != 1 || recorder.records[0].PromptTokens != 2214 || recorder.records[0].CompletionTokens != 14 {
		t.Fatalf("流式调用应恰好 1 条带 token 的用量记录：%+v", recorder.records)
	}

	// 环节3：流式失败仍记一次，标记失败且用量未知。
	failRecorder := &fakeRecorder{}
	failClient := NewClient()
	failClient.SetUsageRecorder(failRecorder)
	reader, writer := schema.Pipe[*schema.Message](1)
	streamErr := errors.New("网关断开")
	go func() {
		defer writer.Close()
		writer.Send(nil, streamErr)
	}()
	failStream, err := failClient.streamWith(context.Background(), spec, &fakeChatModel{reader: reader}, nil)
	if err != nil {
		t.Fatalf("取流失败：%v", err)
	}
	failUsage, recvErr := consumeStream(t, failStream)
	if !errors.Is(recvErr, streamErr) {
		t.Fatalf("应读到流错误，实际 %v", recvErr)
	}
	failClient.RecordStreamFailure(spec, failUsage.TokenUsage(), 800*time.Millisecond)
	if len(failRecorder.records) != 1 || failRecorder.records[0].SuccessFlag || failRecorder.records[0].UsageKnownFlag {
		t.Fatalf("失败调用应记一条失败且用量未知：%+v", failRecorder.records)
	}

	// 环节4：非流式成功同样只记一条；分片用量取各分片最大值，全程无用量返回 nil。
	genRecorder := &fakeRecorder{}
	genClient := NewClient()
	genClient.SetUsageRecorder(genRecorder)
	if _, err := genClient.generateWith(context.Background(), spec, &fakeChatModel{reply: chunkWithUsage("正文", 100, 20)}, nil); err != nil {
		t.Fatalf("非流式调用失败：%v", err)
	}
	if len(genRecorder.records) != 1 || genRecorder.records[0].PromptTokens != 100 {
		t.Fatalf("非流式调用应恰好 1 条用量记录：%+v", genRecorder.records)
	}
	var aggregate StreamUsage
	aggregate.Add(nil)
	if aggregate.TokenUsage() != nil {
		t.Fatal("全程无用量时应返回 nil，交由调用方按未知用量上报")
	}
	aggregate.Add(chunkWithUsage("a", 10, 1))
	aggregate.Add(chunkWithUsage("b", 10, 5))
	if aggregated := aggregate.TokenUsage(); aggregated == nil || aggregated.CompletionTokens != 5 {
		t.Fatalf("分片用量汇总应取最大值：%+v", aggregated)
	}
}
