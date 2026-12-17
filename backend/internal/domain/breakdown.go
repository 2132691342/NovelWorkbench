// 本文件定义拆书流水线（breakdown_runs / breakdown_chapters）与创作资产（craft_assets）的持久化对象、请求与视图对象。
// 拆书流水线把「章级拆解 → 六维汇总」变成可续跑的后台运行，产出可跨作品复用的创作资产。

package domain

import "time"

// 拆书与创作资产 ULID 业务前缀。
const (
	IDPrefixBreakdownRun     = "BKR_" // 拆书运行
	IDPrefixBreakdownChapter = "BKC_" // 拆书章节明细
	IDPrefixCraftAsset       = "AST_" // 创作资产
)

// 拆书运行状态编码。
const (
	BreakdownRunStatusQueued    = "queued"    // 待执行
	BreakdownRunStatusRunning   = "running"   // 执行中
	BreakdownRunStatusSucceeded = "succeeded" // 已完成
	BreakdownRunStatusFailed    = "failed"    // 失败
	BreakdownRunStatusCanceled  = "canceled"  // 已取消
	BreakdownRunStatusPaused    = "paused"    // 已暂停
)

// 拆书章节状态编码。
const (
	BreakdownChapterStatusPending = "pending" // 待拆解
	BreakdownChapterStatusRunning = "running" // 拆解中
	BreakdownChapterStatusSuccess = "success" // 已拆解
	BreakdownChapterStatusFailed  = "failed"  // 失败
)

// 拆书阶段编码（章节拆解 → 六维汇总 → 完成）。
const (
	BreakdownStageChapter   = "chapter"   // 逐章拆解阶段
	BreakdownStageAggregate = "aggregate" // 六维汇总阶段
	BreakdownStageDone      = "done"      // 已完成
)

// 拆书维度编码：2 个章级维度 + 6 个汇总维度 + 全貌评估。
const (
	BreakdownDimensionChapter   = "chapter"   // 章节八维拆解
	BreakdownDimensionOpening   = "opening"   // 开篇四层拆解
	BreakdownDimensionCharacter = "character" // 人物档案
	BreakdownDimensionStructure = "structure" // 结构节拍
	BreakdownDimensionStyle     = "style"     // 文风画像
	BreakdownDimensionCraft     = "craft"     // 创作技巧
	BreakdownDimensionWorldview = "worldview" // 世界观分析
	BreakdownDimensionOverall   = "overall"   // 全貌评估
)

// 创作资产类型编码。
const (
	CraftAssetTypeStyle     = "style"     // 文风画像
	CraftAssetTypeStructure = "structure" // 结构模板
	CraftAssetTypeCharacter = "character" // 人物模板
	CraftAssetTypeCraft     = "craft"     // 技巧清单
	CraftAssetTypeWorldview = "worldview" // 世界观设定模板
	CraftAssetTypeOverall   = "overall"   // 全貌评估
	CraftAssetTypeOpening   = "opening"   // 开篇分析
)

// 创作资产状态编码。
const (
	CraftAssetStatusActive   = "active"   // 可用
	CraftAssetStatusArchived = "archived" // 已归档
)

