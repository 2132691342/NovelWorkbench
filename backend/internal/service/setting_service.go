// 本文件实现应用配置业务：默认配置播种、白名单查询与更新。

package service

import (
	"context"
	"strconv"
	"strings"

	"github.com/2132691342/NovelWorkbench/backend/internal/ai/check"
	"github.com/2132691342/NovelWorkbench/backend/internal/domain"
	"github.com/2132691342/NovelWorkbench/backend/internal/pkg"
	"github.com/2132691342/NovelWorkbench/backend/internal/repo"
)

// settingDefaultList 启动播种的默认配置（键白名单与其默认值、说明的唯一来源）。
var settingDefaultList = []domain.AppSettingDO{
	{SettingKey: "rag_top_k", SettingValue: "6", SettingDesc: "知识库检索默认召回条数（1-20）"},
	{SettingKey: "daily_word_goal", SettingValue: "2000", SettingDesc: "每日写作目标字数（100-100000）"},
	{SettingKey: "audit_retention_days", SettingValue: "30", SettingDesc: "审计日志留存天数（1-365）"},
	{SettingKey: "audit_purge_hour", SettingValue: "3", SettingDesc: "审计日志每日清理时刻（0-23，本地时区整点）"},
	{SettingKey: "craft_rule_hook_interval_words", SettingValue: "500", SettingDesc: "工艺规则：钩子间隔字数（50-5000）"},
	{SettingKey: "craft_rule_thrill_interval_words", SettingValue: "300", SettingDesc: "工艺规则：爽点间隔字数（50-5000）"},
	{SettingKey: "craft_rule_suspense_interval_words", SettingValue: "1200", SettingDesc: "工艺规则：悬念间隔字数（100-8000）"},
	{SettingKey: "craft_rule_paragraph_min_runes", SettingValue: "40", SettingDesc: "工艺规则：叙事段最少字数（10-200）"},
	{SettingKey: "craft_rule_paragraph_max_runes", SettingValue: "120", SettingDesc: "工艺规则：叙事段最多字数（40-500）"},
	{SettingKey: "craft_rule_surprise_word_per_words", SettingValue: "3000", SettingDesc: "工艺规则：惊喜词间隔字数（100-20000）"},
	{SettingKey: "craft_rule_golden_action_words", SettingValue: "200", SettingDesc: "工艺规则：开篇动作红线字数（50-2000）"},
	{SettingKey: "craft_rule_golden_hook_words", SettingValue: "300", SettingDesc: "工艺规则：开篇钩子红线字数（50-3000）"},
	{SettingKey: "craft_rule_golden_conflict_words", SettingValue: "800", SettingDesc: "工艺规则：开篇冲突红线字数（100-5000）"},
	{SettingKey: "craft_rule_breakpoint_percent", SettingValue: "80", SettingDesc: "工艺规则：断章位置百分比（10-100）"},
	{SettingKey: "craft_rule_dialogue_ratio_percent", SettingValue: "25", SettingDesc: "工艺规则：对白占比下限百分数（0-100）"},
}

// settingKeyRetiredChatHistory 已下线的配置键：历史改为全量注入后不再有注入条数概念。
const settingKeyRetiredChatHistory = "chat_history_count"

// settingRangeMap 配置值合法区间（最小、最大）。
var settingRangeMap = map[string][2]int{
	"rag_top_k":                          {1, 20},
	"daily_word_goal":                    {100, 100000},
	"audit_retention_days":               {1, 365},
	"audit_purge_hour":                   {0, 23},
	"craft_rule_hook_interval_words":     {50, 5000},
	"craft_rule_thrill_interval_words":   {50, 5000},
	"craft_rule_suspense_interval_words": {100, 8000},
	"craft_rule_paragraph_min_runes":     {10, 200},
	"craft_rule_paragraph_max_runes":     {40, 500},
	"craft_rule_surprise_word_per_words": {100, 20000},
	"craft_rule_golden_action_words":     {50, 2000},
	"craft_rule_golden_hook_words":       {50, 3000},
	"craft_rule_golden_conflict_words":   {100, 5000},
	"craft_rule_breakpoint_percent":      {10, 100},
	"craft_rule_dialogue_ratio_percent":  {0, 100},
}

// SettingService 应用配置业务：默认值播种、查询与更新（值须为正整数）。
type SettingService struct {
	settingRepo *repo.SettingRepo // 应用配置仓储
}

// NewSettingService 构造应用配置服务。
func NewSettingService(settingRepo *repo.SettingRepo) *SettingService {
	return &SettingService{settingRepo: settingRepo}
}

// SeedDefaults 播种默认配置（幂等：按 setting_key 查缺补插）。
func (s *SettingService) SeedDefaults(ctx context.Context) error {
	for _, item := range settingDefaultList {
		existing, err := s.settingRepo.GetByKey(ctx, item.SettingKey)
		if err != nil {
			return err
		}
		if existing != nil {
			if existing.SettingDesc != item.SettingDesc {
				if err := s.settingRepo.UpdateDescription(ctx, item.SettingKey, item.SettingDesc); err != nil {
					return err
				}
			}
			continue
		}
		do := &domain.AppSettingDO{
			SettingULID:  pkg.NewULID(domain.IDPrefixSetting),
			SettingKey:   item.SettingKey,
			SettingValue: item.SettingValue,
			SettingDesc:  item.SettingDesc,
		}
		if err := s.settingRepo.Create(ctx, do); err != nil {
			return err
		}
	}
	// 已下线的内置配置项：历史改用全量注入后，chat_history_count 不再被任何代码读取
	return s.settingRepo.DeleteByKey(ctx, settingKeyRetiredChatHistory)
}

