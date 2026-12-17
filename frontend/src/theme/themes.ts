// 主题注册表：12 套内置主题（浅色 7 套 + 深色 5 套），通过 CSS 变量注入根节点。
// 主题只覆盖品牌与语义令牌，业务页继续使用 --nw-* / --el-* 变量，不感知具体主题。

/** 单套主题定义 */
export interface ThemeDefinition {
  theme_code: string
  theme_name: string
  /** 主题明暗：light / dark */
  theme_mode: 'light' | 'dark'
  /** 主色（覆盖 --el-color-primary 与 --nw-primary） */
  primary_color: string
  /** 悬停主色 */
  primary_hover_color: string
  /** 主色浅底（--nw-primary-soft） */
  primary_soft_color: string
  /** 页面底色（--app-content-bg-color） */
  page_bg_color: string
  /** 表面色（--nw-surface） */
  surface_color: string
  /** 文字主色（--nw-ink） */
  ink_color: string
}

/** 12 套内置主题 */
export const THEME_LIST: ThemeDefinition[] = [
  {
    theme_code: 'indigo',
    theme_name: '靛蓝（默认）',
    theme_mode: 'light',
    primary_color: '#6366f1',
    primary_hover_color: '#818cf8',
    primary_soft_color: '#eef0fe',
    page_bg_color: '#f8fafc',
    surface_color: '#ffffff',
    ink_color: '#1e293b'
  },
  {
    theme_code: 'ocean',
    theme_name: '海蓝',
    theme_mode: 'light',
    primary_color: '#0284c7',
    primary_hover_color: '#38bdf8',
    primary_soft_color: '#e0f2fe',
    page_bg_color: '#f0f9ff',
    surface_color: '#ffffff',
    ink_color: '#0f172a'
  },
  {
    theme_code: 'emerald',
    theme_name: '翡翠',
    theme_mode: 'light',
    primary_color: '#059669',
    primary_hover_color: '#34d399',
    primary_soft_color: '#d1fae5',
    page_bg_color: '#f0fdf4',
    surface_color: '#ffffff',
    ink_color: '#0f172a'
  },
  {
    theme_code: 'amber',
    theme_name: '琥珀',
    theme_mode: 'light',
    primary_color: '#d97706',
    primary_hover_color: '#fbbf24',
    primary_soft_color: '#fef3c7',
    page_bg_color: '#fffbeb',
    surface_color: '#ffffff',
    ink_color: '#1c1917'
  },
  {
    theme_code: 'rose',
    theme_name: '玫瑰',
    theme_mode: 'light',
    primary_color: '#e11d48',
    primary_hover_color: '#fb7185',
    primary_soft_color: '#ffe4e6',
    page_bg_color: '#fff1f2',
    surface_color: '#ffffff',
    ink_color: '#1c1917'
  },
  {
    theme_code: 'violet',
    theme_name: '紫罗兰',
    theme_mode: 'light',
    primary_color: '#7c3aed',
    primary_hover_color: '#a78bfa',
    primary_soft_color: '#ede9fe',
    page_bg_color: '#f5f3ff',
    surface_color: '#ffffff',
    ink_color: '#1e1b4b'
  },
  {
    theme_code: 'slate',
    theme_name: '石板',
    theme_mode: 'light',
    primary_color: '#475569',
    primary_hover_color: '#64748b',
    primary_soft_color: '#e2e8f0',
    page_bg_color: '#f8fafc',
    surface_color: '#ffffff',
    ink_color: '#0f172a'
  },
  {
    theme_code: 'midnight',
    theme_name: '午夜蓝',
    theme_mode: 'dark',
    primary_color: '#818cf8',
    primary_hover_color: '#a5b4fc',
    primary_soft_color: '#262a4d',
    page_bg_color: '#0b1120',
    surface_color: '#151e30',
    ink_color: '#f1f5f9'
  },
  {
    theme_code: 'obsidian',
    theme_name: '黑曜石',
    theme_mode: 'dark',
    primary_color: '#6366f1',
    primary_hover_color: '#818cf8',
    primary_soft_color: '#1f2937',
    page_bg_color: '#030712',
    surface_color: '#111827',
    ink_color: '#f9fafb'
  },
  {
    theme_code: 'forest-night',
    theme_name: '墨绿夜',
    theme_mode: 'dark',
    primary_color: '#34d399',
    primary_hover_color: '#6ee7b7',
    primary_soft_color: '#12352a',
    page_bg_color: '#06140f',
    surface_color: '#0f231b',
    ink_color: '#ecfdf5'
  },
  {
    theme_code: 'crimson-night',
    theme_name: '绯红夜',
    theme_mode: 'dark',
    primary_color: '#fb7185',
    primary_hover_color: '#fda4af',
    primary_soft_color: '#3b1220',
    page_bg_color: '#1a0a10',
    surface_color: '#26121a',
    ink_color: '#fff1f2'
  },
  {
    theme_code: 'amber-night',
    theme_name: '琥珀夜',
    theme_mode: 'dark',
    primary_color: '#fbbf24',
    primary_hover_color: '#fcd34d',
    primary_soft_color: '#3a2d13',
    page_bg_color: '#17110a',
    surface_color: '#231a0f',
    ink_color: '#fefce8'
  }
]