// BreakdownRunDO 拆书运行持久化对象（一次运行覆盖一本书的逐章拆解与六维汇总）。
type BreakdownRunDO struct {
	BaseDO
	RunULID              string    `json:"run_ulid" gorm:"column:run_ulid;primaryKey;size:40"`                      // 运行 ULID（BKR_ 前缀）
	ProjectULID          string    `json:"project_ulid" gorm:"column:project_ulid;size:40;index"`                   // 来源项目
	UserULID             string    `json:"user_ulid" gorm:"column:user_ulid;size:40;index"`                         // 发起用户
	RunStatusCode        string    `json:"run_status_code" gorm:"column:run_status_code;size:20;index"`             // 运行状态
	StageCode            string    `json:"stage_code" gorm:"column:stage_code;size:20"`                             // 当前阶段：chapter/aggregate/done
	ConfigJSON           string    `json:"config_json" gorm:"column:config_json;type:text"`                         // 运行配置（BreakdownRunConfigDTO）
	TotalChapterCount    int       `json:"total_chapter_count"`                                                     // 目标章节总数
	FinishedChapterCount int       `json:"finished_chapter_count"`                                                  // 已完成章节数
	CurrentIndex         int       `json:"current_index"`                                                           // 当前章节下标（断点续跑）
	TraceID              string    `json:"trace_id" gorm:"column:trace_id;size:40;index"`                           // 链路追踪 ID
	ErrorMessage         string    `json:"error_message" gorm:"column:error_message;size:512"`                      // 失败原因
	PauseRequestedFlag   bool      `json:"pause_requested_flag" gorm:"column:pause_requested_flag;default:false"`   // 已请求暂停
	CancelRequestedFlag  bool      `json:"cancel_requested_flag" gorm:"column:cancel_requested_flag;default:false"` // 已请求取消
	StartedAt            time.Time `json:"started_at" gorm:"column:started_at"`                                     // 开始时间
	FinishedAt           time.Time `json:"finished_at" gorm:"column:finished_at"`                                   // 结束时间
}

// TableName 指定表名。
func (BreakdownRunDO) TableName() string { return "breakdown_runs" }

// BreakdownChapterDO 拆书章节明细持久化对象（一章一行，记录该章的拆解结果）。
type BreakdownChapterDO struct {
	BaseDO
	DetailULID        string `json:"detail_ulid" gorm:"column:detail_ulid;primaryKey;size:40"`            // 明细 ULID（BKC_ 前缀）
	RunULID           string `json:"run_ulid" gorm:"column:run_ulid;size:40;index"`                       // 所属运行
	ProjectULID       string `json:"project_ulid" gorm:"column:project_ulid;size:40;index"`               // 所属项目
	ChapterULID       string `json:"chapter_ulid" gorm:"column:chapter_ulid;size:40;index"`               // 目标章节
	ChapterIndex      int    `json:"chapter_index" gorm:"column:chapter_index"`                           // 章节序号（0 起）
	ChapterName       string `json:"chapter_name" gorm:"column:chapter_name;size:128"`                    // 章节名快照
	ChapterStatusCode string `json:"chapter_status_code" gorm:"column:chapter_status_code;size:16;index"` // 状态：pending/running/success/failed
	DimensionJSON     string `json:"dimension_json" gorm:"column:dimension_json;type:text"`               // 该章各维度产物 JSON
	OutputText        string `json:"output_text" gorm:"column:output_text;type:text"`                     // 章节拆解正文
	ErrorMessage      string `json:"error_message" gorm:"column:error_message;size:512"`                  // 失败原因
	AttemptCount      int    `json:"attempt_count"`                                                       // 尝试次数
	LatencyMs         int64  `json:"latency_ms"`                                                          // 耗时（毫秒）
}

// TableName 指定表名。
func (BreakdownChapterDO) TableName() string { return "breakdown_chapters" }

// CraftAssetDO 创作资产持久化对象（跨作品复用的文风画像 / 结构模板 / 技巧清单等）。
type CraftAssetDO struct {
	BaseDO
	AssetULID         string `json:"asset_ulid" gorm:"column:asset_ulid;primaryKey;size:40"`              // 资产 ULID（AST_ 前缀）
	AssetTypeCode     string `json:"asset_type_code" gorm:"column:asset_type_code;size:16;index"`         // 资产类型：style/structure/character/craft/worldview/overall/opening
	AssetTitle        string `json:"asset_title" gorm:"column:asset_title;size:128"`                      // 资产标题
	ContentText       string `json:"content_text" gorm:"column:content_text;type:text"`                   // 资产正文（可直接复制或作为提示词）
	SourceProjectULID string `json:"source_project_ulid" gorm:"column:source_project_ulid;size:40;index"` // 来源项目（复制解耦，源项目删除后仍存活）
	SourceProjectName string `json:"source_project_name" gorm:"column:source_project_name;size:128"`      // 来源项目名快照
	SourceRunULID     string `json:"source_run_ulid" gorm:"column:source_run_ulid;size:40;index"`         // 来源拆书运行
	ApplyCount        int    `json:"apply_count" gorm:"column:apply_count"`                               // 应用次数
	AssetStatusCode   string `json:"asset_status_code" gorm:"column:asset_status_code;size:16;index"`     // 状态：active/archived
	ApplyProjectULID  string `json:"apply_project_ulid" gorm:"column:apply_project_ulid;size:40"`         // 最近应用到的项目
}

