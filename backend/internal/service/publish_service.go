// 本文件实现发布导出：按番茄发布口径规整书名/分类/简介/章节标题与正文，并产出发布体检清单。

package service

import (
	"context"
	"regexp"
	"sort"
	"strings"

	"github.com/2132691342/NovelWorkbench/backend/internal/domain"
	"github.com/2132691342/NovelWorkbench/backend/internal/pkg"
	"github.com/2132691342/NovelWorkbench/backend/internal/repo"
)

// 发布体检阈值（番茄口径：书名 4-16 字、简介 80-200 字、单章建议 2000 字以上）。
const (
	publishTitleMinRunes    = 4    // 书名建议最短字数
	publishTitleMaxRunes    = 16   // 书名建议最长字数
	publishSynopsisMinRunes = 80   // 简介建议最短字数
	publishSynopsisMaxRunes = 200  // 简介建议最长字数
	publishChapterMinWords  = 2000 // 单章建议最少字数
)

// publishChapterTitlePattern 匹配章节名开头已有的「第N章」编号（导出时统一重编）。
var publishChapterTitlePattern = regexp.MustCompile(`^第[0-9０-９一二三四五六七八九十百千两零]+章[\s：:、.．\-—]*`)

// PublishService 发布导出业务：发布要素规整、正文规整、发布体检。
type PublishService struct {
	projectRepo *repo.ProjectRepo // 项目仓储（归属校验）
	volumeRepo  *repo.VolumeRepo  // 卷仓储（卷名回填）
	chapterRepo *repo.ChapterRepo // 章节仓储（导出正文）
	userRepo    *repo.UserRepo    // 用户仓储（缺省署名）
}

// NewPublishService 构造发布导出服务。
func NewPublishService(projectRepo *repo.ProjectRepo, volumeRepo *repo.VolumeRepo,
	chapterRepo *repo.ChapterRepo, userRepo *repo.UserRepo) *PublishService {
	return &PublishService{projectRepo: projectRepo, volumeRepo: volumeRepo,
		chapterRepo: chapterRepo, userRepo: userRepo}
}

// GenreList 返回番茄分类表（前端分类选择与导出文案共用）。
func (s *PublishService) GenreList() []domain.PublishGenreVO {
	return domain.PublishGenreOptions()
}

// Export 导出整书发布包：要素头 + 逐章规整正文 + 全本 TXT + 发布体检清单。
func (s *PublishService) Export(ctx context.Context, userULID string,
	req *domain.PublishExportREQ) (domain.PublishExportVO, error) {
	project, err := mustOwnProject(ctx, s.projectRepo, userULID, req.ProjectULID)
	if err != nil {
		return domain.PublishExportVO{}, err
	}
	chapterList, err := s.exportChapters(ctx, req)
	if err != nil {
		return domain.PublishExportVO{}, err
	}
	volumeNameMap, err := s.volumeNameMap(ctx, req.ProjectULID)
	if err != nil {
		return domain.PublishExportVO{}, err
	}
	vo := domain.PublishExportVO{
		ProjectULID:       project.ProjectULID,
		BookName:          project.ProjectName,
		AuthorName:        publishAuthorName(ctx, s.userRepo, userULID, req.AuthorName),
		GenreCode:         project.GenreCode,
		SynopsisText:      project.SynopsisText,
		ProjectStatus:     project.ProjectStatus,
		ProjectStatusName: publishStatusNameOf(project.ProjectStatus),
		VolumeCount:       len(volumeNameMap),
	}
	vo.GenreName, vo.ChannelName = publishGenreOf(project.GenreCode)
	vo.ChapterList = make([]domain.PublishChapterVO, 0, len(chapterList))
	for i := range chapterList {
		contentText := normalizePublishText(chapterList[i].ContentText)
		vo.ChapterList = append(vo.ChapterList, domain.PublishChapterVO{
			ChapterULID:   chapterList[i].ChapterULID,
			ChapterIndex:  i + 1,
			ChapterTitle:  formatPublishChapterTitle(i+1, chapterList[i].ChapterName),
			VolumeName:    volumeNameMap[chapterList[i].VolumeULID],
			ContentText:   contentText,
			WordCount:     pkg.CountWords(contentText),
			ChapterStatus: chapterList[i].ChapterStatus,
		})
	}
	vo.ChapterCount = len(vo.ChapterList)
	for i := range vo.ChapterList {
		vo.TotalWordCount += vo.ChapterList[i].WordCount
	}
	vo.IssueList = buildPublishIssues(&vo)
	vo.FullText = buildPublishFullText(&vo)
	return vo, nil
}

