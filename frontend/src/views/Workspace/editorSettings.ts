// 编辑器排版设置：字体、字号、行距、段间距、缩进、minimap 与实体高亮样式的本地持久化。
import { reactive, watch } from 'vue'

/** 编辑器排版设置结构（全部落 localStorage，逐端独立） */
export interface EditorSettings {
  font_family: string
  font_size: number
  line_height: number
  paragraph_spacing: number
  indent_size: number
  show_minimap: boolean
  highlight_dialogue: boolean
  entity_highlight_flag: boolean
  entity_style_code: 'underline' | 'highlight' | 'italic' | 'bold'
}

/** 存储键 */
const STORAGE_KEY = 'nw-editor-settings-v1'

/** 默认排版设置 */
export const DEFAULT_EDITOR_SETTINGS: EditorSettings = {
  font_family: "'PingFang SC', 'Microsoft YaHei', 'Helvetica Neue', Arial, sans-serif",
  font_size: 15,
  line_height: 1.9,
  paragraph_spacing: 8,
  indent_size: 2,
  show_minimap: false,
  highlight_dialogue: true,
  entity_highlight_flag: true,
  entity_style_code: 'underline'
}

/** 从本地存储读取设置（损坏数据回退默认值） */
export function loadEditorSettings(): EditorSettings {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (!raw) return { ...DEFAULT_EDITOR_SETTINGS }
    const parsed = JSON.parse(raw) as Partial<EditorSettings>
    return { ...DEFAULT_EDITOR_SETTINGS, ...parsed }
  } catch {
    return { ...DEFAULT_EDITOR_SETTINGS }
  }
}

/** 编辑器设置组合式状态（单例，跨组件共享并自动持久化） */
const settingsState = reactive<EditorSettings>(loadEditorSettings())

watch(
  settingsState,
  (value) => {
    try {
      localStorage.setItem(STORAGE_KEY, JSON.stringify(value))
    } catch {
      // 存储不可用时忽略：仅影响下次打开时的记忆
    }
  },
  { deep: true }
)

/** 获取响应式编辑器设置 */
export function useEditorSettings() {
  return settingsState
}
