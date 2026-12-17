// 主题切换：按应用状态与主题注册表把明暗与配色令牌写入根节点。
import { watch } from 'vue'
import { useAppStore } from '@/store/modules/app'
import { applyTheme } from '@/theme/themes'

export const useTheme = () => {
  const appStore = useAppStore()

  watch(
    () => [appStore.isDark, appStore.themeCode] as const,
    ([isDark, themeCode]) => {
      applyTheme(themeCode, isDark)
    },
    { immediate: true }
  )
}
