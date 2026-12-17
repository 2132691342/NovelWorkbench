// 本文件实现正文实体抽取的确定性匹配与模型补全解析：
// 先按角色卡与设定条目的名称/别名做最长匹配定位区间，再吸收模型补出的未命中专名。

package ai

import (
	"encoding/json"
	"sort"
	"strings"
)

// 实体类型编码（与 domain.EntityType* 保持一致，ai 包不反向依赖领域枚举）。
const (
	EntityTypeCharacter = "character" // 角色
	EntityTypeWorld     = "world"     // 世界规则
	EntityTypeRule      = "rule"      // 体系法则
	EntityTypeItem      = "item"      // 物品
	EntityTypePlace     = "place"     // 地点
	EntityTypeEvent     = "event"     // 事件
)

// EntityLexiconItem 词表条目：一个可被正文命中的实体表面名。
type EntityLexiconItem struct {
	SurfaceText     string  // 表面文本（姓名或别名）
	EntityTypeCode  string  // 实体类型
	EntityULID      string  // 指向角色卡或设定条目
	ConfidenceValue float64 // 置信度（名称 0.9 / 别名 0.75）
}

// ExtractedMention 一条抽取结果（偏移以 rune 计，左闭右开）。
type ExtractedMention struct {
	SurfaceText     string  // 正文中的原始文本
	EntityTypeCode  string  // 实体类型
	EntityULID      string  // 指向角色卡或设定条目（模型补全未命中时为空）
	StartOffset     int     // 起始偏移（rune）
	EndOffset       int     // 结束偏移（rune）
	ConfidenceValue float64 // 置信度
	SourceQuoteText string  // 原文上下文短引
}

// ModelEntityItem 模型补全返回的一条实体（只含表面名、类型与原文短引）。
type ModelEntityItem struct {
	SurfaceText    string `json:"surface_text"`
	EntityTypeCode string `json:"entity_type_code"`
	QuoteText      string `json:"quote_text"`
}

// normalizeEntityType 把模型可能给出的中文或大小写混杂类型归一为合法编码，无法识别返回空串。
func normalizeEntityType(value string) string {
	trimmed := strings.ToLower(strings.TrimSpace(value))
	switch trimmed {
	case "character", "角色", "人物", "person":
		return EntityTypeCharacter
	case "world", "世界", "世界观":
		return EntityTypeWorld
	case "rule", "规则", "体系", "法则":
		return EntityTypeRule
	case "item", "物品", "道具", "功法":
		return EntityTypeItem
	case "place", "地点", "场景":
		return EntityTypePlace
	case "event", "事件", "组织":
		return EntityTypeEvent
	default:
		return ""
	}
}

// extractQuote 取命中位置前后各 12 个 rune 的原文上下文（超短文本直接返回全文）。
func extractQuote(runes []rune, start, end int) string {
	left := start - 12
	if left < 0 {
		left = 0
	}
	right := end + 12
	if right > len(runes) {
		right = len(runes)
	}
	return strings.TrimSpace(string(runes[left:right]))
}

// ExtractEntityMentions 按词表在正文中做最长匹配定位实体区间（非重叠、按偏移升序）。
func ExtractEntityMentions(contentText string, lexicon []EntityLexiconItem) []ExtractedMention {
	runes := []rune(contentText)
	if len(runes) == 0 || len(lexicon) == 0 {
		return []ExtractedMention{}
	}
	// 词表按表面名长度降序：长名优先，避免「林澈」吃掉「林澈之母」这类更长专名
	itemList := make([]EntityLexiconItem, 0, len(lexicon))
	seen := make(map[string]bool, len(lexicon))
	for _, item := range lexicon {
		surface := strings.TrimSpace(item.SurfaceText)
		if surface == "" {
			continue
		}
		key := item.EntityTypeCode + "\x1f" + surface
		if seen[key] {
			continue
		}
		seen[key] = true
		item.SurfaceText = surface
		if item.ConfidenceValue <= 0 {
			item.ConfidenceValue = 0.9
		}
		itemList = append(itemList, item)
	}
	sort.SliceStable(itemList, func(i, j int) bool {
		leftLen := len([]rune(itemList[i].SurfaceText))
		rightLen := len([]rune(itemList[j].SurfaceText))
		if leftLen != rightLen {
			return leftLen > rightLen
		}
		if itemList[i].EntityTypeCode != itemList[j].EntityTypeCode {
			return itemList[i].EntityTypeCode < itemList[j].EntityTypeCode
		}
		return itemList[i].SurfaceText < itemList[j].SurfaceText
	})
	mentionList := make([]ExtractedMention, 0, 16)
	for index := 0; index < len(runes); {
		matched := false
		for i := range itemList {
			surfaceRunes := []rune(itemList[i].SurfaceText)
			length := len(surfaceRunes)
			if index+length > len(runes) {
				continue
			}
			if string(runes[index:index+length]) != itemList[i].SurfaceText {
				continue
			}
			mentionList = append(mentionList, ExtractedMention{
				SurfaceText:     itemList[i].SurfaceText,
				EntityTypeCode:  itemList[i].EntityTypeCode,
				EntityULID:      itemList[i].EntityULID,
				StartOffset:     index,
				EndOffset:       index + length,
				ConfidenceValue: itemList[i].ConfidenceValue,
				SourceQuoteText: extractQuote(runes, index, index+length),
			})
			index += length
			matched = true
			break
		}
		if !matched {
			index++
		}
	}
	return mentionList
}

