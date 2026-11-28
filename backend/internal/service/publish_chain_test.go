// 发布导出的完整链路回归：番茄分类表 → 章节标题规整 → 正文规整 → 全本拼装 → 发布体检。
// 这些环节决定导出的稿子能不能直接贴进番茄后台：标题编号乱、正文带 Markdown 痕迹、
// 空白章没提示，都会让作者在发布环节返工。

package service

import (
	"strings"
	"testing"

	"github.com/2132691342/NovelWorkbench/backend/internal/domain"
)

// TestPublishGenreChain 覆盖番茄分类表的形状：23 个分类、编码唯一、频道合法、名称齐全。
func TestPublishGenreChain(t *testing.T) {
	genreList := domain.PublishGenreOptions()
	if len(genreList) != 23 {
		t.Fatalf("番茄分类应为 23 个（男频 14 + 女频 9），实际 %d", len(genreList))
	}
	maleCount, femaleCount := 0, 0
	codeSet := map[string]bool{}
	for _, genre := range genreList {
		if genre.GenreCode == "" || genre.GenreName == "" || genre.ChannelName == "" {
			t.Fatalf("分类缺少必填字段：%+v", genre)
		}
		if codeSet[genre.GenreCode] {
			t.Fatalf("分类编码重复：%s", genre.GenreCode)
		}
		codeSet[genre.GenreCode] = true
		switch genre.ChannelCode {
		case "male":
			maleCount++
		case "female":
			femaleCount++
		default:
			t.Fatalf("分类 %s 频道非法：%s", genre.GenreCode, genre.ChannelCode)
		}
	}
	if maleCount != 14 || femaleCount != 9 {
		t.Fatalf("频道分类数应为男频 14 / 女频 9，实际 %d / %d", maleCount, femaleCount)
	}
}

// TestPublishFormatChain 覆盖导出格式链路：标题统一「第N章」重编、正文去 Markdown 痕迹、全本拼装成发布稿。
func TestPublishFormatChain(t *testing.T) {
	// 环节1：章节标题。已有编号一律剥掉重编，空名退化为纯编号。
	titleCases := []struct {
		index int
		name  string
		want  string
	}{
		{1, "雾港来客", "第1章 雾港来客"},
		{2, "第2章：旧码头", "第2章 旧码头"},
		{3, "第三章 无名", "第3章 无名"},
		{5, "  ", "第5章"},
	}
	for _, testCase := range titleCases {
		got := formatPublishChapterTitle(testCase.index, testCase.name)
		if got != testCase.want {
			t.Fatalf("标题规整(%d, %q) = %q，期望 %q", testCase.index, testCase.name, got, testCase.want)
		}
	}

	// 环节2：正文规整。空行与代码围栏剔除，小标题去 # 号留文字，加粗符号去掉，每段一行。
	normalized := normalizePublishText("# 开场\r\n\r\n**雾**从海面漫上来。\n```\n示例代码\n```\n　　他点了烟。  \n\n\n下一段。")
	wantText := "开场\n雾从海面漫上来。\n他点了烟。\n下一段。"
	if normalized != wantText {
		t.Fatalf("正文规整 = %q，期望 %q", normalized, wantText)
	}

	// 环节3：全本拼装。要素头在前，逐章标题与正文按导出序号排列。
	vo := &domain.PublishExportVO{
		BookName:          "雾港往事",
		AuthorName:        "半山客",
		GenreName:         "悬疑灵异",
		ProjectStatusName: "连载中",
		SynopsisText:      "一句话简介。",
		ChapterList: []domain.PublishChapterVO{
			{ChapterIndex: 1, ChapterTitle: "第1章 雾港来客", ContentText: "第一段。"},
			{ChapterIndex: 2, ChapterTitle: "第2章 旧码头", ContentText: "第二段。"},
		},
	}
	fullText := buildPublishFullText(vo)
	for _, expectPart := range []string{"《雾港往事》", "作者：半山客", "分类：悬疑灵异", "状态：连载中",
		"简介：\n一句话简介。", "第1章 雾港来客\n第一段。", "第2章 旧码头\n第二段。"} {
		if !strings.Contains(fullText, expectPart) {
			t.Fatalf("全本缺 %q，实际：\n%s", expectPart, fullText)
		}
	}
	if strings.Index(fullText, "第1章") > strings.Index(fullText, "第2章") {
		t.Fatalf("全本章节顺序错乱：\n%s", fullText)
	}
}

// TestPublishIssueChain 覆盖发布体检：空白章/短章/重名标题/缺简介/缺分类逐项给出级别与建议。
func TestPublishIssueChain(t *testing.T) {
	// 环节1：空书必须报 error 且直接返回，不进逐章检查。
	emptyVO := &domain.PublishExportVO{}
	issueList := buildPublishIssues(emptyVO)
	if len(issueList) != 1 || issueList[0].LevelCode != domain.PublishIssueError {
		t.Fatalf("空书应恰好一条 error，实际 %+v", issueList)
	}

	// 环节2：逐章问题。空白章 error、短章 warn、重复标题 warn。
	vo := &domain.PublishExportVO{
		BookName:      "雾港往事",
		SynopsisText:  strings.Repeat("钩子", 60),
		GenreName:     "悬疑灵异",
		ChannelName:   "男频",
		ProjectStatus: "serial",
		ChapterCount:  3,
		ChapterList: []domain.PublishChapterVO{
			{ChapterIndex: 1, ChapterTitle: "第1章 雾港来客", ContentText: "正文", WordCount: 0, ChapterULID: "CHP_1"},
			{ChapterIndex: 2, ChapterTitle: "第2章 旧码头", ContentText: "正文", WordCount: 1500, ChapterULID: "CHP_2"},
			{ChapterIndex: 3, ChapterTitle: "第2章 旧码头", ContentText: "正文", WordCount: 3000, ChapterULID: "CHP_3"},
		},
	}
	issueList = buildPublishIssues(vo)
	levelOf := map[string]string{}
	for _, issue := range issueList {
		levelOf[issue.IssueText] = issue.LevelCode
		if issue.SuggestionText == "" {
			t.Fatalf("体检项缺建议：%+v", issue)
		}
	}
	if levelOf["第 1 章是空白章"] != domain.PublishIssueError {
		t.Fatalf("空白章应为 error，实际 %+v", issueList)
	}
	if levelOf["第 2 章仅 1500 字"] != domain.PublishIssueWarn {
		t.Fatalf("短章应为 warn，实际 %+v", issueList)
	}
	if levelOf["章节标题重复：第2章 旧码头"] != domain.PublishIssueWarn {
		t.Fatalf("重复标题应为 warn，实际 %+v", issueList)
	}

	// 环节3：书级要素。缺简介 warn、缺分类 warn、草稿状态 info。
	vo2 := &domain.PublishExportVO{ChapterCount: 1}
	issueList = buildPublishIssues(vo2)
	levelOf = map[string]string{}
	for _, issue := range issueList {
		levelOf[issue.IssueText] = issue.LevelCode
	}
	if levelOf["简介为空"] != domain.PublishIssueWarn {
		t.Fatalf("缺简介应为 warn，实际 %+v", issueList)
	}
	if levelOf["未选分类"] != domain.PublishIssueWarn {
		t.Fatalf("缺分类应为 warn，实际 %+v", issueList)
	}
	if levelOf["项目仍是草稿状态"] != domain.PublishIssueInfo {
		t.Fatalf("草稿状态应为 info，实际 %+v", issueList)
	}
}
