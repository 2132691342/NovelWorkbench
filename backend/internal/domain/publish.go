// 本文件定义发布导出的请求与视图对象，以及番茄平台分类表（导出文案与前端分类选择共用）。

package domain

// 发布体检问题级别码：error 必须先修，warn 建议修，info 可不修。
const (
	PublishIssueError = "error"
	PublishIssueWarn  = "warn"
	PublishIssueInfo  = "info"
)

// PublishExportREQ 发布导出请求。
type PublishExportREQ struct {
	ProjectULID     string   `json:"project_ulid" form:"project_ulid" binding:"required,max=40"`         // 项目 ULID
	AuthorName      string   `json:"author_name" binding:"omitempty,max=64"`                            // 署名（笔名），缺省用登录名
	ChapterULIDList []string `json:"chapter_ulid_list" binding:"omitempty,max=500,dive,max=40"`         // 指定章节，空=全书
}

// PublishExportVO 发布导出视图：发布要素 + 逐章正文 + 全本 TXT + 发布体检清单。
type PublishExportVO struct {
	ProjectULID       string             `json:"project_ulid"`       // 项目 ULID
	BookName          string             `json:"book_name"`          // 书名
	AuthorName        string             `json:"author_name"`        // 署名
	GenreCode         string             `json:"genre_code"`         // 分类编码
	GenreName         string             `json:"genre_name"`         // 分类名称（番茄口径，认不出时回显编码）
	ChannelName       string             `json:"channel_name"`       // 频道：男频/女频（未分类为空）
	ProjectStatus     string             `json:"project_status"`     // 状态码：draft/serial/completed
	ProjectStatusName string             `json:"project_status_name"` // 状态名称
	SynopsisText      string             `json:"synopsis_text"`      // 简介
	TotalWordCount    int64              `json:"total_word_count"`   // 导出正文总字数
	VolumeCount       int                `json:"volume_count"`       // 卷数
	ChapterCount      int                `json:"chapter_count"`      // 导出章节数
	FullText          string             `json:"full_text"`          // 全本 TXT（发布要素头 + 逐章标题与正文）
	ChapterList       []PublishChapterVO `json:"chapter_list"`       // 逐章清单
	IssueList         []PublishIssueVO   `json:"issue_list"`         // 发布体检清单
}

// PublishChapterVO 导出章节视图（标题已按「第N章 标题」规整，正文已按发布口径规整）。
type PublishChapterVO struct {
	ChapterULID   string `json:"chapter_ulid"`   // 章节 ULID
	ChapterIndex  int    `json:"chapter_index"`  // 导出序号（从 1 起，标题编号与它一致）
	ChapterTitle  string `json:"chapter_title"`  // 发布标题：第N章 标题
	VolumeName    string `json:"volume_name"`    // 所属卷名
	ContentText   string `json:"content_text"`   // 规整后的正文
	WordCount     int64  `json:"word_count"`     // 正文字数
	ChapterStatus string `json:"chapter_status"` // 状态：draft/revised/locked
}

// PublishIssueVO 发布体检问题条目。
type PublishIssueVO struct {
	LevelCode      string `json:"level_code"`      // 级别：error/warn/info
	IssueText      string `json:"issue_text"`      // 问题描述
	SuggestionText string `json:"suggestion_text"` // 一句可执行建议
	ChapterULID    string `json:"chapter_ulid"`    // 关联章节（书级问题为空串）
}

// PublishGenreVO 番茄分类表条目（男频 14 类 + 女频 9 类，前端分类选择与导出文案共用）。
type PublishGenreVO struct {
	GenreCode   string `json:"genre_code"`   // 分类编码（落 projects.genre_code）
	GenreName   string `json:"genre_name"`   // 分类名称（番茄官方分类）
	ChannelCode string `json:"channel_code"` // 频道码：male/female
	ChannelName string `json:"channel_name"` // 频道名：男频/女频
	SortOrder   int    `json:"sort_order"`   // 排序号（男频在前，组内按官方顺序）
}