// exportChapters 取导出章节：指定清单按排序号排，未指定取全书，均按章节排序号升序。
func (s *PublishService) exportChapters(ctx context.Context, req *domain.PublishExportREQ) ([]domain.ChapterDO, error) {
	if len(req.ChapterULIDList) == 0 {
		return s.chapterRepo.ListByProject(ctx, req.ProjectULID)
	}
	chapterList, err := s.chapterRepo.ListByULIDList(ctx, req.ChapterULIDList)
	if err != nil {
		return nil, err
	}
	owned := make([]domain.ChapterDO, 0, len(chapterList))
	for i := range chapterList {
		if chapterList[i].ProjectULID == req.ProjectULID {
			owned = append(owned, chapterList[i])
		}
	}
	sort.Slice(owned, func(i, j int) bool { return owned[i].ChapterOrder < owned[j].ChapterOrder })
	return owned, nil
}

// volumeNameMap 取项目内卷 ULID → 卷名映射。
func (s *PublishService) volumeNameMap(ctx context.Context, projectULID string) (map[string]string, error) {
	volumeList, err := s.volumeRepo.ListByProject(ctx, projectULID)
	if err != nil {
		return nil, err
	}
	nameMap := make(map[string]string, len(volumeList))
	for i := range volumeList {
		nameMap[volumeList[i].VolumeULID] = volumeList[i].VolumeName
	}
	return nameMap, nil
}

// publishAuthorName 解析署名：请求显式给出用请求值，否则用登录名。
func publishAuthorName(ctx context.Context, userRepo *repo.UserRepo, userULID, authorName string) string {
	if nameText := strings.TrimSpace(authorName); nameText != "" {
		return nameText
	}
	if user, err := userRepo.GetByULID(ctx, userULID); err == nil && user != nil {
		return user.UserName
	}
	return ""
}

// publishStatusNameOf 项目状态码转展示名。
func publishStatusNameOf(statusCode string) string {
	switch statusCode {
	case "serial":
		return "连载中"
	case "completed":
		return "已完结"
	default:
		return "草稿"
	}
}

// publishGenreOf 分类编码转番茄分类名与频道；认不出时回显编码、频道留空。
func publishGenreOf(genreCode string) (genreName, channelName string) {
	for _, genre := range domain.PublishGenreOptions() {
		if genre.GenreCode == genreCode {
			return genre.GenreName, genre.ChannelName
		}
	}
	return genreCode, ""
}

// formatPublishChapterTitle 统一章节标题为「第N章 标题」：剥掉旧编号，按导出序号重编。
func formatPublishChapterTitle(index int, chapterName string) string {
	nameText := publishChapterTitlePattern.ReplaceAllString(strings.TrimSpace(chapterName), "")
	if nameText == "" {
		return "第" + intToText(int64(index)) + "章"
	}
	return "第" + intToText(int64(index)) + "章 " + nameText
}

// normalizePublishText 规整正文为发布口径：去 Markdown 痕迹、去空行、每段一行。
func normalizePublishText(contentText string) string {
	lineList := strings.Split(strings.ReplaceAll(contentText, "\r\n", "\n"), "\n")
	builder := strings.Builder{}
	inFence := false
	for _, lineText := range lineList {
		lineText = strings.TrimSpace(strings.ReplaceAll(lineText, "　", " "))
		if strings.HasPrefix(lineText, "```") {
			inFence = !inFence // 代码围栏整段剔除，含围栏内的内容
			continue
		}
		if inFence || lineText == "" {
			continue
		}
		lineText = strings.TrimLeft(lineText, "#") // 小标题标记只去符号，标题文字保留
		lineText = strings.ReplaceAll(lineText, "**", "")
		if lineText = strings.TrimSpace(lineText); lineText == "" {
			continue
		}
		builder.WriteString(lineText + "\n")
	}
	return strings.TrimSuffix(builder.String(), "\n")
}