// TableName 指定表名。
func (CraftAssetDO) TableName() string { return "craft_assets" }

// BreakdownRunConfigDTO 拆书运行配置。
type BreakdownRunConfigDTO struct {
	ChapterULIDList    []string `json:"chapter_ulid_list"`    // 指定章节（空则全书按序）
	MaxChapterCount    int      `json:"max_chapter_count"`    // 最多拆解章数（0 不限）
	IncludeOpeningFlag bool     `json:"include_opening_flag"` // 是否做开篇拆解
	ModelULID          string   `json:"model_ulid"`           // 指定模型（空用账号默认）
	SaveAssetFlag      *bool    `json:"save_asset_flag"`      // 是否沉淀创作资产（缺省 true）
	DimensionCodeList  []string `json:"dimension_code_list"`  // 要生成的汇总维度（空则六维全做）
}

// BreakdownRunCreateREQ 创建拆书运行请求。
type BreakdownRunCreateREQ struct {
	ProjectULID string `json:"project_ulid" binding:"required,max=40"` // 来源项目
	BreakdownRunConfigDTO
	AutoStartFlag bool `json:"auto_start_flag"` // 创建后立即执行
}

// BreakdownRunIDREQ 拆书运行操作请求（暂停/继续/取消/重试）。
type BreakdownRunIDREQ struct {
	RunULID string `json:"run_ulid" binding:"required,max=40"` // 运行 ULID
}

// BreakdownRunListREQ 拆书运行列表查询请求。
type BreakdownRunListREQ struct {
	PageREQ
	ProjectULID   string `json:"project_ulid" binding:"omitempty,max=40"`    // 项目过滤
	RunStatusCode string `json:"run_status_code" binding:"omitempty,max=20"` // 状态过滤
}

// BreakdownRunVO 拆书运行视图对象。
type BreakdownRunVO struct {
	RunULID              string `json:"run_ulid"`               // 运行 ULID
	ProjectULID          string `json:"project_ulid"`           // 来源项目
	ProjectName          string `json:"project_name"`           // 项目名
	RunStatusCode        string `json:"run_status_code"`        // 运行状态
	StageCode            string `json:"stage_code"`             // 当前阶段
	TotalChapterCount    int    `json:"total_chapter_count"`    // 章节总数
	FinishedChapterCount int    `json:"finished_chapter_count"` // 已完成章节数
	CurrentIndex         int    `json:"current_index"`          // 当前章节下标
	TraceID              string `json:"trace_id"`               // 链路追踪 ID
	ErrorMessage         string `json:"error_message"`          // 失败原因
	CreatedAt            string `json:"created_at"`             // 创建时间（RFC3339）
	StartedAt            string `json:"started_at"`             // 开始时间（RFC3339）
	FinishedAt           string `json:"finished_at"`            // 结束时间（RFC3339）
}

// BreakdownChapterVO 拆书章节明细视图对象。
type BreakdownChapterVO struct {
	DetailULID        string `json:"detail_ulid"`         // 明细 ULID
	RunULID           string `json:"run_ulid"`            // 所属运行
	ChapterULID       string `json:"chapter_ulid"`        // 章节 ULID
	ChapterIndex      int    `json:"chapter_index"`       // 章节序号
	ChapterName       string `json:"chapter_name"`        // 章节名
	ChapterStatusCode string `json:"chapter_status_code"` // 状态
	OutputText        string `json:"output_text"`         // 拆解正文
	ErrorMessage      string `json:"error_message"`       // 失败原因
	AttemptCount      int    `json:"attempt_count"`       // 尝试次数
	LatencyMs         int64  `json:"latency_ms"`          // 耗时
}