// PublishGenreOptions 返回番茄分类表：男频 14 类 + 女频 9 类，顺序稳定。
func PublishGenreOptions() []PublishGenreVO {
	return []PublishGenreVO{
		{GenreCode: "dushi_gaowu", GenreName: "都市高武", ChannelCode: "male", ChannelName: "男频", SortOrder: 10},
		{GenreCode: "dushi_richang", GenreName: "都市日常", ChannelCode: "male", ChannelName: "男频", SortOrder: 20},
		{GenreCode: "dushi_naodong", GenreName: "都市脑洞", ChannelCode: "male", ChannelName: "男频", SortOrder: 30},
		{GenreCode: "xuanhuan_naodong", GenreName: "玄幻脑洞", ChannelCode: "male", ChannelName: "男频", SortOrder: 40},
		{GenreCode: "chuantong_xuanhuan", GenreName: "传统玄幻", ChannelCode: "male", ChannelName: "男频", SortOrder: 50},
		{GenreCode: "dongfang_xianxia", GenreName: "东方仙侠", ChannelCode: "male", ChannelName: "男频", SortOrder: 60},
		{GenreCode: "xuanyi_naodong", GenreName: "悬疑脑洞", ChannelCode: "male", ChannelName: "男频", SortOrder: 70},
		{GenreCode: "xuanyi_lingyi", GenreName: "悬疑灵异", ChannelCode: "male", ChannelName: "男频", SortOrder: 80},
		{GenreCode: "lishi_gudai", GenreName: "历史古代", ChannelCode: "male", ChannelName: "男频", SortOrder: 90},
		{GenreCode: "lishi_naodong", GenreName: "历史脑洞", ChannelCode: "male", ChannelName: "男频", SortOrder: 100},
		{GenreCode: "kehuan_moshi", GenreName: "科幻末世", ChannelCode: "male", ChannelName: "男频", SortOrder: 110},
		{GenreCode: "youxi_tiyu", GenreName: "游戏体育", ChannelCode: "male", ChannelName: "男频", SortOrder: 120},
		{GenreCode: "dushi_zhongtian", GenreName: "都市种田", ChannelCode: "male", ChannelName: "男频", SortOrder: 130},
		{GenreCode: "xifang_qihuan", GenreName: "西方奇幻", ChannelCode: "male", ChannelName: "男频", SortOrder: 140},
		{GenreCode: "haomen_zongcai", GenreName: "豪门总裁", ChannelCode: "female", ChannelName: "女频", SortOrder: 210},
		{GenreCode: "gongdou_zhaidou", GenreName: "宫斗宅斗", ChannelCode: "female", ChannelName: "女频", SortOrder: 220},
		{GenreCode: "qingchun_tianchong", GenreName: "青春甜宠", ChannelCode: "female", ChannelName: "女频", SortOrder: 230},
		{GenreCode: "xianyan_naodong", GenreName: "现言脑洞", ChannelCode: "female", ChannelName: "女频", SortOrder: 240},
		{GenreCode: "xuanhuan_yanqing", GenreName: "玄幻言情", ChannelCode: "female", ChannelName: "女频", SortOrder: 250},
		{GenreCode: "xingguang_cuican", GenreName: "星光璀璨", ChannelCode: "female", ChannelName: "女频", SortOrder: 260},
		{GenreCode: "niandai", GenreName: "年代", ChannelCode: "female", ChannelName: "女频", SortOrder: 270},
		{GenreCode: "zhichang_hunlian", GenreName: "职场婚恋", ChannelCode: "female", ChannelName: "女频", SortOrder: 280},
		{GenreCode: "gufeng_shishi", GenreName: "古风世情", ChannelCode: "female", ChannelName: "女频", SortOrder: 290},
	}
}
