<!-- 章节编辑器：CodeMirror 正文编辑、排版设置、实体高亮与防抖自动保存。 -->
<script setup lang="ts">
  import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
  import { Compartment, EditorState } from '@codemirror/state'
  import {
    EditorView,
    drawSelection,
    highlightActiveLine,
    highlightActiveLineGutter,
    keymap,
    lineNumbers
  } from '@codemirror/view'
  import { defaultKeymap, history, historyKeymap, indentWithTab } from '@codemirror/commands'
  import { defaultHighlightStyle, syntaxHighlighting } from '@codemirror/language'
  import { markdown } from '@codemirror/lang-markdown'
  import { updateChapter } from '@/api/chapter'
  import { extractEntities, type NWEntityMentionVo } from '@/api/entity'
  import type { NWChapterDetailVo } from '@/api/contracts'
  import { useEditorSettings } from './editorSettings'
  import {
    createHighlightExtension,
    setEntityHighlightOptionsEffect,
    setEntityMentionsEffect
  } from './entityHighlight'
  import { countWords } from './wordCount'

  const props = defineProps<{ chapter: NWChapterDetailVo | null }>()

  const emit = defineEmits<{
    'save-success': [
      payload: {
        chapter_ulid: string
        chapter_name: string
        word_count: number
        chapter_status: string
      }
    ]
    'word-count-change': [wordCount: number]
    'ai-continue': []
    'ai-polish': []
    'ai-summary': []
    'open-snapshot': []
    'entity-count-change': [mentionList: NWEntityMentionVo[]]
  }>()

  /** 自动保存防抖时长（毫秒） */
  const SAVE_DEBOUNCE_MS = 2000

  type SaveStatus = 'idle' | 'saving' | 'saved' | 'failed'

  const editorHost = ref<HTMLDivElement | null>(null)
  const minimapHost = ref<HTMLDivElement | null>(null)
  const chapterName = ref('')
  const summaryText = ref('')
  const chapterStatus = ref('draft')
  const contentText = ref('')
  const saveStatus = ref<SaveStatus>('idle')
  const summaryCollapsed = ref(true)
  const dirtyFlag = ref(false)
  const mentionList = ref<NWEntityMentionVo[]>([])
  const entityLoading = ref(false)

  const editorSettings = useEditorSettings()

  let editorView: EditorView | null = null
  let saveTimer: number | null = null
  let applyingContentFlag = false
  let entityTimer: number | null = null
  /** 主题与高亮分隔位：设置变化时只重配对应扩展，不销毁编辑器 */
  const themeCompartment = new Compartment()
  const highlightCompartment = new Compartment()
  const typographyVisible = ref(false)

  const liveWordCount = computed(() => countWords(contentText.value))

  const saveStatusText = computed(() => {
    if (saveStatus.value === 'saving') return '保存中…'
    if (saveStatus.value === 'saved') return '已保存'
    if (saveStatus.value === 'failed') return '保存失败'
    return dirtyFlag.value ? '未保存' : '已保存'
  })

  /** 实体类型汇总（顶部小徽标展示） */
  const entitySummary = computed(() => {
    const countMap = new Map<string, number>()
    for (const mention of mentionList.value) {
      countMap.set(mention.entity_type_code, (countMap.get(mention.entity_type_code) ?? 0) + 1)
    }
    return [...countMap.entries()].map(([typeCode, count]) => ({ typeCode, count }))
  })

  /** CodeMirror 主题：颜色全部走设计令牌，排版参数跟随编辑器设置 */
  const editorTheme = computed(() =>
    EditorView.theme({
      '&': {
        height: '100%',
        backgroundColor: 'var(--nw-surface)',
        color: 'var(--nw-ink)',
        fontSize: `${editorSettings.font_size}px`,
        lineHeight: String(editorSettings.line_height)
      },
      '.cm-content': {
        maxWidth: '820px',
        padding: `20px 8px 80px`,
        margin: '0 auto',
        fontFamily: editorSettings.font_family,
        textIndent: `${editorSettings.indent_size}em`
      },
      '.cm-line': {
        paddingBottom: `${editorSettings.paragraph_spacing}px`
      },
      '.cm-cursor, .cm-dropCursor': { borderLeftColor: 'var(--el-color-primary)' },
      '&.cm-focused .cm-selectionBackground, .cm-selectionBackground, .cm-content ::selection': {
        backgroundColor: 'var(--nw-primary-light)'
      },
      '.cm-activeLine': { backgroundColor: 'var(--el-fill-color-light)' },
      '.cm-gutters': {
        backgroundColor: 'var(--nw-surface-subtle)',
        color: 'var(--el-text-color-placeholder)',
        border: 'none'
      },
      '.cm-activeLineGutter': {
        backgroundColor: 'var(--el-fill-color-light)',
        color: 'var(--el-text-color-secondary)'
      }
    })
  )

  const cancelPendingSave = () => {
    if (saveTimer !== null) {
      window.clearTimeout(saveTimer)
      saveTimer = null
    }
  }

  const saveChapter = async () => {
    const chapterUlid = props.chapter?.chapter_ulid
    if (!chapterUlid) return
    saveStatus.value = 'saving'
    try {
      await updateChapter({
        chapter_ulid: chapterUlid,
        chapter_name: chapterName.value,
        content_text: contentText.value,
        summary_text: summaryText.value,
        chapter_status: chapterStatus.value
      })
      saveStatus.value = 'saved'
      dirtyFlag.value = false
      emit('save-success', {
        chapter_ulid: chapterUlid,
        chapter_name: chapterName.value,
        word_count: liveWordCount.value,
        chapter_status: chapterStatus.value
      })
    } catch {
      saveStatus.value = 'failed'
    }
  }

  const scheduleSave = () => {
    dirtyFlag.value = true
    cancelPendingSave()
    saveTimer = window.setTimeout(() => {
      saveTimer = null
      void saveChapter()
    }, SAVE_DEBOUNCE_MS)
  }

  /** 程序性写入正文（不触发保存） */
  const applyContent = (text: string) => {
    applyingContentFlag = true
    if (editorView) {
      editorView.dispatch({ changes: { from: 0, to: editorView.state.doc.length, insert: text } })
    }
    contentText.value = text
    applyingContentFlag = false
  }

  const insertTextAtCursor = (insertText: string) => {
    if (!editorView) return
    const insertFrom = editorView.state.selection.main.head
    editorView.dispatch({
      changes: { from: insertFrom, insert: insertText },
      selection: { anchor: insertFrom + insertText.length },
      scrollIntoView: true
    })
    editorView.focus()
  }

  const replaceContent = (text: string) => {
    if (!editorView) return
    editorView.dispatch({
      changes: { from: 0, to: editorView.state.doc.length, insert: text },
      scrollIntoView: true
    })
    editorView.focus()
  }

  /** 立即落盘未保存内容（切换章节/打开快照前调用） */
  const flushSave = async () => {
    if (!dirtyFlag.value) return
    cancelPendingSave()
    await saveChapter()
  }

  /** 把实体高亮设置同步给编辑器 */
  const syncHighlightOptions = () => {
    if (!editorView) return
    editorView.dispatch({
      effects: setEntityHighlightOptionsEffect.of({
        enabled: editorSettings.entity_highlight_flag,
        style_code: editorSettings.entity_style_code
      })
    })
  }

  /** 抽取当前章节实体（规则词表匹配，写回并高亮） */
  const refreshEntities = async () => {
    const chapter = props.chapter
    if (!chapter?.chapter_ulid || !chapter.project_ulid) {
      mentionList.value = []
      emit('entity-count-change', [])
      return
    }
    entityLoading.value = true
    try {
      const result = await extractEntities({
        project_ulid: chapter.project_ulid,
        chapter_ulid: chapter.chapter_ulid,
        content_text: contentText.value || undefined
      })
      mentionList.value = result.mention_list ?? []
    } catch {
      mentionList.value = []
    } finally {
      entityLoading.value = false
      if (editorView) {
        editorView.dispatch({ effects: setEntityMentionsEffect.of(mentionList.value) })
      }
      emit('entity-count-change', mentionList.value)
    }
  }

  const scheduleEntityRefresh = () => {
    if (entityTimer !== null) window.clearTimeout(entityTimer)
    entityTimer = window.setTimeout(() => {
      entityTimer = null
      void refreshEntities()
    }, 4000)
  }

  /** 根据正文更新 minimap 条块（纯文本行长度映射） */
  const renderMinimap = () => {
    const host = minimapHost.value
    if (!host || !editorSettings.show_minimap) return
    const lines = contentText.value.split('\n')
    const maxLines = 240
    const visible = lines.slice(0, maxLines)
    const scale = Math.max(...visible.map((line) => line.length), 20)
    host.innerHTML = visible
      .map(
        (line) =>
          `<span class="editor__minimap-line" style="width:${Math.max(6, Math.round((line.length / scale) * 100))}%"></span>`
      )
      .join('')
  }

  defineExpose({
    insertTextAtCursor,
    replaceContent,
    flushSave,
    getContentText: () => contentText.value,
    refreshEntities
  })

  watch(
    () => props.chapter,
    () => {
      cancelPendingSave()
      dirtyFlag.value = false
      chapterName.value = props.chapter?.chapter_name ?? ''
      summaryText.value = props.chapter?.summary_text ?? ''
      chapterStatus.value = props.chapter?.chapter_status ?? 'draft'
      saveStatus.value = 'saved'
      applyContent(props.chapter?.content_text ?? '')
      mentionList.value = []
      void refreshEntities()
    },
    { immediate: true }
  )

  watch(
    () => props.chapter?.chapter_name,
    (newName) => {
      if (newName !== undefined && newName !== chapterName.value) chapterName.value = newName
    }
  )

  watch(contentText, (newText) => {
    emit('word-count-change', countWords(newText))
    renderMinimap()
  })

  watch(
    () => [
      editorSettings.font_size,
      editorSettings.font_family,
      editorSettings.line_height,
      editorSettings.paragraph_spacing,
      editorSettings.indent_size
    ],
    () => {
      if (!editorView) return
      editorView.dispatch({ effects: themeCompartment.reconfigure(editorTheme.value) })
    }
  )

  watch(
    () => [editorSettings.entity_highlight_flag, editorSettings.entity_style_code],
    () => syncHighlightOptions()
  )

  watch(
    () => editorSettings.highlight_dialogue,
    (enableDialogue) => {
      if (!editorView) return
      editorView.dispatch({
        effects: highlightCompartment.reconfigure(createHighlightExtension(enableDialogue))
      })
    }
  )

  watch(
    () => editorSettings.show_minimap,
    () => {
      void nextTick(() => renderMinimap())
    }
  )

  /** 创建编辑器实例；章节为空时宿主节点不存在，等章节加载后再建（nextTick 保证 DOM 已渲染） */
  const mountEditor = async () => {
    await nextTick()
    if (editorView || !editorHost.value) return
    editorView = new EditorView({
      state: EditorState.create({
        doc: contentText.value,
        extensions: [
          lineNumbers(),
          history(),
          drawSelection(),
          highlightActiveLine(),
          highlightActiveLineGutter(),
          EditorView.lineWrapping,
          markdown(),
          syntaxHighlighting(defaultHighlightStyle, { fallback: true }),
          keymap.of([...defaultKeymap, ...historyKeymap, indentWithTab]),
          themeCompartment.of(editorTheme.value),
          highlightCompartment.of(createHighlightExtension(editorSettings.highlight_dialogue)),
          EditorView.updateListener.of((update) => {
            if (!update.docChanged) return
            contentText.value = update.state.doc.toString()
            if (!applyingContentFlag) {
              scheduleSave()
              scheduleEntityRefresh()
            }
          })
        ]
      }),
      parent: editorHost.value
    })
    editorView.dispatch({
      effects: [
        setEntityHighlightOptionsEffect.of({
          enabled: editorSettings.entity_highlight_flag,
          style_code: editorSettings.entity_style_code
        }),
        setEntityMentionsEffect.of(mentionList.value)
      ]
    })
  }

  watch(
    () => props.chapter?.chapter_ulid,
    (chapterUlid) => {
      if (chapterUlid) void mountEditor()
    },
    { immediate: true }
  )

  onMounted(() => void mountEditor())

  onUnmounted(() => {
    cancelPendingSave()
    if (entityTimer !== null) window.clearTimeout(entityTimer)
    editorView?.destroy()
    editorView = null
  })
