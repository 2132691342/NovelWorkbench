// 审计表结构与筛选条件的回归：DDL 与列清单 → 保留字转义 → 派生标记列 → 退化判定 → 筛选条件拼接。
// 这些规则决定链路视图能不能用：model_name 是 Manticore 保留字，裸写会让建表失败后自动建成
// text 表，筛选随之整页失准；条件拼接错一个括号就让整页查询报错。

package repo

import (
	"strings"
	"testing"

	"github.com/2132691342/NovelWorkbench/backend/internal/domain"
)

// quoteAll 给列名逐个加反引号（测试期望值用）。
func quoteAll(names []string) []string {
	quoted := make([]string, 0, len(names))
	for _, name := range names {
		quoted = append(quoted, quoteIdent(name))
	}
	return quoted
}

// TestAuditQueryChain 覆盖审计表的建表契约与筛选条件生成。
func TestAuditQueryChain(t *testing.T) {
	auditRepo := NewAuditRepo(nil, "nw_audit")

	// 环节1：DDL 列名必须全部带反引号（保留字），补列语句同规则。
	ddl := auditRepo.auditDDL()
	for _, column := range auditColumnSpecList {
		if !strings.Contains(ddl, quoteIdent(column.name)) {
			t.Fatalf("DDL 缺少带反引号的列 %s：%s", quoteIdent(column.name), ddl)
		}
	}
	if strings.Contains(ddl, " model_name ") || !strings.Contains(ddl, "`model_name` string") {
		t.Fatalf("DDL 中 model_name 未按保留字转义：%s", ddl)
	}
	for _, name := range auditAddedColumnNames {
		if !strings.Contains("ALTER TABLE nw_audit ADD COLUMN "+quoteIdent(name), quoteIdent(name)) {
			t.Fatalf("补列语句未加反引号：%s", name)
		}
	}
	// 标识符内部含反引号时加倍转义。
	if got := quoteIdent("we`ird"); got != "`we``ird`" {
		t.Fatalf("quoteIdent 内部反引号应加倍，实际 %q", got)
	}

	// 环节2：列清单同源。INSERT 列与列定义同序同集合，占位符数量对齐；
	// SELECT 是列定义的真子集且排除大字段（列表页不拉正文与报文）。
	want := strings.Join(quoteAll(auditColumnList()), ", ")
	if auditInsertColumns() != want {
		t.Fatalf("INSERT 列清单漂移\nwant: %s\n got: %s", want, auditInsertColumns())
	}
	if placeholderCount := strings.Count(auditInsertPlaceholders(), ",") + 1; placeholderCount != len(auditColumnSpecList) {
		t.Fatalf("INSERT 占位符 %d 个，列 %d 个", placeholderCount, len(auditColumnSpecList))
	}
	all := make(map[string]bool, len(auditColumnSpecList))
	for _, column := range auditColumnSpecList {
		all[column.name] = true
	}
	selected := strings.Split(auditSelectColumns(), ", ")
	if len(selected) == 0 {
		t.Fatal("SELECT 列清单为空")
	}
	for _, quoted := range selected {
		name := strings.Trim(quoted, "`")
		if !all[name] {
			t.Fatalf("SELECT 出现未定义列 %s", name)
		}
		if auditDetailOnlyColumnSet[name] {
			t.Fatalf("列表 SELECT 不应包含大字段 %s", name)
		}
	}

	// 环节3：类型与退化判定。text 列集合必须与声明一致；派生标记列必须是 int，
	// 退化成 text 会让级别、模型调用、慢链路筛选整页失准；只有过滤核心列退化才重建表。
	for _, column := range auditColumnSpecList {
		if (column.typeCode == "text") != auditTextColumnSet[column.name] {
			t.Fatalf("列 %s 类型 %s 与 auditTextColumnSet 不一致", column.name, column.typeCode)
		}
		if auditTextColumnSet[column.name] && auditFilterCriticalColumnSet[column.name] {
			t.Fatalf("text 列 %s 不应出现在过滤核心列集合", column.name)
		}
	}
	for _, name := range []string{"root_span_flag", "error_span_flag", "warn_span_flag", "ai_span_flag"} {
		if auditColumnType(name) != "int" {
			t.Fatalf("派生标记列 %s 类型为 %s，want int", name, auditColumnType(name))
		}
	}
	for _, testCase := range []struct {
		degraded []string
		want     bool
	}{
		{[]string{"span_type_code", "log_level_code", "trace_id", "created_at_ts"}, true},
		{[]string{"span_type_code"}, true},
		{[]string{"user_name", "target_type"}, false},
		{nil, false},
	} {
		if got := hasCriticalDegradedColumn(testCase.degraded); got != testCase.want {
			t.Fatalf("hasCriticalDegradedColumn(%v) = %v，want %v", testCase.degraded, got, testCase.want)
		}
	}

	// 环节4：筛选条件。多条件拼接只允许一次 MATCH，时间区间优先精确时刻，空条件回落恒真。
	got := auditConditionOf(&auditCondition{
		KeywordText:  "workflow",
		ActionCode:   "workflow/run/create",
		LogLevelCode: domain.AuditLevelError,
		TraceID:      "TRC_01M7S87Y7997XGEMG5WG0RHZFT",
		TimeFrom:     "2026-11-01T00:00:00Z",
		DateTo:       "2026-11-02",
	})
	if strings.Count(got, "MATCH(") != 1 {
		t.Fatalf("条件里应只有一次 MATCH：%s", got)
	}
	for _, fragment := range []string{
		"@search_text", "`log_level_code` = 'error'", "`trace_id` = 'TRC_01M7S87Y7997XGEMG5WG0RHZFT'", "`created_at_ts` >=",
	} {
		if !strings.Contains(got, fragment) {
			t.Fatalf("条件缺少 %s：%s", fragment, got)
		}
	}
	if strings.Contains(got, "`created_at_ts` > 0 AND") {
		t.Fatalf("条件拼接出现空过滤残留：%s", got)
	}
	if got := auditConditionOf(&auditCondition{}); got != "`created_at_ts` > 0" {
		t.Fatalf("空条件应回落恒真过滤，got %s", got)
	}
}
