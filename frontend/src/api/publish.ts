// 发布导出 API：番茄分类表与整书发布包（对齐 doc/api.md 的发布导出一节）。
import { get, post } from '@/api/http'

/** 番茄分类表条目（男频 14 类 + 女频 9 类） */
export interface NWPublishGenreVo {
  genre_code: string
  genre_name: string
  channel_code: string
  channel_name: string
  sort_order: number
}

/** 发布体检问题条目 */
export interface NWPublishIssueVo {
  level_code: 'error' | 'warn' | 'info'
  issue_text: string
  suggestion_text: string
  chapter_ulid: string
}

/** 导出章节（标题已按「第N章 标题」规整） */
export interface NWPublishChapterVo {
  chapter_ulid: string
  chapter_index: number
  chapter_title: string
  volume_name: string
  content_text: string
  word_count: number
  chapter_status: string
}

/** 整书发布包 */
export interface NWPublishExportVo {
  project_ulid: string
  book_name: string
  author_name: string
  genre_code: string
  genre_name: string
  channel_name: string
  project_status: string
  project_status_name: string
  synopsis_text: string
  total_word_count: number
  volume_count: number
  chapter_count: number
  full_text: string
  chapter_list: NWPublishChapterVo[]
  issue_list: NWPublishIssueVo[]
}

/** 发布导出请求 */
export interface NWPublishExportReqVo {
  project_ulid: string
  author_name?: string
  chapter_ulid_list?: string[]
}

/** 番茄分类表（项目分类选择与导出文案共用） */
export function listPublishGenres(): Promise<NWPublishGenreVo[]> {
  return get<NWPublishGenreVo[]>('/publish/genre/list')
}

/** 导出整书发布包（要素 + 逐章正文 + 全本 TXT + 体检清单） */
export function exportPublish(req: NWPublishExportReqVo): Promise<NWPublishExportVo> {
  return post<NWPublishExportVo>('/publish/export', req)
}
