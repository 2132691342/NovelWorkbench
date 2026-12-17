// 正文实体识别接口封装（字段对齐后端 domain/entity.go）
import { post } from '@/api/http'

/** 实体类型编码（与设定类型对齐，角色额外指向角色卡） */
export type NWEntityTypeCode = 'character' | 'world' | 'rule' | 'item' | 'place' | 'event' | 'note'

/** 实体提及视图对象（对齐 EntityMentionVO） */
export interface NWEntityMentionVo {
  mention_ulid: string
  project_ulid: string
  chapter_ulid: string
  surface_text: string
  entity_type_code: NWEntityTypeCode
  entity_ulid: string
  entity_name: string
  start_offset: number
  end_offset: number
  confidence_value: number
  source_quote_text: string
}

/** 实体抽取请求（对齐 EntityExtractREQ） */
export interface NWEntityExtractReqVo {
  project_ulid: string
  chapter_ulid: string
  content_text?: string
  use_model_flag?: boolean
  persist_flag?: boolean
}

/** 实体抽取结果（对齐 EntityExtractVO） */
export interface NWEntityExtractVo {
  project_ulid: string
  chapter_ulid: string
  mention_list: NWEntityMentionVo[]
  mention_count: number
  entity_count: number
  model_used_flag: boolean
}

/** 实体列表查询请求（对齐 EntityMentionListREQ） */
export interface NWEntityListReqVo {
  project_ulid: string
  chapter_ulid: string
  entity_type_code?: string
}

/** 抽取章节正文实体（规则匹配优先，可选模型补齐） */
export function extractEntities(req: NWEntityExtractReqVo): Promise<NWEntityExtractVo> {
  return post<NWEntityExtractVo>('/entity/extract', req)
}

/** 查询章节已落库实体提及 */
export function listEntityMentions(req: NWEntityListReqVo): Promise<NWEntityMentionVo[]> {
  return post<NWEntityMentionVo[]>('/entity/list', req)
}

/** 实体类型中文名 */
export const ENTITY_TYPE_LABEL_MAP: Record<string, string> = {
  character: '角色',
  world: '世界',
  rule: '规则',
  item: '物品',
  place: '地点',
  event: '事件',
  note: '笔记'
}
