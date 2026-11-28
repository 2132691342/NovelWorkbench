<!-- 发布导出抽屉：按番茄发布口径给出发布要素、体检清单、逐章稿件与全本预览，可复制或下载。 -->
<script setup lang="ts">
  import { computed, ref, watch } from 'vue'
  import { ElMessage } from 'element-plus'
  import { exportPublish, type NWPublishChapterVo, type NWPublishExportVo } from '@/api/publish'

  const props = defineProps<{ visible: boolean; projectUlid: string }>()

  const emit = defineEmits<{ 'update:visible': [visible: boolean] }>()

  const loading = ref(false)
  const exportVo = ref<NWPublishExportVo | null>(null)
  const authorName = ref('')
  const activeTab = ref<'meta' | 'issues' | 'chapters' | 'preview'>('issues')

  const levelLabelMap: Record<string, string> = { error: '必须修', warn: '建议修', info: '可优化' }
  const levelBadgeMap: Record<string, string> = { error: 'nw-badge --danger', warn: 'nw-badge --warning', info: 'nw-badge --neutral' }
  const statusLabelMap: Record<string, string> = { draft: '草稿', revised: '已修订', locked: '已定稿' }

  const chapterTitleOf = (chapterUlid: string) =>
    exportVo.value?.chapter_list.find((chapter) => chapter.chapter_ulid === chapterUlid)?.chapter_title ?? ''

  const errorCount = computed(
    () => exportVo.value?.issue_list.filter((issue) => issue.level_code === 'error').length ?? 0
  )

  /** 拉取整书发布包；authorName 非空时覆盖署名重新生成 */
  const loadExport = async (author?: string) => {
    if (!props.projectUlid) return
    loading.value = true
    try {
      const data = await exportPublish({
        project_ulid: props.projectUlid,
        author_name: author || undefined
      })
      exportVo.value = data
      authorName.value = data.author_name
      activeTab.value = data.issue_list.length > 0 ? 'issues' : 'meta'
    } catch {
      exportVo.value = null
    } finally {
      loading.value = false
    }
  }

  const copyText = async (textValue: string, label: string) => {
    if (!textValue) {
      ElMessage.warning('没有可复制的内容')
      return
    }
    try {
      await navigator.clipboard.writeText(textValue)
      ElMessage.success(`已复制${label}`)
    } catch {
      ElMessage.warning('浏览器拒绝了剪贴板访问，请手动选中复制')
    }
  }

  const copyChapter = (chapter: NWPublishChapterVo) =>
    copyText(`${chapter.chapter_title}\n\n${chapter.content_text}`, '本章')

  const copyFull = () => copyText(exportVo.value?.full_text ?? '', '全本')

  /** 全本下载为 TXT（文本在响应里，浏览器本地拼 Blob） */
  const downloadTxt = () => {
    if (!exportVo.value?.full_text) {
      ElMessage.warning('没有可下载的内容')
      return
    }
    const blob = new Blob([exportVo.value.full_text], { type: 'text/plain;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const anchor = document.createElement('a')
    anchor.href = url
    anchor.download = `${exportVo.value.book_name || '作品'}_发布稿.txt`
    anchor.click()
    URL.revokeObjectURL(url)
  }

  watch(
    () => props.visible,
    (visible) => {
      if (visible) void loadExport()
    }
  )
</script>

<template>
  <ElDrawer
    :model-value="props.visible"
    title="发布导出"
    size="720px"
    append-to-body
    destroy-on-close
    @update:model-value="emit('update:visible', $event)"
  >
    <div v-loading="loading" class="publish-export">
      <template v-if="exportVo">
        <div class="publish-export__summary">
          <span class="publish-export__book">《{{ exportVo.book_name }}》</span>
          <span class="nw-badge">{{ exportVo.genre_name || '未分类' }}</span>
          <span class="nw-badge">{{ exportVo.project_status_name }}</span>
          <span class="publish-export__stat">{{ exportVo.chapter_count }} 章 / {{ exportVo.total_word_count.toLocaleString() }} 字</span>
          <span v-if="errorCount > 0" class="nw-badge --danger">{{ errorCount }} 项必须修</span>
        </div>

        <ElTabs v-model="activeTab">
          <ElTabPane name="meta" label="发布要素">
            <div class="publish-export__meta">
              <div class="publish-export__meta-row">
                <span class="publish-export__meta-label">书名</span>
                <span>《{{ exportVo.book_name }}》</span>
              </div>
              <div class="publish-export__meta-row">
                <span class="publish-export__meta-label">署名</span>
                <div class="publish-export__author">
                  <ElInput v-model="authorName" size="small" maxlength="64" placeholder="发布到平台的笔名" />
                  <ElButton size="small" plain type="primary" :loading="loading" @click="loadExport(authorName)">
                    重新生成
                  </ElButton>
                </div>
              </div>
              <div class="publish-export__meta-row">
                <span class="publish-export__meta-label">分类</span>
                <span>{{ exportVo.genre_name || '未分类' }}{{ exportVo.channel_name ? `（${exportVo.channel_name}）` : '' }}</span>
              </div>
              <div class="publish-export__meta-row">
                <span class="publish-export__meta-label">状态</span>
                <span>{{ exportVo.project_status_name }}</span>
              </div>
              <div class="publish-export__meta-row">
                <span class="publish-export__meta-label">规模</span>
                <span>{{ exportVo.volume_count }} 卷 / {{ exportVo.chapter_count }} 章 / {{ exportVo.total_word_count.toLocaleString() }} 字</span>
              </div>
              <div class="publish-export__meta-row publish-export__meta-row--top">
                <span class="publish-export__meta-label">简介</span>
                <span class="publish-export__synopsis">{{ exportVo.synopsis_text || '（未填写，发布前请补简介）' }}</span>
              </div>
            </div>
          </ElTabPane>

          <ElTabPane name="issues">
            <template #label>
              体检清单
              <span v-if="exportVo.issue_list.length > 0" class="nw-badge publish-export__tab-badge">
                {{ exportVo.issue_list.length }}
              </span>
            </template>
            <ElAlert
              v-if="exportVo.issue_list.length === 0"
              type="success"
              :closable="false"
              title="发布要素齐备，可以导出上架"
            />
            <div v-else class="publish-export__issues">
              <div v-for="(issue, index) in exportVo.issue_list" :key="index" class="publish-export__issue">
                <span :class="levelBadgeMap[issue.level_code]">{{ levelLabelMap[issue.level_code] ?? issue.level_code }}</span>
                <div class="publish-export__issue-body">
                  <p class="publish-export__issue-text">
                    {{ issue.issue_text }}
                    <span v-if="issue.chapter_ulid" class="publish-export__issue-chapter">{{ chapterTitleOf(issue.chapter_ulid) }}</span>
                  </p>
                  <p class="nw-hint">{{ issue.suggestion_text }}</p>
                </div>
              </div>
            </div>
          </ElTabPane>

          <ElTabPane name="chapters" :label="`章节清单（${exportVo.chapter_count}）`">
            <ElTable :data="exportVo.chapter_list" size="small" row-key="chapter_ulid" max-height="420">
              <ElTableColumn prop="chapter_index" label="#" width="52" />
              <ElTableColumn prop="chapter_title" label="发布标题" min-width="180" show-overflow-tooltip />
              <ElTableColumn prop="volume_name" label="卷" width="110" show-overflow-tooltip />
              <ElTableColumn label="字数" width="90" align="right">
                <template #default="{ row }">{{ row.word_count.toLocaleString() }}</template>
              </ElTableColumn>
              <ElTableColumn label="状态" width="80">
                <template #default="{ row }">
                  <span class="nw-badge">{{ statusLabelMap[row.chapter_status] ?? row.chapter_status }}</span>
                </template>
              </ElTableColumn>
              <ElTableColumn label="操作" width="90" fixed="right">
                <template #default="{ row }">
                  <ElButton size="small" text type="primary" @click="copyChapter(row)">复制本章</ElButton>
                </template>
              </ElTableColumn>
            </ElTable>
          </ElTabPane>

          <ElTabPane name="preview" label="全本预览">
            <pre class="publish-export__preview">{{ exportVo.full_text }}</pre>
          </ElTabPane>
        </ElTabs>
      </template>
      <ElEmpty v-else-if="!loading" description="暂无导出数据" :image-size="80" />
    </div>

    <template #footer>
      <ElButton size="small" plain @click="emit('update:visible', false)">关闭</ElButton>
      <ElButton size="small" plain :disabled="!exportVo" @click="copyFull">
        <Icon icon="mdi:content-copy" :size="15" />
        <span class="ml-4px">复制全本</span>
      </ElButton>
      <ElButton size="small" type="primary" plain :disabled="!exportVo" @click="downloadTxt">
        <Icon icon="mdi:download" :size="15" />
        <span class="ml-4px">下载 TXT</span>
      </ElButton>
    </template>
  </ElDrawer>
</template>

<style lang="less" scoped>
  .publish-export {
    min-height: 200px;

    &__summary {
      display: flex;
      gap: 8px;
      align-items: center;
      flex-wrap: wrap;
      padding: 10px 12px;
      margin-bottom: 12px;
      background: var(--nw-surface-subtle);
      border: 1px solid var(--nw-border-soft);
      border-radius: var(--nw-radius-md, 8px);
    }

    &__book {
      font-weight: 600;
    }

    &__stat {
      color: var(--nw-text-muted, var(--el-text-color-secondary));
      font-size: 13px;
    }

    &__tab-badge {
      margin-left: 4px;
    }

    &__meta {
      display: flex;
      flex-direction: column;
      gap: 10px;
    }

    &__meta-row {
      display: flex;
      gap: 12px;
      align-items: center;

      &--top {
        align-items: flex-start;
      }
    }

    &__meta-label {
      flex: 0 0 48px;
      color: var(--nw-text-muted, var(--el-text-color-secondary));
      font-size: 13px;
    }

    &__author {
      display: flex;
      gap: 8px;
      width: 320px;
    }

    &__synopsis {
      flex: 1;
      line-height: 1.7;
      white-space: pre-wrap;
      word-break: break-word;
    }

    &__issues {
      display: flex;
      flex-direction: column;
      gap: 10px;
    }

    &__issue {
      display: flex;
      gap: 10px;
      align-items: flex-start;
      padding: 10px 12px;
      background: var(--nw-surface-subtle);
      border: 1px solid var(--nw-border-soft);
      border-radius: var(--nw-radius-md, 8px);
    }

    &__issue-body {
      flex: 1;
    }

    &__issue-text {
      margin: 0 0 2px;
      line-height: 1.6;
    }

    &__issue-chapter {
      margin-left: 6px;
      color: var(--nw-text-muted, var(--el-text-color-secondary));
      font-size: 12px;
    }

    &__preview {
      max-height: 460px;
      padding: 12px;
      margin: 0;
      overflow-y: auto;
      font-family: inherit;
      line-height: 1.9;
      white-space: pre-wrap;
      word-break: break-word;
      background: var(--nw-surface-subtle);
      border: 1px solid var(--nw-border-soft);
      border-radius: var(--nw-radius-md, 8px);
    }
  }
</style>
