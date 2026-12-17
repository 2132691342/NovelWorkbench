<!-- 拆书与创作资产：拆书运行（逐章拆解 → 六维汇总）与创作资产库（跨项目复用）。 -->
<script setup lang="ts">
  import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
  import { ElMessage, ElMessageBox } from 'element-plus'
  import {
    applyCraftAsset,
    BREAKDOWN_STAGE_LABEL_MAP,
    BREAKDOWN_STATUS_LABEL_MAP,
    CRAFT_ASSET_TYPE_LABEL_MAP,
    cancelBreakdownRun,
    createBreakdownRun,
    deleteCraftAsset,
    getBreakdownRunDetail,
    listBreakdownRuns,
    listCraftAssets,
    pauseBreakdownRun,
    resumeBreakdownRun,
    retryBreakdownRun,
    saveCraftAsset,
    type NWBreakdownRunDetailVo,
    type NWBreakdownRunVo,
    type NWCraftAssetType,
    type NWCraftAssetVo
  } from '@/api/breakdown'
  import { usePageQuery } from '@/composables/usePageQuery'
  import { useProjectStore } from '@/store/modules/project'
  import { formatTime } from '@/utils/time'

  const projectStore = useProjectStore()
  const projectUlid = computed(() => projectStore.currentProjectUlid)
  const activeTab = ref<'run' | 'asset'>('run')

  // ---------------- 拆书运行 ----------------
  const starting = ref(false)
  const actingUlid = ref('')
  const detailVisible = ref(false)
  const detail = ref<NWBreakdownRunDetailVo | null>(null)
  const detailLoading = ref(false)
  const activeRunUlid = ref('')

  const { items, pageNum, pageSize, loading, query, load, search, changePage } = usePageQuery(
    (req) => listBreakdownRuns({ ...req, project_ulid: projectUlid.value || undefined }),
    { run_status_code: '' }
  )

  const statusOptions = computed(() => [
    { value: '', label: '全部状态' },
    ...Object.entries(BREAKDOWN_STATUS_LABEL_MAP).map(([value, label]) => ({ value, label }))
  ])

  const statusBadge = (statusCode: string) => {
    if (statusCode === 'succeeded') return 'success'
    if (statusCode === 'failed') return 'danger'
    if (statusCode === 'running' || statusCode === 'queued') return 'warning'
    return 'neutral'
  }

  const statusLabel = (statusCode: string) => BREAKDOWN_STATUS_LABEL_MAP[statusCode] ?? statusCode
  const stageLabel = (stageCode: string) => BREAKDOWN_STAGE_LABEL_MAP[stageCode] ?? stageCode

  const startBreakdown = async () => {
    if (!projectUlid.value) {
      ElMessage.warning('请先在顶栏选择项目')
      return
    }
    starting.value = true
    try {
      const run = await createBreakdownRun({
        project_ulid: projectUlid.value,
        include_opening_flag: true,
        auto_start_flag: true
      })
      ElMessage.success(`拆书已开始，共 ${run.total_chapter_count} 章`)
      await load()
      void openDetail(run)
    } finally {
      starting.value = false
    }
  }

  const openDetail = async (run: NWBreakdownRunVo) => {
    activeRunUlid.value = run.run_ulid
    detailVisible.value = true
    await loadDetail()
  }

  const loadDetail = async () => {
    if (!activeRunUlid.value) return
    detailLoading.value = true
    try {
      detail.value = await getBreakdownRunDetail(activeRunUlid.value)
    } catch {
      detail.value = null
    } finally {
      detailLoading.value = false
    }
  }

  const runAction = async (run: NWBreakdownRunVo, action: 'pause' | 'resume' | 'cancel' | 'retry') => {
    actingUlid.value = run.run_ulid
    try {
      if (action === 'pause') await pauseBreakdownRun(run.run_ulid)
      if (action === 'resume') await resumeBreakdownRun(run.run_ulid)
      if (action === 'cancel') await cancelBreakdownRun(run.run_ulid)
      if (action === 'retry') await retryBreakdownRun(run.run_ulid)
      ElMessage.success('操作成功')
      await load()
      if (detailVisible.value) await loadDetail()
    } finally {
      actingUlid.value = ''
    }
  }

  /** 运行中的任务自动刷新（轮询直到离开或结束） */
  let pollTimerId: number | null = null
  const hasActiveRun = computed(() =>
    items.value.some((run) => run.run_status_code === 'running' || run.run_status_code === 'queued')
  )
  const startPoll = () => {
    if (pollTimerId !== null) return
    pollTimerId = window.setInterval(() => {
      if (!hasActiveRun.value && !detailVisible.value) return
      void load()
      if (detailVisible.value) void loadDetail()
    }, 4000)
  }
  const stopPoll = () => {
    if (pollTimerId !== null) {
      window.clearInterval(pollTimerId)
      pollTimerId = null
    }
  }

  // ---------------- 创作资产 ----------------
  const assetList = ref<NWCraftAssetVo[]>([])
  const assetLoading = ref(false)
  const assetFilter = ref<{ asset_type_code: string; keyword_text: string }>({
    asset_type_code: '',
    keyword_text: ''
  })
  const assetDialogVisible = ref(false)
  const assetSaving = ref(false)
  const assetForm = ref<{
    asset_ulid: string
    asset_type_code: NWCraftAssetType
    asset_title: string
    content_text: string
  }>({ asset_ulid: '', asset_type_code: 'style', asset_title: '', content_text: '' })

  const loadAssets = async () => {
    assetLoading.value = true
    try {
      assetList.value = await listCraftAssets({
        asset_type_code: assetFilter.value.asset_type_code || undefined,
        keyword_text: assetFilter.value.keyword_text || undefined
      })
    } catch {
      assetList.value = []
    } finally {
      assetLoading.value = false
    }
  }

  const openAssetDialog = (asset?: NWCraftAssetVo) => {
    assetForm.value = asset
      ? {
          asset_ulid: asset.asset_ulid,
          asset_type_code: asset.asset_type_code,
          asset_title: asset.asset_title,
          content_text: asset.content_text
        }
      : { asset_ulid: '', asset_type_code: 'style', asset_title: '', content_text: '' }
    assetDialogVisible.value = true
  }

  const submitAsset = async () => {
    if (!assetForm.value.asset_title.trim() || !assetForm.value.content_text.trim()) {
      ElMessage.warning('标题与正文不能为空')
      return
    }
    assetSaving.value = true
    try {
      await saveCraftAsset({
        asset_ulid: assetForm.value.asset_ulid || undefined,
        asset_type_code: assetForm.value.asset_type_code,
        asset_title: assetForm.value.asset_title,
        content_text: assetForm.value.content_text
      })
      ElMessage.success('资产已保存')
      assetDialogVisible.value = false
      await loadAssets()
    } finally {
      assetSaving.value = false
    }
  }

  const removeAsset = async (asset: NWCraftAssetVo) => {
    try {
      await ElMessageBox.confirm(`确定删除创作资产「${asset.asset_title}」吗？`, '删除资产', {
        type: 'warning'
      })
    } catch {
      return
    }
    await deleteCraftAsset(asset.asset_ulid)
    ElMessage.success('已删除')
    await loadAssets()
  }

  const applyAsset = async (asset: NWCraftAssetVo) => {
    if (!projectUlid.value) {
      ElMessage.warning('请先在顶栏选择项目')
      return
    }
    await applyCraftAsset({ asset_ulid: asset.asset_ulid, project_ulid: projectUlid.value })
    ElMessage.success(
      asset.asset_type_code === 'style' ? '文风画像已写入项目文风设定' : '资产已应用到当前项目'
    )
    await loadAssets()
  }

  const copyAsset = async (asset: NWCraftAssetVo) => {
    await navigator.clipboard.writeText(asset.content_text)
    ElMessage.success('已复制资产正文')
  }

  watch(projectUlid, () => {
    void load()
  })

  onMounted(() => {
    void load()
    void loadAssets()
    startPoll()
  })

  onBeforeUnmount(stopPoll)
