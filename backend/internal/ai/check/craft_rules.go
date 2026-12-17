// 本文件实现可量化工艺规则库：把网文写作的密度、节奏与红线规则做成公开可版本化的规则定义，
// 供章节体检给出可解释的扣分依据，并支持通过应用配置覆盖阈值。

package check

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// RuleVersion 规则库版本号（规则文件变更时递增，体检报告可追溯到版本）。
const RuleVersion = "2026.12"

// RuleThreshold 单条工艺规则阈值定义（可被应用配置覆盖）。
type RuleThreshold struct {
	RuleCode     string  `json:"rule_code"`     // 规则编码（稳定标识）
	RuleName     string  `json:"rule_name"`     // 规则名称
	ThresholdVal float64 `json:"threshold_val"` // 阈值数值
	UnitText     string  `json:"unit_text"`     // 单位说明
	LevelCode    string  `json:"level_code"`    // 超限级别：block/warn/info
	ExplainText  string  `json:"explain_text"`  // 规则解释（为什么这样定）
}

// RuleSet 规则库快照（内置默认值 + 覆盖值）。
type RuleSet struct {
	VersionText string          // 规则库版本
	RuleList    []RuleThreshold // 全部规则
}

// defaultRuleList 内置工艺规则默认阈值（可被 app_settings 的 craft_rule_* 覆盖）。
var defaultRuleList = []RuleThreshold{
	{RuleCode: "hook_interval_words", RuleName: "钩子间隔", ThresholdVal: 500, UnitText: "字", LevelCode: "warn",
		ExplainText: "每 500 字至少出现一个小钩子，防止读者滑走"},
	{RuleCode: "thrill_interval_words", RuleName: "爽点间隔", ThresholdVal: 300, UnitText: "字", LevelCode: "warn",
		ExplainText: "每 300 字安排一次小爽点或情绪释放"},
	{RuleCode: "suspense_interval_words", RuleName: "悬念间隔", ThresholdVal: 1200, UnitText: "字", LevelCode: "info",
		ExplainText: "每 1000-1500 字留一个悬念，取中值 1200 作为体检阈值"},
	{RuleCode: "paragraph_min_runes", RuleName: "叙事段下限", ThresholdVal: 40, UnitText: "字", LevelCode: "info",
		ExplainText: "叙事段 40-120 字，过短段落密集会让节奏碎片化"},
	{RuleCode: "paragraph_max_runes", RuleName: "叙事段上限", ThresholdVal: 120, UnitText: "字", LevelCode: "info",
		ExplainText: "叙事段超过 120 字读者会跳行"},
	{RuleCode: "surprise_word_per_words", RuleName: "惊喜词密度", ThresholdVal: 3000, UnitText: "字/次", LevelCode: "warn",
		ExplainText: "惊喜词每 3000 字不超过 1 次，避免廉价刺激"},
	{RuleCode: "golden_action_words", RuleName: "黄金三章动作红线", ThresholdVal: 200, UnitText: "字", LevelCode: "warn",
		ExplainText: "开篇 200 字内必须出现第一个动作"},
	{RuleCode: "golden_hook_words", RuleName: "黄金三章钩子红线", ThresholdVal: 300, UnitText: "字", LevelCode: "warn",
		ExplainText: "开篇 300 字内必须出现第一个钩子"},
	{RuleCode: "golden_conflict_words", RuleName: "黄金三章冲突红线", ThresholdVal: 800, UnitText: "字", LevelCode: "warn",
		ExplainText: "开篇 800 字内必须出现第一处冲突"},
	{RuleCode: "breakpoint_percent", RuleName: "断章位置", ThresholdVal: 80, UnitText: "%", LevelCode: "info",
		ExplainText: "80% 章节在情绪高点或悬念处断章"},
	{RuleCode: "dialogue_ratio_min", RuleName: "对白占比下限", ThresholdVal: 0.25, UnitText: "比例", LevelCode: "info",
		ExplainText: "对白占比 25% 以上为快节奏线"},
}

// ruleAliasMap 规则编码 → 应用配置键（setting_key）映射。
var ruleAliasMap = map[string]string{
	"hook_interval_words":     "craft_rule_hook_interval_words",
	"thrill_interval_words":   "craft_rule_thrill_interval_words",
	"suspense_interval_words": "craft_rule_suspense_interval_words",
	"paragraph_min_runes":     "craft_rule_paragraph_min_runes",
	"paragraph_max_runes":     "craft_rule_paragraph_max_runes",
	"surprise_word_per_words": "craft_rule_surprise_word_per_words",
	"golden_action_words":     "craft_rule_golden_action_words",
	"golden_hook_words":       "craft_rule_golden_hook_words",
	"golden_conflict_words":   "craft_rule_golden_conflict_words",
	"breakpoint_percent":      "craft_rule_breakpoint_percent",
	"dialogue_ratio_min":      "craft_rule_dialogue_ratio_percent",
}

