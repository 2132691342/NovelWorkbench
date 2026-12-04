<!-- 语言下拉：复用内部包的展示组件，写入语言 store 并持久化到本地存储。 -->
<script setup lang="ts">
  import { LocaleDropdown as BaseLocaleDropdown } from '@novelworkbench/components'
  import { useLocaleStore } from '@/store/modules/locale'
  import { useLocale } from '@/hooks/useLocale'
  import { isLocale, localeOptions } from '@/config/locale'

  defineOptions({ inheritAttrs: false })

  withDefaults(defineProps<{ color?: string }>(), { color: '' })

  const localeStore = useLocaleStore()

  const { changeLocale } = useLocale()

  const setLocale = (locale: string) => {
    if (isLocale(locale)) {
      changeLocale(locale)
    }
  }
</script>

<template>
  <BaseLocaleDropdown
    v-bind="$attrs"
    :model-value="localeStore.lang"
    :options="localeOptions"
    :color="color"
    @update:model-value="setLocale"
  />
</template>