</script>

<template>
  <div class="nw-page">
    <ElAlert type="info" :closable="false" show-icon>
      拆书流水线把一本书逐章拆解后汇总为人物、结构、文风、技巧、世界观与全貌六个维度，并沉淀为可跨项目复用的创作资产。
    </ElAlert>

    <ElTabs v-model="activeTab">
      <ElTabPane label="拆书运行" name="run">
        <div class="nw-toolbar">
          <ElButton type="primary" plain :loading="starting" @click="startBreakdown">
            <Icon icon="mdi:book-open-page-variant-outline" :size="15" />
            <span class="ml-4px">拆解当前项目</span>
          </ElButton>
          <ElSelect
            v-model="query.run_status_code"
            class="craft__filter"
            placeholder="全部状态"
            @change="search()"
          >
            <ElOption
              v-for="item in statusOptions"
              :key="item.value"
              :label="item.label"
              :value="item.value"
            />
          </ElSelect>
          <div class="craft__spacer" />
          <span class="nw-hint">逐章并发拆解 + 六维汇总 + 断点续跑</span>
        </div>

        <ElTable v-loading="loading" :data="items" class="craft__table">
          <ElTableColumn label="项目" min-width="160" show-overflow-tooltip>
            <template #default="{ row }">{{ row.project_name || row.project_ulid }}</template>
          </ElTableColumn>
          <ElTableColumn label="状态" width="100">
            <template #default="{ row }">
              <span class="nw-badge" :class="`nw-badge--${statusBadge(row.run_status_code)}`">
                {{ statusLabel(row.run_status_code) }}
              </span>
            </template>
          </ElTableColumn>
          <ElTableColumn label="阶段" width="110">
            <template #default="{ row }">{{ stageLabel(row.stage_code) }}</template>
          </ElTableColumn>
          <ElTableColumn label="进度" width="120">
            <template #default="{ row }">
              {{ row.finished_chapter_count }} / {{ row.total_chapter_count }} 章
            </template>
          </ElTableColumn>
          <ElTableColumn label="创建时间" width="170">
            <template #default="{ row }">{{ formatTime(row.created_at) }}</template>
          </ElTableColumn>
          <ElTableColumn label="操作" width="260" fixed="right">
            <template #default="{ row }">
              <ElButton size="small" text type="primary" @click="openDetail(row)">详情</ElButton>
              <ElButton
                v-if="row.run_status_code === 'running' || row.run_status_code === 'queued'"
                size="small"
                text
                :loading="actingUlid === row.run_ulid"
                @click="runAction(row, 'pause')"
              >
                暂停
              </ElButton>
              <ElButton
                v-if="row.run_status_code === 'paused'"
                size="small"
                text
                :loading="actingUlid === row.run_ulid"
                @click="runAction(row, 'resume')"
              >
                继续
              </ElButton>
              <ElButton
                v-if="row.run_status_code === 'failed'"
                size="small"
                text
                :loading="actingUlid === row.run_ulid"
                @click="runAction(row, 'retry')"
              >
                重试
              </ElButton>
              <ElButton
                v-if="['running', 'queued', 'paused'].includes(row.run_status_code)"
                size="small"
                text
                type="danger"
                :loading="actingUlid === row.run_ulid"
                @click="runAction(row, 'cancel')"
              >
                取消
              </ElButton>
            </template>
          </ElTableColumn>
          <template #empty><span class="nw-hint">还没有拆书运行</span></template>
        </ElTable>

        <div class="craft__pager">
          <ElPagination
            :current-page="pageNum"
            :page-size="pageSize"
            layout="total, prev, pager, next"
            :total="items.length"
            @current-change="changePage"
          />
        </div>
      </ElTabPane>

      <ElTabPane label="创作资产库" name="asset">
        <div class="nw-toolbar">
          <ElButton type="primary" plain @click="openAssetDialog()">
            <Icon icon="mdi:plus" :size="15" />
            <span class="ml-4px">新建资产</span>
          </ElButton>
          <ElSelect v-model="assetFilter.asset_type_code" class="craft__filter" @change="loadAssets">
            <ElOption label="全部类型" value="" />
            <ElOption
              v-for="(label, code) in CRAFT_ASSET_TYPE_LABEL_MAP"
              :key="code"
              :label="label"
              :value="code"
            />
          </ElSelect>
          <ElInput
            v-model="assetFilter.keyword_text"
            class="craft__search"
            placeholder="搜索标题或正文"
            clearable
            @keyup.enter="loadAssets"
            @clear="loadAssets"
          />
          <div class="craft__spacer" />
          <span class="nw-hint">资产复制解耦：源项目删除后资产仍可用</span>
        </div>

        <div v-loading="assetLoading" class="craft__assets">
          <ElCard v-for="asset in assetList" :key="asset.asset_ulid" shadow="never" class="asset-card">
            <template #header>
              <div class="asset-card__head">
                <span class="asset-card__title">{{ asset.asset_title }}</span>
                <span class="nw-badge">{{ CRAFT_ASSET_TYPE_LABEL_MAP[asset.asset_type_code] ?? asset.asset_type_code }}</span>
              </div>
            </template>
            <p class="asset-card__content">{{ asset.content_text }}</p>
            <div class="asset-card__meta">
              <span v-if="asset.source_project_name">来源：{{ asset.source_project_name }}</span>
              <span>应用 {{ asset.apply_count }} 次</span>
            </div>
            <template #footer>
              <div class="asset-card__actions">
                <ElButton size="small" text @click="copyAsset(asset)">复制</ElButton>
                <ElButton size="small" text @click="applyAsset(asset)">应用到当前项目</ElButton>
                <ElButton size="small" text @click="openAssetDialog(asset)">编辑</ElButton>
                <ElButton size="small" text type="danger" @click="removeAsset(asset)">删除</ElButton>
              </div>
            </template>
          </ElCard>
          <ElEmpty v-if="!assetLoading && assetList.length === 0" description="还没有创作资产，先运行一次拆书" />
        </div>
      </ElTabPane>
    </ElTabs>

    <ElDrawer v-model="detailVisible" title="拆书运行详情" size="640px">
      <div v-loading="detailLoading" class="craft__detail">
        <template v-if="detail">
          <div class="craft__detail-head">
            <span class="nw-badge" :class="`nw-badge--${statusBadge(detail.run_status_code)}`">
              {{ statusLabel(detail.run_status_code) }}
            </span>
            <span class="nw-hint">{{ stageLabel(detail.stage_code) }} · {{ detail.finished_chapter_count }}/{{ detail.total_chapter_count }} 章</span>
          </div>
          <p v-if="detail.error_message" class="craft__detail-error">{{ detail.error_message }}</p>

          <h4 class="craft__section">章节拆解</h4>
          <div class="craft__heatmap">
            <span
              v-for="(value, index) in detail.heatmap_value_list"
              :key="index"
              class="craft__heatmap-cell"
              :title="`第 ${index + 1} 章：${value} 字符`"
              :style="{ opacity: Math.max(0.15, Math.min(1, value / 6000)) }"
            />
          </div>
          <ElCollapse>
            <ElCollapseItem
              v-for="chapter in detail.chapter_list"
              :key="chapter.detail_ulid"
              :title="`第 ${chapter.chapter_index + 1} 章 ${chapter.chapter_name}`"
            >
              <template #title>
                <span class="craft__chapter-title">
                  <span class="nw-badge" :class="chapter.chapter_status_code === 'success' ? 'nw-badge--success' : chapter.chapter_status_code === 'failed' ? 'nw-badge--danger' : 'nw-badge--warning'">
                    {{ chapter.chapter_status_code }}
                  </span>
                  <span>第 {{ chapter.chapter_index + 1 }} 章 {{ chapter.chapter_name }}</span>
                </span>
              </template>
              <pre class="craft__output">{{ chapter.output_text || chapter.error_message || '（暂无产出）' }}</pre>
            </ElCollapseItem>
          </ElCollapse>

          <h4 class="craft__section">六维汇总</h4>
          <div v-if="detail.aggregate_list.length === 0" class="nw-hint">汇总尚未完成</div>
          <ElCollapse v-else>
            <ElCollapseItem
              v-for="aggregate in detail.aggregate_list"
              :key="aggregate.dimension_code"
              :title="aggregate.dimension_name"
            >
              <pre class="craft__output">{{ aggregate.content_text }}</pre>
            </ElCollapseItem>
          </ElCollapse>
        </template>
      </div>
    </ElDrawer>

    <ElDialog v-model="assetDialogVisible" :title="assetForm.asset_ulid ? '编辑创作资产' : '新建创作资产'" width="620px">
      <ElForm label-position="top">
        <ElFormItem label="资产类型">
          <ElSelect v-model="assetForm.asset_type_code" class="craft__field">
            <ElOption
              v-for="(label, code) in CRAFT_ASSET_TYPE_LABEL_MAP"
              :key="code"
              :label="label"
              :value="code"
            />
          </ElSelect>
        </ElFormItem>
        <ElFormItem label="标题">
          <ElInput v-model="assetForm.asset_title" maxlength="128" show-word-limit />
        </ElFormItem>
        <ElFormItem label="正文">
          <ElInput v-model="assetForm.content_text" type="textarea" :rows="10" />
        </ElFormItem>
      </ElForm>
      <template #footer>
        <ElButton @click="assetDialogVisible = false">取消</ElButton>
        <ElButton type="primary" :loading="assetSaving" @click="submitAsset">保存</ElButton>
      </template>
    </ElDialog>
  </div>