// ParseModelEntityItems 解析模型返回的实体清单 JSON：容忍代码围栏与前后解释，非法返回空列表。
func ParseModelEntityItems(replyText string) []ModelEntityItem {
	trimmed := strings.TrimSpace(replyText)
	start := strings.Index(trimmed, "[")
	end := strings.LastIndex(trimmed, "]")
	if start < 0 || end <= start {
		return []ModelEntityItem{}
	}
	var items []ModelEntityItem
	if err := json.Unmarshal([]byte(trimmed[start:end+1]), &items); err != nil {
		return []ModelEntityItem{}
	}
	result := make([]ModelEntityItem, 0, len(items))
	for i := range items {
		surface := strings.TrimSpace(items[i].SurfaceText)
		entityType := normalizeEntityType(items[i].EntityTypeCode)
		if surface == "" || entityType == "" {
			continue
		}
		result = append(result, ModelEntityItem{
			SurfaceText:    surface,
			EntityTypeCode: entityType,
			QuoteText:      strings.TrimSpace(items[i].QuoteText),
		})
	}
	return result
}

// MergeModelMentions 把模型补全的专名并入确定性结果：跳过与既有区间重叠或重复的项，置信度记 0.6。
func MergeModelMentions(contentText string, existing []ExtractedMention, items []ModelEntityItem) []ExtractedMention {
	runes := []rune(contentText)
	merged := append([]ExtractedMention(nil), existing...)
	existingKeys := make(map[string]bool, len(existing))
	for i := range existing {
		existingKeys[existing[i].EntityTypeCode+"\x1f"+existing[i].SurfaceText] = true
	}
	for _, item := range items {
		key := item.EntityTypeCode + "\x1f" + item.SurfaceText
		if existingKeys[key] {
			continue
		}
		surfaceRunes := []rune(item.SurfaceText)
		if len(surfaceRunes) == 0 || len(surfaceRunes) > len(runes) {
			continue
		}
		offset := indexOfRunes(runes, surfaceRunes)
		if offset < 0 {
			continue
		}
		end := offset + len(surfaceRunes)
		if overlapsAny(merged, offset, end) {
			continue
		}
		merged = append(merged, ExtractedMention{
			SurfaceText:     item.SurfaceText,
			EntityTypeCode:  item.EntityTypeCode,
			EntityULID:      "",
			StartOffset:     offset,
			EndOffset:       end,
			ConfidenceValue: 0.6,
			SourceQuoteText: extractQuote(runes, offset, end),
		})
		existingKeys[key] = true
	}
	sort.SliceStable(merged, func(i, j int) bool {
		if merged[i].StartOffset != merged[j].StartOffset {
			return merged[i].StartOffset < merged[j].StartOffset
		}
		return merged[i].EndOffset < merged[j].EndOffset
	})
	return merged
}

// indexOfRunes 在 rune 切片中查找子串首次出现位置（未找到返回 -1）。
func indexOfRunes(text, sub []rune) int {
	if len(sub) == 0 || len(sub) > len(text) {
		return -1
	}
	for i := 0; i+len(sub) <= len(text); i++ {
		if string(text[i:i+len(sub)]) == string(sub) {
			return i
		}
	}
	return -1
}

// overlapsAny 判断区间是否与既有提及重叠。
func overlapsAny(mentionList []ExtractedMention, start, end int) bool {
	for i := range mentionList {
		if start < mentionList[i].EndOffset && end > mentionList[i].StartOffset {
			return true
		}
	}
	return false
}
