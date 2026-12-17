// 拆书流水线与创作资产接口封装（字段对齐后端 domain/breakdown.go）
import { get, post } from '@/api/http'
import type { NWPageDto } from './contracts'

/** 拆书运行状态 */
export type NWBreakdownRunStatus =
  | 'queued'
  | 'running'
  | 'succeeded'
  | 'failed'
  | 'canceled'
  | 'paused'

/** 拆书章节状态 */
export type NWBreakdownChapterStatus = 'pending' | 'running' | 'success' | 'failed'

/** 创作资产类型 */
export type NWCraftAssetType =
  | 'style'
  | 'structure'
  | 'character'
  | 'craft'
  | 'worldview'
  | 'overall'
  | 'opening'

/** 拆书运行配置（对齐 BreakdownRunConfigDTO） */
export interface NWBreakdownRunConfigVo {
  chapter_ulid_list?: string[]
  max_chapter_count?: number
  include_opening_flag?: boolean
  model_ulid?: string
  save_asset_flag?: boolean
  dimension_code_list?: string[]
}

/** 创建拆书运行请求（对齐 BreakdownRunCreateREQ） */
export interface NWBreakdownRunCreateReqVo extends NWBreakdownRunConfigVo {
  project_ulid: string
  auto_start_flag?: boolean
}

/** 拆书运行视图（对齐 BreakdownRunVO） */
export interface NWBreakdownRunVo {
  run_ulid: string
  project_ulid: string
  project_name: string
  run_status_code: NWBreakdownRunStatus
  stage_code: string
  total_chapter_count: number
  finished_chapter_count: number
  current_index: number
  trace_id: string
  error_message: string
  created_at: string
  started_at: string
  finished_at: string
}

/** 拆书章节明细视图（对齐 BreakdownChapterVO） */
export interface NWBreakdownChapterVo {
  detail_ulid: string
  run_ulid: string
  chapter_ulid: string
  chapter_index: number
  chapter_name: string
  chapter_status_code: NWBreakdownChapterStatus
  output_text: string
  error_message: string
  attempt_count: number
  latency_ms: number
}

/** 汇总维度产物视图（对齐 BreakdownAggregateVO） */
export interface NWBreakdownAggregateVo {
  dimension_code: string
  dimension_name: string
  content_text: string
  asset_ulid: string
}

/** 拆书运行详情（对齐 BreakdownRunDetailVO） */
export interface NWBreakdownRunDetailVo extends NWBreakdownRunVo {
  chapter_list: NWBreakdownChapterVo[]
  aggregate_list: NWBreakdownAggregateVo[]
  heatmap_value_list: number[]
}

/** 拆书运行列表查询请求（对齐 BreakdownRunListREQ） */
export interface NWBreakdownRunListReqVo {
  page_num: number
  page_size: number
  project_ulid?: string
  run_status_code?: string
}

/** 创作资产视图（对齐 CraftAssetVO） */
export interface NWCraftAssetVo {
  asset_ulid: string
  asset_type_code: NWCraftAssetType
  asset_title: string
  content_text: string
  source_project_ulid: string
  source_project_name: string
  source_run_ulid: string
  apply_count: number
  asset_status_code: string
  apply_project_ulid: string
  created_at: string
  updated_at: string
}

/** 创作资产保存请求（对齐 CraftAssetSaveREQ） */
export interface NWCraftAssetSaveReqVo {
  asset_ulid?: string
  asset_type_code: NWCraftAssetType
  asset_title: string
  content_text: string
}

/** 创作资产列表查询请求（对齐 CraftAssetListREQ） */
export interface NWCraftAssetListReqVo {
  asset_type_code?: string
  asset_status_code?: string
  keyword_text?: string
}

/** 创作资产应用请求（对齐 CraftAssetApplyREQ） */
export interface NWCraftAssetApplyReqVo {
  asset_ulid: string
  project_ulid: string
  apply_mode_code?: 'style_prompt' | 'asset_copy'
}

/** 创建拆书运行 */
export function createBreakdownRun(req: NWBreakdownRunCreateReqVo): Promise<NWBreakdownRunVo> {
  return post<NWBreakdownRunVo>('/breakdown/run/create', req)
}

/** 拆书运行分页列表 */
export function listBreakdownRuns(
  req: NWBreakdownRunListReqVo
): Promise<NWPageDto<NWBreakdownRunVo>> {
  return post<NWPageDto<NWBreakdownRunVo>>('/breakdown/run/list', req)
}

/** 拆书运行详情（含章节明细、汇总产物与热力图） */
export function getBreakdownRunDetail(runUlid: string): Promise<NWBreakdownRunDetailVo> {
  return get<NWBreakdownRunDetailVo>(`/breakdown/run/detail/${encodeURIComponent(runUlid)}`)
}

/** 暂停拆书运行 */
export function pauseBreakdownRun(runUlid: string): Promise<NWBreakdownRunVo> {
  return post<NWBreakdownRunVo>('/breakdown/run/pause', { run_ulid: runUlid })
}

/** 继续拆书运行 */
export function resumeBreakdownRun(runUlid: string): Promise<NWBreakdownRunVo> {
  return post<NWBreakdownRunVo>('/breakdown/run/resume', { run_ulid: runUlid })
}

/** 取消拆书运行 */
export function cancelBreakdownRun(runUlid: string): Promise<NWBreakdownRunVo> {
  return post<NWBreakdownRunVo>('/breakdown/run/cancel', { run_ulid: runUlid })
}

/** 重试拆书运行 */
export function retryBreakdownRun(runUlid: string): Promise<NWBreakdownRunVo> {
  return post<NWBreakdownRunVo>('/breakdown/run/retry', { run_ulid: runUlid })
}

/** 查询创作资产列表 */
export function listCraftAssets(req: NWCraftAssetListReqVo): Promise<NWCraftAssetVo[]> {
  return post<NWCraftAssetVo[]>('/craft/asset/list', req)
}

/** 新建/更新创作资产 */
export function saveCraftAsset(req: NWCraftAssetSaveReqVo): Promise<NWCraftAssetVo> {
  return post<NWCraftAssetVo>('/craft/asset/save', req)
}

/** 删除创作资产 */
export function deleteCraftAsset(assetUlid: string): Promise<null> {
  return post<null>('/craft/asset/delete', { asset_ulid: assetUlid })
}

/** 把创作资产应用到项目 */
export function applyCraftAsset(req: NWCraftAssetApplyReqVo): Promise<NWCraftAssetVo> {
  return post<NWCraftAssetVo>('/craft/asset/apply', req)
}

/** 资产类型中文名 */
export const CRAFT_ASSET_TYPE_LABEL_MAP: Record<string, string> = {
  style: '文风画像',
  structure: '结构模板',
  character: '人物模板',
  craft: '技巧清单',
  worldview: '世界观设定',
  overall: '全貌评估',
  opening: '开篇分析'
}

/** 拆书运行状态中文名 */
export const BREAKDOWN_STATUS_LABEL_MAP: Record<string, string> = {
  queued: '待执行',
  running: '执行中',
  succeeded: '已完成',
  failed: '失败',
  canceled: '已取消',
  paused: '已暂停'
}

/** 拆书阶段中文名 */
export const BREAKDOWN_STAGE_LABEL_MAP: Record<string, string> = {
  chapter: '逐章拆解',
  aggregate: '六维汇总',
  done: '已完成'
}
