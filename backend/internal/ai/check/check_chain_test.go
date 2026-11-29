// 章节体检门禁回归：词面指标 → 问题分级 → 综合分与结论。
// 写作台体检面板与对话工具共用同一套判定，漂移会让两处给出互相矛盾的结论。

package check

import (
	"strings"
	"testing"
)

// TestChapterGateChain 覆盖体检的完整判定链。
func TestChapterGateChain(t *testing.T) {
	// 环节1：空正文直接阻断。
	if report := Analyze("   "); report.VerdictCode != VerdictBlock || len(report.IssueList) != 1 {
		t.Fatalf("空正文应判 block 且只有一条问题，实际 verdict=%s issues=%d",
			report.VerdictCode, len(report.IssueList))
	}

	// 环节2：零容忍词命中数与缺钩子分别登记为 block 与 warn，综合分扣分。
	dirty := Analyze("他深吸一口气，不禁握紧了拳头。命运的齿轮开始转动，他内心深处仿佛有火在烧。")
	if dirty.VerdictCode != VerdictBlock || dirty.BannedWordCount != 3 || dirty.HookPresent {
		t.Fatalf("含零容忍词的正文判定错误：%+v", dirty)
	}
	if !hasIssue(dirty, "banned_word", "block") || !hasIssue(dirty, "hook_missing", "warn") {
		t.Fatalf("问题分级登记错误：%+v", dirty.IssueList)
	}
	if dirty.ScoreValue >= 100 {
		t.Fatalf("有问题时综合分必须扣分，实际 %d", dirty.ScoreValue)
	}

	// 环节3：干净正文不误判，末句悬念问句识别为有钩子。
	clean := Analyze(strings.Repeat("雨停之后他推开邮站的门，铜锈味顺着台阶往上爬。", 60) +
		"\n\n他摸到信封右下角那道裂口时，手指停住了——这道裂口是谁划的？")
	if clean.BannedWordCount != 0 || clean.VerdictCode == VerdictBlock || !clean.HookPresent {
		t.Fatalf("干净正文判定错误：verdict=%s banned=%d hook=%v",
			clean.VerdictCode, clean.BannedWordCount, clean.HookPresent)
	}
}

// hasIssue 判断报告中是否存在指定编码与级别的问题。
func hasIssue(report Report, issueCode, levelCode string) bool {
	for _, issue := range report.IssueList {
		if issue.IssueCode == issueCode && issue.LevelCode == levelCode {
			return true
		}
	}
	return false
}