// BuiltinRuleList 返回内置工艺规则默认值（只读副本，供设置页展示与测试断言）。
func BuiltinRuleList() []RuleThreshold {
	rules := make([]RuleThreshold, len(defaultRuleList))
	copy(rules, defaultRuleList)
	return rules
}

// RuleSettingKey 返回规则编码对应的应用配置键（不存在返回空串）。
func RuleSettingKey(ruleCode string) string {
	return ruleAliasMap[ruleCode]
}

// RuleOf 按编码取规则定义（不存在返回零值）。
func RuleOf(ruleCode string) RuleThreshold {
	for i := range defaultRuleList {
		if defaultRuleList[i].RuleCode == ruleCode {
			return defaultRuleList[i]
		}
	}
	return RuleThreshold{}
}

// ApplyRuleOverrides 用配置覆盖值构造规则库快照（覆盖值为非空数字字符串，非法值忽略）。
func ApplyRuleOverrides(overrideMap map[string]string) RuleSet {
	ruleSet := RuleSet{VersionText: RuleVersion, RuleList: make([]RuleThreshold, len(defaultRuleList))}
	copy(ruleSet.RuleList, defaultRuleList)
	for i := range ruleSet.RuleList {
		settingKey := ruleAliasMap[ruleSet.RuleList[i].RuleCode]
		rawValue, ok := overrideMap[settingKey]
		if !ok || strings.TrimSpace(rawValue) == "" {
			continue
		}
		parsed, err := strconv.ParseFloat(strings.TrimSpace(rawValue), 64)
		if err != nil || parsed <= 0 {
			continue
		}
		// 对白占比配置以百分数（如 25）存储，规则内部按比例（0.25）计算
		if ruleSet.RuleList[i].RuleCode == "dialogue_ratio_min" && parsed > 1 {
			parsed = parsed / 100
		}
		ruleSet.RuleList[i].ThresholdVal = parsed
	}
	return ruleSet
}

// DefaultRuleSet 返回内置默认规则库快照（未加载外部覆盖时的兜底）。
func DefaultRuleSet() RuleSet {
	return RuleSet{VersionText: RuleVersion, RuleList: BuiltinRuleList()}
}

// AnalyzeWithRules 在基础体检之上叠加工艺规则评估：规则命中以 info/warn 追加为问题，
// 分数与结论按同一口径重算，保证「分数有据可依、可解释」。
func AnalyzeWithRules(contentText string, ruleSet RuleSet) Report {
	report := Analyze(contentText)
	if report.WordCount == 0 {
		return report
	}
	hitList := EvaluateCraftRules(contentText, ruleSet)
	for i := range hitList {
		if !hitList[i].HitFlag {
			continue
		}
		rule := RuleOf(hitList[i].RuleCode)
		report.IssueList = append(report.IssueList, Issue{
			IssueCode: "rule_" + hitList[i].RuleCode,
			LevelCode: rule.LevelCode,
			TitleText: "工艺规则：" + hitList[i].RuleName,
			DetailText: hitList[i].ExplainText + "（阈值 " + formatRuleNumber(hitList[i].ThresholdVal) +
				"，实际 " + formatRuleNumber(hitList[i].ActualVal) + "）",
			HitCount: 1,
		})
	}
	report.ScoreValue = scoreOf(report)
	report.VerdictCode = verdictOf(report)
	return report
}

// formatRuleNumber 规则数值格式化（整数不带小数点，比例保留两位）。
func formatRuleNumber(value float64) string {
	if value == float64(int64(value)) {
		return strconv.FormatInt(int64(value), 10)
	}
	return strconv.FormatFloat(value, 'f', 2, 64)
}

// ThresholdOf 在规则库快照中按编码取阈值（找不到回退内置默认值）。
func (r RuleSet) ThresholdOf(ruleCode string) float64 {
	for i := range r.RuleList {
		if r.RuleList[i].RuleCode == ruleCode {
			return r.RuleList[i].ThresholdVal
		}
	}
	return RuleOf(ruleCode).ThresholdVal
}

// RuleHit 一条工艺规则命中结果（供体检报告展示依据）。
type RuleHit struct {
	RuleCode     string  `json:"rule_code"`     // 规则编码
	RuleName     string  `json:"rule_name"`     // 规则名称
	ThresholdVal float64 `json:"threshold_val"` // 阈值
	ActualVal    float64 `json:"actual_val"`    // 实际值
	HitFlag      bool    `json:"hit_flag"`      // 是否超限
	ExplainText  string  `json:"explain_text"`  // 规则解释
}

