// 本文件定义正文实体识别（entity_mentions）的持久化对象、请求与视图对象。
// 实体区间以 rune 偏移记录，供编辑器高亮与关系/伏笔/事实账本回链使用。

package domain

// 实体 ULID 业务前缀。
const (
	IDPrefixEntityMention = "ENT_" // 正文实体提及
)

// 实体类型编码：角色额外指向 characters，其余与 lore_settings.lore_type_code 对齐。
const (
	EntityTypeCharacter = "character" // 角色
	EntityTypeWorld     = "world"     // 世界规则
	EntityTypeRule      = "rule"      // 体系法则
	EntityTypeItem      = "item"      // 物品
	EntityTypePlace     = "place"     // 地点
	EntityTypeEvent     = "event"     // 事件
	EntityTypeNote      = "note"      // 创作笔记（作者私人内容）
)

// EntityMentionDO 正文实体提及持久化对象（一条 = 某章正文中的一个实体区间）。
type EntityMentionDO struct {
	BaseDO
	MentionULID     string  `json:"mention_ulid" gorm:"column:mention_ulid;primaryKey;size:40"`    // 提及 ULID（ENT_ 前缀）
	ProjectULID     string  `json:"project_ulid" gorm:"column:project_ulid;size:40;index"`         // 所属项目
	ChapterULID     string  `json:"chapter_ulid" gorm:"column:chapter_ulid;size:40;index"`         // 所属章节
	SurfaceText     string  `json:"surface_text" gorm:"column:surface_text;size:128"`              // 正文中的原始文本
	EntityTypeCode  string  `json:"entity_type_code" gorm:"column:entity_type_code;size:16;index"` // 实体类型：character/world/rule/item/place/event/note
	EntityULID      string  `json:"entity_ulid" gorm:"column:entity_ulid;size:40;index"`           // 指向角色卡或设定条目 ULID（模型补全未命中时为空）
	StartOffset     int     `json:"start_offset" gorm:"column:start_offset"`                       // 起始偏移（rune，含）
	EndOffset       int     `json:"end_offset" gorm:"column:end_offset"`                           // 结束偏移（rune，不含）
	ConfidenceValue float64 `json:"confidence_value" gorm:"column:confidence_value"`               // 置信度（0-1，规则命中 0.9/别名 0.75/模型 0.6）
	SourceQuoteText string  `json:"source_quote_text" gorm:"column:source_quote_text;type:text"`   // 原文上下文短引
}

// TableName 指定表名。
func (EntityMentionDO) TableName() string { return "entity_mentions" }

// EntityExtractREQ 正文实体抽取请求（content_text 为空时取章节正文）。
type EntityExtractREQ struct {
	ProjectULID  string `json:"project_ulid" binding:"required,max=40"`      // 所属项目
	ChapterULID  string `json:"chapter_ulid" binding:"required,max=40"`      // 目标章节
	ContentText  string `json:"content_text" binding:"omitempty,max=200000"` // 覆盖正文（不传取库内正文）
	UseModelFlag bool   `json:"use_model_flag"`                              // 是否调用模型补齐规则未命中的专名
	PersistFlag  *bool  `json:"persist_flag"`                                // 是否写回 entity_mentions（nil 默认写回）
}

// EntityMentionListREQ 正文实体列表查询请求。
type EntityMentionListREQ struct {
	ProjectULID    string `json:"project_ulid" binding:"required,max=40"`      // 所属项目
	ChapterULID    string `json:"chapter_ulid" binding:"required,max=40"`      // 章节
	EntityTypeCode string `json:"entity_type_code" binding:"omitempty,max=16"` // 类型过滤（空=全部）
}

// EntityMentionVO 正文实体提及视图对象。
type EntityMentionVO struct {
	MentionULID     string  `json:"mention_ulid"`      // 提及 ULID
	ProjectULID     string  `json:"project_ulid"`      // 所属项目
	ChapterULID     string  `json:"chapter_ulid"`      // 所属章节
	SurfaceText     string  `json:"surface_text"`      // 原始文本
	EntityTypeCode  string  `json:"entity_type_code"`  // 实体类型
	EntityULID      string  `json:"entity_ulid"`       // 关联角色或设定 ULID
	EntityName      string  `json:"entity_name"`       // 关联实体名称（回填）
	StartOffset     int     `json:"start_offset"`      // 起始偏移（rune）
	EndOffset       int     `json:"end_offset"`        // 结束偏移（rune）
	ConfidenceValue float64 `json:"confidence_value"`  // 置信度
	SourceQuoteText string  `json:"source_quote_text"` // 原文短引
}

// EntityExtractVO 抽取结果（命中清单与统计）。
type EntityExtractVO struct {
	ProjectULID   string            `json:"project_ulid"`    // 所属项目
	ChapterULID   string            `json:"chapter_ulid"`    // 章节
	MentionList   []EntityMentionVO `json:"mention_list"`    // 全部提及（按起始偏移升序）
	MentionCount  int               `json:"mention_count"`   // 提及总数
	EntityCount   int               `json:"entity_count"`    // 去重实体数
	ModelUsedFlag bool              `json:"model_used_flag"` // 是否调用模型补齐
}