// BreakdownAggregateVO 汇总维度产物视图对象。
type BreakdownAggregateVO struct {
	DimensionCode string `json:"dimension_code"` // 维度编码
	DimensionName string `json:"dimension_name"` // 维度名称
	ContentText   string `json:"content_text"`   // 汇总正文
	AssetULID     string `json:"asset_ulid"`     // 沉淀的资产 ULID（为空未沉淀）
}

// BreakdownRunDetailVO 拆书运行详情（含章节明细、汇总产物与热力图数据）。
type BreakdownRunDetailVO struct {
	BreakdownRunVO
	ChapterList      []BreakdownChapterVO   `json:"chapter_list"`       // 章节明细
	AggregateList    []BreakdownAggregateVO `json:"aggregate_list"`     // 六维汇总产物
	HeatmapValueList []int                  `json:"heatmap_value_list"` // 阶段热力图（每章产出字符数）
}

// CraftAssetVO 创作资产视图对象。
type CraftAssetVO struct {
	AssetULID         string `json:"asset_ulid"`          // 资产 ULID
	AssetTypeCode     string `json:"asset_type_code"`     // 资产类型
	AssetTitle        string `json:"asset_title"`         // 标题
	ContentText       string `json:"content_text"`        // 正文
	SourceProjectULID string `json:"source_project_ulid"` // 来源项目
	SourceProjectName string `json:"source_project_name"` // 来源项目名
	SourceRunULID     string `json:"source_run_ulid"`     // 来源运行
	ApplyCount        int    `json:"apply_count"`         // 应用次数
	AssetStatusCode   string `json:"asset_status_code"`   // 状态
	ApplyProjectULID  string `json:"apply_project_ulid"`  // 最近应用项目
	CreatedAt         string `json:"created_at"`          // 创建时间（RFC3339）
	UpdatedAt         string `json:"updated_at"`          // 更新时间（RFC3339）
}

// CraftAssetListREQ 创作资产列表查询请求。
type CraftAssetListREQ struct {
	AssetTypeCode   string `json:"asset_type_code" binding:"omitempty,max=16"`   // 类型过滤
	AssetStatusCode string `json:"asset_status_code" binding:"omitempty,max=16"` // 状态过滤
	KeywordText     string `json:"keyword_text" binding:"omitempty,max=64"`      // 标题/正文模糊
}

// CraftAssetSaveREQ 创作资产新建/更新请求。
type CraftAssetSaveREQ struct {
	AssetULID     string `json:"asset_ulid" binding:"omitempty,max=40"`                                                              // 资产 ULID（空为新建）
	AssetTypeCode string `json:"asset_type_code" binding:"required,oneof=style structure character craft worldview overall opening"` // 类型
	AssetTitle    string `json:"asset_title" binding:"required,min=1,max=128"`                                                       // 标题
	ContentText   string `json:"content_text" binding:"required,min=1,max=60000"`                                                    // 正文
}

// CraftAssetDeleteREQ 创作资产删除请求。
type CraftAssetDeleteREQ struct {
	AssetULID string `json:"asset_ulid" binding:"required,max=40"` // 资产 ULID
}

// CraftAssetApplyREQ 创作资产应用请求（复制解耦到目标项目；文风资产写入项目 style_text）。
type CraftAssetApplyREQ struct {
	AssetULID     string `json:"asset_ulid" binding:"required,max=40"`                              // 资产 ULID
	ProjectULID   string `json:"project_ulid" binding:"required,max=40"`                            // 目标项目
	ApplyModeCode string `json:"apply_mode_code" binding:"omitempty,oneof=style_prompt asset_copy"` // 应用方式（空按资产类型决定）
}