// EvaluateCraftRules 用规则库评估正文的工艺指标（纯函数，返回全部规则命中情况）。
func EvaluateCraftRules(contentText string, ruleSet RuleSet) []RuleHit {
	text := strings.TrimSpace(contentText)
	runes := []rune(text)
	wordCount := countWords(text)
	hitList := make([]RuleHit, 0, len(ruleSet.RuleList))
	if len(runes) == 0 || wordCount == 0 {
		return hitList
	}
	paragraphList := splitParagraphs(text)
	// 每个规则的实际值按文档口径计算
	hookCount := countHookMarks(text)
	thrillCount := countThrillWords(text)
	surpriseCount := countSurpriseWords(text)
	actualMap := map[string]float64{
		"hook_interval_words":     intervalWords(int(wordCount), hookCount),
		"thrill_interval_words":   intervalWords(int(wordCount), thrillCount),
		"suspense_interval_words": intervalWords(int(wordCount), countSuspenseMarks(text)),
		"paragraph_min_runes":     minParagraphRunes(paragraphList),
		"paragraph_max_runes":     maxParagraphRunes(paragraphList),
		"surprise_word_per_words": intervalWords(int(wordCount), surpriseCount),
		"golden_action_words":     firstActionOffset(runes),
		"golden_hook_words":       firstHookOffset(runes),
		"golden_conflict_words":   firstConflictOffset(runes),
		"breakpoint_percent":      tailHookPositionPercent(runes),
		"dialogue_ratio_min":      dialogueRatio(paragraphList),
	}
	for i := range ruleSet.RuleList {
		rule := ruleSet.RuleList[i]
		actualVal := actualMap[rule.RuleCode]
		hitFlag := ruleExceeded(rule, actualVal, wordCount)
		hitList = append(hitList, RuleHit{
			RuleCode: rule.RuleCode, RuleName: rule.RuleName, ThresholdVal: rule.ThresholdVal,
			ActualVal: actualVal, HitFlag: hitFlag, ExplainText: rule.ExplainText,
		})
	}
	return hitList
}

// ruleExceeded 判断实际值是否超出规则阈值（方向按规则语义决定）。
func ruleExceeded(rule RuleThreshold, actualVal float64, wordCount int64) bool {
	switch rule.RuleCode {
	case "hook_interval_words", "thrill_interval_words", "suspense_interval_words", "surprise_word_per_words":
		// 间隔类：间隔大于阈值即超限（实际值为 0 表示没有命中，不判超限）
		return actualVal > 0 && actualVal > rule.ThresholdVal
	case "paragraph_min_runes":
		return actualVal > 0 && actualVal < rule.ThresholdVal
	case "paragraph_max_runes":
		return actualVal > rule.ThresholdVal
	case "golden_action_words", "golden_hook_words", "golden_conflict_words":
		// 开篇红线：只有章节足够长（>阈值）时才检查首次出现位置是否超出阈值
		return wordCount > int64(rule.ThresholdVal) && (actualVal < 0 || actualVal > rule.ThresholdVal)
	case "breakpoint_percent":
		return actualVal > 0 && actualVal < rule.ThresholdVal
	case "dialogue_ratio_min":
		return actualVal < rule.ThresholdVal
	default:
		return false
	}
}

// intervalWords 计算平均间隔字数（count 为 0 返回 0）。
func intervalWords(wordCount, count int) float64 {
	if count <= 0 || wordCount <= 0 {
		return 0
	}
	return float64(wordCount) / float64(count)
}

// countHookMarks 统计钩子标记（问号、感叹号、省略号）。
func countHookMarks(text string) int {
	return strings.Count(text, "？") + strings.Count(text, "?") + strings.Count(text, "！") +
		strings.Count(text, "!") + strings.Count(text, "……") + strings.Count(text, "...")
}

// countSuspenseMarks 统计悬念标记（问号与省略号）。
func countSuspenseMarks(text string) int {
	return strings.Count(text, "？") + strings.Count(text, "?") + strings.Count(text, "……") +
		strings.Count(text, "...")
}

// thrillWordList 爽点触发词（满足感、逆转、打脸类）。
var thrillWordList = []string{"终于", "竟然", "居然", "反转", "打脸", "翻身", "赢了", "破了", "成功", "突破", "碾压", "拿下", "到手"}