</template>

<style lang="less" scoped>
  .craft {
    &__filter {
      width: 160px;
    }

    &__search {
      width: 220px;
    }

    &__spacer {
      flex: 1;
    }

    &__table {
      margin-top: 4px;
    }

    &__pager {
      display: flex;
      justify-content: flex-end;
    }

    &__assets {
      display: grid;
      gap: 14px;
      grid-template-columns: repeat(auto-fill, minmax(320px, 1fr));
    }

    &__detail {
      display: flex;
      flex-direction: column;
      gap: 10px;
    }

    &__detail-head {
      display: flex;
      gap: 10px;
      align-items: center;
    }

    &__detail-error {
      font-size: 12px;
      color: var(--nw-danger);
    }

    &__section {
      margin-top: 8px;
      font-size: 13px;
      font-weight: 650;
      color: var(--nw-ink);
    }

    &__heatmap {
      display: flex;
      flex-wrap: wrap;
      gap: 3px;
    }

    &__heatmap-cell {
      width: 14px;
      height: 14px;
      background: var(--el-color-primary);
      border-radius: 3px;
    }

    &__chapter-title {
      display: flex;
      gap: 8px;
      align-items: center;
    }

    &__output {
      max-height: 320px;
      padding: 10px;
      overflow: auto;
      font-family: inherit;
      font-size: 12.5px;
      line-height: 1.7;
      white-space: pre-wrap;
      background: var(--nw-surface-subtle);
      border-radius: var(--nw-radius-base);
    }

    &__field {
      width: 100%;
    }
  }

  .asset-card {
    border-radius: var(--nw-radius-lg);

    &__head {
      display: flex;
      gap: 8px;
      align-items: center;
      justify-content: space-between;
    }

    &__title {
      overflow: hidden;
      font-size: 13.5px;
      font-weight: 650;
      text-overflow: ellipsis;
      white-space: nowrap;
    }

    &__content {
      display: -webkit-box;
      overflow: hidden;
      font-size: 12.5px;
      line-height: 1.7;
      color: var(--el-text-color-regular);
      white-space: pre-wrap;
      -webkit-line-clamp: 6;
      -webkit-box-orient: vertical;
    }

    &__meta {
      display: flex;
      gap: 12px;
      margin-top: 8px;
      font-size: 11.5px;
      color: var(--el-text-color-placeholder);
    }

    &__actions {
      display: flex;
      gap: 4px;
      justify-content: flex-end;
    }
  }
</style>
