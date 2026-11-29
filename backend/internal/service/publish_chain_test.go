// 发布导出链路回归：番茄分类表 → 章节标题与正文规整 → 全本拼装 → 发布体检。
// 这条链决定导出的稿子能不能直接贴进番茄后台：标题编号乱、正文带 Markdown 痕迹、
// 空白章没提示，都会让作者在发布环节返工。

package service

import (
	"strings"
	"testing"

	"github.com/2132691342/NovelWorkbench/backend/internal/domain"
)

// TestPublishExportChain 覆盖一次导出从要素校验到全本成稿的完整链路。
func TestPublishExportChain(t *testing.T) {
	// 环节1：分类表。番茄 23 个分类（男频 14 + 女频 9），编码唯一、频道合法。
	genreList := domain.PublishGenreOptions()
	if len(genreList) != 23 {
		t.Fatalf("番茄分类应为 23 个，实际 %d", len(genreList))
	}
	maleCount, codeSet := 0, map[string]bool{}
	for _, genre := range genreList {
		if genre.GenreCode == "" || genre.GenreName == "" || genre.ChannelName == "" || codeSet[genre.GenreCode] {
			t.Fatalf("分类缺字段或编码重复：%+v", genre)
		}
		codeSet[genre.GenreCode] = true
		switch genre.ChannelCode {
		case "male":
			maleCount++
		case "female":
		default:
			t.Fatalf("分类 %s 频道非法：%s", genre.GenreCode, genre.ChannelCode)
		}
	}
	if maleCount != 14 {
		t.Fatalf("男频分类应为 14 个，实际 %d", maleCount)
	}

	// 环节2：章节标题。已有编号一律剥掉重编，空名退化为纯编号。
	for _, testCase := range []struct {
		index int
		name  string
		want  string
	}{
		{1, "雾港来客", "第1章 雾港来客"},
		{2, "第2章：旧码头", "第2章 旧码头"},
		{3, "第三章 无名", "第3章 无名"},
		{5, "  ", "第5章"},
	} {
		if got := formatPublishChapterTitle(testCase.index, testCase.name); got != testCase.want {
			t.Fatalf("标题规整(%d, %q) = %q，期望 %q", testCase.index, testCase.name, got, testCase.want)
		}
	}

	// 环节3：正文规整。空行与代码围栏剔除，小标题去 # 号留文字，去加粗，一段一行。
	normalized := normalizePublishText("# 开场\r\n\r\n**雾**从海面漫上来。\n```\n示例代码\n```\n　　他点了烟。  \n\n\n下一段。")
	if want := "开场\n雾从海面漫上来。\n他点了烟。\n下一段。"; normalized != want {
		t.Fatalf("正文规整 = %q，期望 %q", normalized, want)
	}

	// 环节4：全本拼装。要素头在前，逐章标题与正文按导出序号排列。
	vo := &domain.PublishExportVO{
		BookName: "雾港往事", AuthorName: "半山客", GenreName: "悬疑灵异",
		ProjectStatusName: "连载中", SynopsisText: "一句话简介。",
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

	// 环节5：发布体检。空书直报 error 且不进逐章检查；逐章问题按空白章 error、
	// 短章 warn、重名标题 warn 分级；书级要素缺简介/缺分类 warn，草稿状态 info，每条都带建议。
	emptyIssues := buildPublishIssues(&domain.PublishExportVO{})
	if len(emptyIssues) != 1 || emptyIssues[0].LevelCode != domain.PublishIssueError {
		t.Fatalf("空书应恰好一条 error：%+v", emptyIssues)
	}
	issueVO := &domain.PublishExportVO{
		BookName: "雾港往事", SynopsisText: strings.Repeat("钩子", 60), GenreName: "悬疑灵异",
		ChannelName: "男频", ProjectStatus: "serial", ChapterCount: 3,
		ChapterList: []domain.PublishChapterVO{
			{ChapterIndex: 1, ChapterTitle: "第1章 雾港来客", ContentText: "正文", ChapterULID: "CHP_1"},
			{ChapterIndex: 2, ChapterTitle: "第2章 旧码头", ContentText: "正文", WordCount: 1500, ChapterULID: "CHP_2"},
			{ChapterIndex: 3, ChapterTitle: "第2章 旧码头", ContentText: "正文", WordCount: 3000, ChapterULID: "CHP_3"},
		},
	}
	levelOf := map[string]string{}
	for _, issue := range buildPublishIssues(issueVO) {
		if issue.SuggestionText == "" {
			t.Fatalf("体检项缺建议：%+v", issue)
		}
		levelOf[issue.IssueText] = issue.LevelCode
	}
	if levelOf["第 1 章是空白章"] != domain.PublishIssueError ||
		levelOf["第 2 章仅 1500 字"] != domain.PublishIssueWarn ||
		levelOf["章节标题重复：第2章 旧码头"] != domain.PublishIssueWarn {
		t.Fatalf("逐章问题分级错误：%v", levelOf)
	}
	levelOf = map[string]string{}
	for _, issue := range buildPublishIssues(&domain.PublishExportVO{ChapterCount: 1}) {
		levelOf[issue.IssueText] = issue.LevelCode
	}
	if levelOf["简介为空"] != domain.PublishIssueWarn || levelOf["未选分类"] != domain.PublishIssueWarn ||
		levelOf["项目仍是草稿状态"] != domain.PublishIssueInfo {
		t.Fatalf("书级要素分级错误：%v", levelOf)
	}
}