// surpriseWordList 惊喜词（廉价刺激类）。
var surpriseWordList = []string{"震惊", "骇然", "不可思议", "难以置信", "目瞪口呆", "惊呆"}

// countThrillWords 统计爽点触发词出现次数。
func countThrillWords(text string) int {
	return totalHits(countOccurrences(text, thrillWordList))
}

// countSurpriseWords 统计惊喜词出现次数。
func countSurpriseWords(text string) int {
	return totalHits(countOccurrences(text, surpriseWordList))
}

// minParagraphRunes 最短段落字数（无段落返回 0）。
func minParagraphRunes(paragraphList []string) float64 {
	if len(paragraphList) == 0 {
		return 0
	}
	minLen := len([]rune(paragraphList[0]))
	for _, paragraph := range paragraphList[1:] {
		if length := len([]rune(paragraph)); length < minLen {
			minLen = length
		}
	}
	return float64(minLen)
}

// maxParagraphRunes 最长段落字数（无段落返回 0）。
func maxParagraphRunes(paragraphList []string) float64 {
	maxLen := 0
	for _, paragraph := range paragraphList {
		if length := len([]rune(paragraph)); length > maxLen {
			maxLen = length
		}
	}
	return float64(maxLen)
}

// firstActionOffset 第一个动作/动词出现的字符偏移（找不到返回 -1）。
func firstActionOffset(runes []rune) float64 {
	for i := 0; i < len(runes); i++ {
		for _, word := range actionWordList {
			wordRunes := []rune(word)
			if i+len(wordRunes) <= len(runes) && string(runes[i:i+len(wordRunes)]) == word {
				return float64(i)
			}
		}
	}
	return -1
}

// actionWordList 动作提示词（开篇红线检测用）。
var actionWordList = []string{"推", "拉", "抓", "握", "跑", "跳", "喊", "砸", "踢", "冲", "摔", "拔", "刺", "挥", "撞", "踹", "夺", "抢", "按", "掀", "劈", "砍", "爬", "翻", "扔"}

// firstHookOffset 第一个钩子标点出现的字符偏移（找不到返回 -1）。
func firstHookOffset(runes []rune) float64 {
	for i, runeValue := range runes {
		if strings.ContainsRune("？?！!…", runeValue) {
			return float64(i)
		}
	}
	return -1
}

// conflictWordList 冲突提示词（对抗、威胁、矛盾类）。
var conflictWordList = []string{"不", "别", "滚", "杀", "抢", "夺", "打", "骂", "吵", "威胁", "逼", "拒绝", "反对", "争", "斗", "敌"}

// firstConflictOffset 第一处冲突词出现的字符偏移（找不到返回 -1）。
func firstConflictOffset(runes []rune) float64 {
	for i := 0; i < len(runes); i++ {
		for _, word := range conflictWordList {
			wordRunes := []rune(word)
			if i+len(wordRunes) <= len(runes) && string(runes[i:i+len(wordRunes)]) == word {
				return float64(i)
			}
		}
	}
	return -1
}

// tailHookPositionPercent 章末钩子在正文中的百分比位置（有钩子返回末段起点占比，无钩子返回 0）。
func tailHookPositionPercent(runes []rune) float64 {
	if len(runes) == 0 || !hookPresent(string(runes)) {
		return 0
	}
	paragraphList := splitParagraphs(string(runes))
	if len(paragraphList) == 0 {
		return 0
	}
	tailStart := len([]rune(strings.Join(paragraphList[:len(paragraphList)-1], "")))
	return float64(tailStart) / float64(len(runes)) * 100
}

// LoadRuleFile 从 JSON 文件加载自定义规则覆盖（文件不存在或非法返回空 map）。
func LoadRuleFile(filePath string) map[string]string {
	overrideMap := map[string]string{}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return overrideMap
	}
	var rawMap map[string]any
	if err := json.Unmarshal(data, &rawMap); err != nil {
		return overrideMap
	}
	for key, value := range rawMap {
		switch typed := value.(type) {
		case float64:
			overrideMap[key] = strconv.FormatFloat(typed, 'f', -1, 64)
		case string:
			overrideMap[key] = typed
		}
	}
	return overrideMap
}

// DefaultRuleFilePath 返回默认规则文件路径（configs/craft_rules.json，相对工作目录）。
func DefaultRuleFilePath() string {
	return filepath.Join("configs", "craft_rules.json")
}

// RuleSummaryText 返回规则库一句话摘要（供体检报告展示）。
func RuleSummaryText(ruleSet RuleSet) string {
	return fmt.Sprintf("工艺规则库 v%s（%d 条规则）", ruleSet.VersionText, len(ruleSet.RuleList))
}