// settingTypeMap 配置值类型（int/bool/text）：决定设置页用数字输入、开关还是文本框。
var settingTypeMap = map[string]string{
	"rag_top_k":                          domain.SettingValueTypeInt,
	"daily_word_goal":                    domain.SettingValueTypeInt,
	"audit_retention_days":               domain.SettingValueTypeInt,
	"audit_purge_hour":                   domain.SettingValueTypeInt,
	"craft_rule_hook_interval_words":     domain.SettingValueTypeInt,
	"craft_rule_thrill_interval_words":   domain.SettingValueTypeInt,
	"craft_rule_suspense_interval_words": domain.SettingValueTypeInt,
	"craft_rule_paragraph_min_runes":     domain.SettingValueTypeInt,
	"craft_rule_paragraph_max_runes":     domain.SettingValueTypeInt,
	"craft_rule_surprise_word_per_words": domain.SettingValueTypeInt,
	"craft_rule_golden_action_words":     domain.SettingValueTypeInt,
	"craft_rule_golden_hook_words":       domain.SettingValueTypeInt,
	"craft_rule_golden_conflict_words":   domain.SettingValueTypeInt,
	"craft_rule_breakpoint_percent":      domain.SettingValueTypeInt,
	"craft_rule_dialogue_ratio_percent":  domain.SettingValueTypeInt,
}

// List 查询全部配置（附带默认值、值类型与合法区间，供设置页按类型渲染与就地校验）。
func (s *SettingService) List(ctx context.Context) ([]domain.SettingVO, error) {
	dos, err := s.settingRepo.List(ctx)
	if err != nil {
		return nil, err
	}
	vos := make([]domain.SettingVO, 0, len(dos))
	for i := range dos {
		vos = append(vos, toSettingVO(&dos[i]))
	}
	return vos, nil
}

// toSettingVO 组装配置视图对象（白名单外的历史键按纯文本下发，不带默认值与区间）。
func toSettingVO(do *domain.AppSettingDO) domain.SettingVO {
	vo := domain.SettingVO{
		SettingKey:       do.SettingKey,
		SettingValue:     do.SettingValue,
		SettingDesc:      do.SettingDesc,
		SettingValueType: domain.SettingValueTypeText,
	}
	if valueType, ok := settingTypeMap[do.SettingKey]; ok {
		vo.SettingValueType = valueType
	}
	if valueRange, ok := settingRangeMap[do.SettingKey]; ok {
		vo.SettingValueMin = valueRange[0]
		vo.SettingValueMax = valueRange[1]
	}
	for _, item := range settingDefaultList {
		if item.SettingKey == do.SettingKey {
			vo.SettingDefaultText = item.SettingValue
			break
		}
	}
	return vo
}

// craftRuleSetOf 读取应用配置里的工艺规则覆盖值并构造规则库快照（读取失败回退内置默认）。
// 章节体检、对话工具与工作流体检共用此函数，保证三处分数口径一致。
func craftRuleSetOf(ctx context.Context, settingRepo *repo.SettingRepo) check.RuleSet {
	overrideMap := map[string]string{}
	// 配置文件兜底：configs/craft_rules.json 提供公开可版本化的默认规则文件
	if fileMap, err := loadCraftRuleFile(); err == nil {
		for key, value := range fileMap {
			overrideMap["craft_rule_"+key] = value
		}
	}
	if settingRepo != nil {
		if dos, err := settingRepo.List(ctx); err == nil {
			for i := range dos {
				if strings.HasPrefix(dos[i].SettingKey, "craft_rule_") {
					overrideMap[dos[i].SettingKey] = dos[i].SettingValue
				}
			}
		}
	}
	return check.ApplyRuleOverrides(overrideMap)
}

// loadCraftRuleFile 读取公开规则文件 configs/craft_rules.json（文件不存在或非法返回空表）。
func loadCraftRuleFile() (map[string]string, error) {
	return check.LoadRuleFile(check.DefaultRuleFilePath()), nil
}

// Update 更新配置值（键须在白名单内，值须为正整数）。
func (s *SettingService) Update(ctx context.Context, req *domain.SettingUpdateREQ) (domain.SettingVO, error) {
	if !settingKeyAllowed(req.SettingKey) {
		return domain.SettingVO{}, pkg.NewBizError(domain.RespCodeInvalidParam, "不支持的配置键")
	}
	value, err := strconv.Atoi(req.SettingValue)
	if err != nil {
		return domain.SettingVO{}, pkg.NewBizError(domain.RespCodeInvalidParam, "配置值须为整数")
	}
	valueRange, ok := settingRangeMap[req.SettingKey]
	if !ok || value < valueRange[0] || value > valueRange[1] {
		return domain.SettingVO{}, pkg.NewBizError(domain.RespCodeInvalidParam, "配置值超出允许范围")
	}
	existing, err := s.settingRepo.GetByKey(ctx, req.SettingKey)
	if err != nil {
		return domain.SettingVO{}, err
	}
	if existing == nil {
		return domain.SettingVO{}, pkg.NewBizError(domain.RespCodeNotFound, "配置不存在")
	}
	if err := s.settingRepo.UpdateValue(ctx, req.SettingKey, req.SettingValue); err != nil {
		return domain.SettingVO{}, err
	}
	// 返回与列表同构的视图（含默认值/类型/区间），前端可直接用它替换草稿基准
	return toSettingVO(&domain.AppSettingDO{
		SettingKey:   req.SettingKey,
		SettingValue: req.SettingValue,
		SettingDesc:  existing.SettingDesc,
	}), nil
}

// settingKeyAllowed 判断配置键是否在白名单内。
func settingKeyAllowed(settingKey string) bool {
	for _, item := range settingDefaultList {
		if item.SettingKey == settingKey {
			return true
		}
	}
	return false
}