</script>

<template>
  <section class="editor">
    <ElEmpty v-if="!chapter" description="从左侧目录选择章节，或新建一章开始写作" />

    <template v-else>
      <header class="editor__head">
        <ElInput
          v-model="chapterName"
          class="editor__name"
          placeholder="章节名"
          maxlength="128"
          @input="scheduleSave"
        />
        <ElSelect v-model="chapterStatus" class="editor__status" @change="scheduleSave">
          <ElOption label="草稿" value="draft" />
          <ElOption label="已修订" value="revised" />
          <ElOption label="已锁定" value="locked" />
        </ElSelect>
        <span class="editor__words">{{ liveWordCount.toLocaleString() }} 字</span>
        <span :class="['editor__save', `is-${saveStatus}`]">
          {{ saveStatusText }}
          <button v-if="saveStatus === 'failed'" type="button" @click="saveChapter">重试</button>
        </span>
        <div class="editor__spacer" />
        <div class="editor__actions">
          <ElButton size="small" plain @click="emit('ai-continue')">
            <Icon icon="mdi:sparkles" :size="14" />
            <span class="ml-4px">续写</span>
          </ElButton>
          <ElButton size="small" plain @click="emit('ai-polish')">
            <Icon icon="mdi:magic-staff" :size="14" />
            <span class="ml-4px">润色</span>
          </ElButton>
          <ElButton size="small" plain @click="emit('ai-summary')">
            <Icon icon="mdi:script-text-outline" :size="14" />
            <span class="ml-4px">梗概</span>
          </ElButton>
          <ElButton size="small" plain @click="emit('open-snapshot')">
            <Icon icon="mdi:history" :size="14" />
            <span class="ml-4px">快照</span>
          </ElButton>
          <ElButton size="small" plain @click="typographyVisible = true">
            <Icon icon="mdi:format-font" :size="14" />
            <span class="ml-4px">排版</span>
          </ElButton>
        </div>
      </header>

      <div class="editor__summary">
        <button
          type="button"
          class="editor__summary-toggle"
          @click="summaryCollapsed = !summaryCollapsed"
        >
          {{ summaryCollapsed ? '▸' : '▾' }} 本章梗概
        </button>
        <ElInput
          v-show="!summaryCollapsed"
          v-model="summaryText"
          type="textarea"
          :rows="2"
          maxlength="2048"
          placeholder="写一句话概括本章，供 AI 与连续性看板引用"
          @input="scheduleSave"
        />
        <div class="editor__entities">
          <span v-if="entityLoading" class="nw-hint">实体识别中…</span>
          <template v-else-if="mentionList.length > 0">
            <span class="editor__entities-label">实体 {{ mentionList.length }}</span>
            <span v-for="item in entitySummary" :key="item.typeCode" class="nw-badge nw-badge--neutral">
              {{ item.typeCode }} {{ item.count }}
            </span>
          </template>
        </div>
      </div>

      <div class="editor__body">
        <div ref="editorHost" class="editor__host" />
        <aside v-if="editorSettings.show_minimap" ref="minimapHost" class="editor__minimap" />
      </div>

      <ElDrawer v-model="typographyVisible" title="编辑器排版" size="320px">
        <ElForm label-position="top">
          <ElFormItem label="字体">
            <ElSelect v-model="editorSettings.font_family" class="editor__drawer-field">
              <ElOption
                label="系统默认（苹方 / 微软雅黑）"
                value="'PingFang SC', 'Microsoft YaHei', 'Helvetica Neue', Arial, sans-serif"
              />
              <ElOption label="宋体（衬线）" value="'Songti SC', 'SimSun', serif" />
              <ElOption label="楷体" value="'Kaiti SC', 'KaiTi', serif" />
              <ElOption label="等宽" value="ui-monospace, SFMono-Regular, Consolas, monospace" />
            </ElSelect>
          </ElFormItem>
          <ElFormItem :label="`字号：${editorSettings.font_size}px`">
            <ElSlider v-model="editorSettings.font_size" :min="12" :max="24" :step="1" />
          </ElFormItem>
          <ElFormItem :label="`行高：${editorSettings.line_height}`">
            <ElSlider v-model="editorSettings.line_height" :min="1.4" :max="2.6" :step="0.1" />
          </ElFormItem>
          <ElFormItem :label="`段间距：${editorSettings.paragraph_spacing}px`">
            <ElSlider v-model="editorSettings.paragraph_spacing" :min="0" :max="24" :step="2" />
          </ElFormItem>
          <ElFormItem :label="`首行缩进：${editorSettings.indent_size} 字`">
            <ElSlider v-model="editorSettings.indent_size" :min="0" :max="4" :step="1" />
          </ElFormItem>
          <ElFormItem label="辅助显示">
            <ElCheckbox v-model="editorSettings.show_minimap">显示 minimap</ElCheckbox>
            <ElCheckbox v-model="editorSettings.highlight_dialogue">对白高亮</ElCheckbox>
            <ElCheckbox v-model="editorSettings.entity_highlight_flag">实体高亮</ElCheckbox>
          </ElFormItem>
          <ElFormItem label="实体高亮样式">
            <ElRadioGroup v-model="editorSettings.entity_style_code">
              <ElRadioButton label="underline">下划线</ElRadioButton>
              <ElRadioButton label="highlight">底色</ElRadioButton>
              <ElRadioButton label="italic">斜体</ElRadioButton>
              <ElRadioButton label="bold">加粗</ElRadioButton>
            </ElRadioGroup>
          </ElFormItem>
        </ElForm>
      </ElDrawer>
    </template>
  </section>