// buildPublishFullText 拼全本 TXT：发布要素头 + 逐章标题与正文。
func buildPublishFullText(vo *domain.PublishExportVO) string {
	builder := strings.Builder{}
	builder.WriteString("《" + vo.BookName + "》\n")
	builder.WriteString("作者：" + vo.AuthorName + "\n")
	if vo.GenreName != "" {
		builder.WriteString("分类：" + vo.GenreName + "\n")
	}
	builder.WriteString("状态：" + vo.ProjectStatusName + "\n")
	if synopsisText := strings.TrimSpace(vo.SynopsisText); synopsisText != "" {
		builder.WriteString("简介：\n" + synopsisText + "\n")
	}
	for i := range vo.ChapterList {
		builder.WriteString("\n" + vo.ChapterList[i].ChapterTitle + "\n")
		if vo.ChapterList[i].ContentText != "" {
			builder.WriteString(vo.ChapterList[i].ContentText + "\n")
		}
	}
	return builder.String()
}

// buildPublishIssues 发布体检：空书、空白章、字数、书名、简介、分类与重名标题逐项给建议。
func buildPublishIssues(vo *domain.PublishExportVO) []domain.PublishIssueVO {
	issueList := make([]domain.PublishIssueVO, 0, 8)
	appendIssue := func(levelCode, issueText, suggestionText, chapterULID string) {
		issueList = append(issueList, domain.PublishIssueVO{
			LevelCode: levelCode, IssueText: issueText,
			SuggestionText: suggestionText, ChapterULID: chapterULID,
		})
	}
	if vo.ChapterCount == 0 {
		appendIssue(domain.PublishIssueError, "没有可导出的章节", "先在写作台创建章节并写入正文", "")
		return issueList
	}
	titleSet := make(map[string]bool, vo.ChapterCount)
	for i := range vo.ChapterList {
		chapter := &vo.ChapterList[i]
		switch {
		case chapter.WordCount == 0:
			appendIssue(domain.PublishIssueError, "第 "+intToText(int64(chapter.ChapterIndex))+" 章是空白章",
				"补写正文或删除后再导出", chapter.ChapterULID)
		case chapter.WordCount < publishChapterMinWords:
			appendIssue(domain.PublishIssueWarn, "第 "+intToText(int64(chapter.ChapterIndex))+" 章仅 "+
				intToText(chapter.WordCount)+" 字", "番茄单章建议 2000 字以上，可扩写或与相邻章合并", chapter.ChapterULID)
		}
		if titleSet[chapter.ChapterTitle] {
			appendIssue(domain.PublishIssueWarn, "章节标题重复："+chapter.ChapterTitle,
				"修改章节名，让每章标题各不相同", chapter.ChapterULID)
		}
		titleSet[chapter.ChapterTitle] = true
	}
	bookNameRunes := len([]rune(strings.TrimSpace(vo.BookName)))
	if bookNameRunes < publishTitleMinRunes || bookNameRunes > publishTitleMaxRunes {
		appendIssue(domain.PublishIssueInfo, "书名字数为 "+intToText(int64(bookNameRunes))+" 字",
			"番茄书名 4-16 字在手机书城一行完整展示", "")
	}
	synopsisRunes := len([]rune(strings.TrimSpace(vo.SynopsisText)))
	switch {
	case synopsisRunes == 0:
		appendIssue(domain.PublishIssueWarn, "简介为空", "发布必须填简介，80-200 字、前 60 字放钩子", "")
	case synopsisRunes < publishSynopsisMinRunes:
		appendIssue(domain.PublishIssueInfo, "简介偏短（"+intToText(int64(synopsisRunes))+" 字）",
			"简介建议 80-200 字，写清金手指与情绪承诺", "")
	case synopsisRunes > publishSynopsisMaxRunes:
		appendIssue(domain.PublishIssueInfo, "简介偏长（"+intToText(int64(synopsisRunes))+" 字）",
			"简介建议 80-200 字，手机书城只展示 3-5 行", "")
	}
	if vo.GenreName == "" {
		appendIssue(domain.PublishIssueWarn, "未选分类", "在项目编辑里选一个番茄分类，分类错配会被限流", "")
	} else if vo.ChannelName == "" {
		appendIssue(domain.PublishIssueInfo, "分类「"+vo.GenreName+"」不在番茄分类表",
			"发布时按番茄的 23 个分类重新选择", "")
	}
	if vo.ProjectStatus != "serial" && vo.ProjectStatus != "completed" {
		appendIssue(domain.PublishIssueInfo, "项目仍是草稿状态", "发布后记得在项目编辑里同步为连载中", "")
	}
	return issueList
}
