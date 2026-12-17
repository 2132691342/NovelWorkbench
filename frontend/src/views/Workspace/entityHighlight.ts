// CodeMirror 6 实体高亮与对话高亮扩展：按 rune 偏移给正文区间套上装饰标记。
import { StateEffect, StateField, type Extension, type Range } from '@codemirror/state'
import { Decoration, EditorView, ViewPlugin, type DecorationSet, type ViewUpdate } from '@codemirror/view'
import type { NWEntityMentionVo } from '@/api/entity'

/** 实体高亮设置：是否启用与样式类型 */
export interface EntityHighlightOptions {
  enabled: boolean
  style_code: 'underline' | 'highlight' | 'italic' | 'bold'
}

/** 设置实体提及列表的 StateEffect */
export const setEntityMentionsEffect = StateEffect.define<NWEntityMentionVo[]>()

/** 设置高亮选项的 StateEffect */
export const setEntityHighlightOptionsEffect = StateEffect.define<EntityHighlightOptions>()

/** 实体提及状态（保存当前提及与选项） */
interface EntityState {
  mention_list: NWEntityMentionVo[]
  options: EntityHighlightOptions
}

/** 实体类型对应的 CSS 类名 */
function entityClassOf(entityTypeCode: string): string {
  switch (entityTypeCode) {
    case 'character':
      return 'cm-nw-entity-character'
    case 'place':
      return 'cm-nw-entity-place'
    case 'item':
      return 'cm-nw-entity-item'
    case 'rule':
    case 'world':
      return 'cm-nw-entity-rule'
    case 'event':
      return 'cm-nw-entity-event'
    default:
      return 'cm-nw-entity-other'
  }
}

/** 把 rune 偏移换算为文档字符偏移（CodeMirror 偏移按 UTF-16 code unit） */
function runeOffsetToDocOffset(doc: string, runeOffset: number): number {
  if (runeOffset <= 0) return 0
  let runeCount = 0
  let docOffset = 0
  for (const char of doc) {
    if (runeCount >= runeOffset) return docOffset
    runeCount += 1
    docOffset += char.length
  }
  return doc.length
}

/** 构造实体装饰集合（越界或无效区间直接跳过，不抛错） */
function buildEntityDecorations(
  doc: string,
  mentionList: NWEntityMentionVo[],
  options: EntityHighlightOptions
): DecorationSet {
  if (!options.enabled || mentionList.length === 0) return Decoration.none
  const rangeList: Range<Decoration>[] = []
  const docLength = doc.length
  for (const mention of mentionList) {
    const from = runeOffsetToDocOffset(doc, mention.start_offset)
    const to = runeOffsetToDocOffset(doc, mention.end_offset)
    if (from < 0 || to <= from || to > docLength) continue
    const classList = ['cm-nw-entity', entityClassOf(mention.entity_type_code)]
    if (options.style_code === 'highlight') classList.push('is-highlight')
    if (options.style_code === 'italic') classList.push('is-italic')
    if (options.style_code === 'bold') classList.push('is-bold')
    rangeList.push(
      Decoration.mark({
        class: classList.join(' '),
        attributes: {
          title: `${mention.entity_name || mention.surface_text}（${mention.entity_type_code}）`,
          'data-entity-ulid': mention.entity_ulid || ''
        }
      }).range(from, to)
    )
  }
  return Decoration.set(rangeList, true)
}

/** 实体高亮 StateField：文档变化时重建装饰，选项或提及更新时重算 */
export const entityHighlightField = StateField.define<{
  state: EntityState
  decorations: DecorationSet
}>({
  create() {
    return {
      state: { mention_list: [], options: { enabled: true, style_code: 'underline' } },
      decorations: Decoration.none
    }
  },
  update(value, tr) {
    let nextState = value.state
    let changed = false
    for (const effect of tr.effects) {
      if (effect.is(setEntityMentionsEffect)) {
        nextState = { ...nextState, mention_list: effect.value }
        changed = true
      }
      if (effect.is(setEntityHighlightOptionsEffect)) {
        nextState = { ...nextState, options: effect.value }
        changed = true
      }
    }
    if (changed || tr.docChanged) {
      return {
        state: nextState,
        decorations: buildEntityDecorations(tr.state.doc.toString(), nextState.mention_list, nextState.options)
      }
    }
    return value
  },
  provide: (field) => EditorView.decorations.from(field, (value) => value.decorations)
})

/** 对话高亮扩展：用 ViewPlugin 给中文引号内的对白加上底色装饰 */
const dialogueHighlightPlugin = ViewPlugin.fromClass(
  class {
    decorations: DecorationSet
    constructor(view: EditorView) {
      this.decorations = this.build(view)
    }
    update(update: ViewUpdate) {
      if (update.docChanged || update.viewportChanged) {
        this.decorations = this.build(update.view)
      }
    }
    build(view: EditorView): DecorationSet {
      const rangeList: Range<Decoration>[] = []
      const doc = view.state.doc.toString()
      const pattern = /“([^”]{1,400})”|「([^」]{1,400})」/g
      let match: RegExpExecArray | null
      while ((match = pattern.exec(doc)) !== null) {
        rangeList.push(
          Decoration.mark({ class: 'cm-nw-dialogue' }).range(match.index, match.index + match[0].length)
        )
      }
      return Decoration.set(rangeList, true)
    }
  },
  { decorations: (plugin) => plugin.decorations }
)

/** 构造完整编辑器装饰扩展（实体高亮 + 可选对话高亮） */
export function createHighlightExtension(enableDialogue = true): Extension {
  return enableDialogue ? [entityHighlightField, dialogueHighlightPlugin] : [entityHighlightField]
}