</template>

<style lang="less" scoped>
  .editor {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
    background: var(--nw-surface);

    &__head {
      display: flex;
      flex: none;
      flex-wrap: wrap;
      gap: 8px;
      align-items: center;
      padding: 8px 12px;
      border-bottom: 1px solid var(--nw-border-soft);
    }

    &__name {
      flex: 1 1 160px;
      min-width: 120px;
    }

    &__status {
      flex: none;
      width: 96px;
    }

    &__actions {
      display: flex;
      flex: none;
      gap: 4px;
      align-items: center;
    }

    &__words,
    &__save {
      font-size: 12px;
      color: var(--el-text-color-secondary);
      white-space: nowrap;
    }

    &__save {
      &.is-failed {
        color: var(--nw-danger);
      }

      button {
        margin-left: 4px;
        color: var(--el-color-primary);
        cursor: pointer;
        background: transparent;
        border: 0;
      }
    }

    &__spacer {
      flex: 1;
    }

    &__summary {
      display: flex;
      flex: none;
      flex-wrap: wrap;
      gap: 8px;
      align-items: center;
      padding: 6px 12px;
      background: var(--nw-surface-subtle);
      border-bottom: 1px solid var(--nw-border-soft);
    }

    &__summary-toggle {
      padding: 0;
      font-size: 12px;
      color: var(--el-text-color-secondary);
      cursor: pointer;
      background: transparent;
      border: 0;
    }

    &__entities {
      display: flex;
      flex: 1;
      gap: 6px;
      align-items: center;
      justify-content: flex-end;
      font-size: 11.5px;
    }

    &__entities-label {
      color: var(--el-text-color-secondary);
    }

    &__body {
      display: flex;
      flex: 1;
      min-height: 0;
      overflow: hidden;
    }

    &__host {
      flex: 1;
      min-height: 0;
      overflow: hidden;
    }

    &__minimap {
      display: flex;
      flex: none;
      flex-direction: column;
      gap: 2px;
      width: 56px;
      padding: 20px 6px;
      overflow: hidden;
      background: var(--nw-surface-subtle);
      border-left: 1px solid var(--nw-border-soft);
    }

    &__minimap-line {
      display: block;
      height: 2px;
      background: var(--el-border-color);
      border-radius: 1px;
    }

    &__drawer-field {
      width: 100%;
    }

    :deep(.cm-editor) {
      height: 100%;
    }

    :deep(.cm-scroller) {
      overflow-y: auto;
    }

    :deep(.cm-nw-entity) {
      cursor: pointer;
      border-radius: 3px;
      transition:
        background-color 0.16s ease,
        color 0.16s ease;
    }

    :deep(.cm-nw-entity-character) {
      color: #6366f1;
      text-decoration: underline wavy #6366f1;
    }

    :deep(.cm-nw-entity-place) {
      color: #0d9488;
      text-decoration: underline wavy #0d9488;
    }

    :deep(.cm-nw-entity-item) {
      color: #b45309;
      text-decoration: underline wavy #b45309;
    }

    :deep(.cm-nw-entity-rule) {
      color: #7c3aed;
      text-decoration: underline wavy #7c3aed;
    }

    :deep(.cm-nw-entity-event) {
      color: #be123c;
      text-decoration: underline wavy #be123c;
    }

    :deep(.cm-nw-entity.is-highlight) {
      background: var(--nw-primary-soft);
    }

    :deep(.cm-nw-entity.is-italic) {
      font-style: italic;
      text-decoration: none;
    }

    :deep(.cm-nw-entity.is-bold) {
      font-weight: 700;
      text-decoration: none;
    }

    :deep(.cm-nw-dialogue) {
      background: rgb(99 102 241 / 8%);
      border-radius: 2px;
    }
  }
</style>