/** 按主题编码取主题定义（未知编码回退默认主题） */
export function themeOf(themeCode: string): ThemeDefinition {
  return THEME_LIST.find((theme) => theme.theme_code === themeCode) ?? THEME_LIST[0]
}

/** 把主题令牌写入根节点 CSS 变量（清空旧覆盖后重新注入） */
export function applyTheme(themeCode: string, isDark: boolean) {
  const root = document.documentElement
  const theme = themeOf(themeCode)
  // 跟随明暗模式时：浅色主题在暗黑模式下切到午夜蓝，深色主题在浅色模式下仍保留自身配色
  const effectiveDark = isDark || theme.theme_mode === 'dark'
  root.classList.toggle('dark', effectiveDark)
  root.classList.toggle('light', !effectiveDark)
  root.dataset.theme = theme.theme_code
  const style = root.style
  if (theme.theme_code === 'indigo' && !isDark) {
    // 默认主题不覆盖：完全走 styles 包里的基线令牌
    style.removeProperty('--el-color-primary')
    style.removeProperty('--el-color-primary-light-3')
    style.removeProperty('--el-color-primary-light-5')
    style.removeProperty('--el-color-primary-light-7')
    style.removeProperty('--el-color-primary-light-8')
    style.removeProperty('--el-color-primary-light-9')
    style.removeProperty('--el-color-primary-dark-2')
    style.removeProperty('--nw-primary')
    style.removeProperty('--nw-primary-hover')
    style.removeProperty('--nw-primary-soft')
    style.removeProperty('--nw-primary-light')
    style.removeProperty('--nw-ink')
    style.removeProperty('--nw-surface')
    style.removeProperty('--nw-surface-subtle')
    style.removeProperty('--app-content-bg-color')
    return
  }
  style.setProperty('--el-color-primary', theme.primary_color)
  style.setProperty('--el-color-primary-light-3', theme.primary_hover_color)
  style.setProperty('--el-color-primary-light-5', theme.primary_hover_color)
  style.setProperty('--el-color-primary-light-7', theme.primary_soft_color)
  style.setProperty('--el-color-primary-light-8', theme.primary_soft_color)
  style.setProperty('--el-color-primary-light-9', theme.primary_soft_color)
  style.setProperty('--el-color-primary-dark-2', theme.primary_color)
  style.setProperty('--nw-primary', theme.primary_color)
  style.setProperty('--nw-primary-hover', theme.primary_hover_color)
  style.setProperty('--nw-primary-soft', theme.primary_soft_color)
  style.setProperty('--nw-primary-light', theme.primary_soft_color)
  style.setProperty('--nw-ink', theme.ink_color)
  style.setProperty('--nw-surface', theme.surface_color)
  style.setProperty('--nw-surface-subtle', theme.page_bg_color)
  style.setProperty('--app-content-bg-color', theme.page_bg_color)
}
