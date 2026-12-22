<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElButton, ElDialog, ElMessage, type ButtonInstance } from 'element-plus'
import { APIError } from '../api'
import { images, type LocalImage } from '../images-api'
import { errorText } from '../format'
import AppIcon from '../components/AppIcon.vue'
import ListState from '../components/ListState.vue'
import FilterField from '../components/FilterField.vue'
import PageHeader from '../components/PageHeader.vue'
import ToolInstallNotice from '../components/ToolInstallNotice.vue'

const items = ref<LocalImage[]>([])
const query = ref('')
const visible = computed(() => {
  const term = query.value.trim().toLowerCase()
  return items.value.filter(image => [image.id, ...image.tags].some(value => value.toLowerCase().includes(term)))
})
const loading = ref(true)
const loadError = ref('')
const dockerMissing = ref(false)
const pending = ref<LocalImage | 'prune' | null>(null)
const confirmOpen = ref(false)
const cancelButton = ref<ButtonInstance>()
const submitting = ref(false)

async function load() {
  loading.value = true
  loadError.value = ''
  try {
    items.value = await images.list()
    dockerMissing.value = false
  } catch (e) {
    dockerMissing.value = e instanceof APIError && e.code === 'docker_missing'
    loadError.value = errorText(e, '读取镜像失败')
  } finally {
    loading.value = false
  }
}
onMounted(load)

function ask(target: LocalImage | 'prune') {
  pending.value = target
  confirmOpen.value = true
}

async function confirm() {
  const target = pending.value
  if (!target || submitting.value) return
  submitting.value = true
  confirmOpen.value = false
  try {
    const result = target === 'prune' ? await images.prune() : await images.remove(target.id)
    ElMessage.success(result.message)
  } catch (e) {
    ElMessage.error(errorText(e, target === 'prune' ? '清理镜像失败' : '删除镜像失败'))
  } finally {
    await load()
    submitting.value = false
  }
}
</script>

<template>
  <div class="page">
    <PageHeader title="镜像管理">
      <el-button :disabled="loading || submitting" aria-label="刷新镜像" title="刷新" @click="load"><AppIcon name="refresh"/></el-button>
      <el-button :loading="submitting && pending === 'prune'" :disabled="loading || submitting || !!loadError || !items.length" @click="ask('prune')">
        <AppIcon name="trash"/>清理闲置镜像
      </el-button>
    </PageHeader>
    <ToolInstallNotice v-if="dockerMissing" feature="images" :missing="['docker']" :disabled="loading" @installed="load"/>
    <section v-else class="panel">
      <ListState :loading="loading" :error="loadError" :empty="!items.length" icon="images" title="暂无本地镜像" description="部署编排项目后，可以在这里查看下载的 Docker 镜像。" @retry="load">
        <div class="panel-h">
          <h2>本地镜像 <span class="tag">{{ visible.length }}</span></h2>
          <FilterField v-model="query" placeholder="搜索标签或镜像 ID"/>
        </div>
        <p v-if="!visible.length" class="no-match">没有匹配的镜像</p>
        <div v-for="image in visible" :key="image.id" class="image">
          <div class="tile info"><AppIcon name="images"/></div>
          <div class="tags">
            <strong v-for="tag in image.tags" :key="tag">{{ tag }}</strong>
            <strong v-if="!image.tags.length">无标签</strong>
            <div class="mono sub">{{ image.id }}</div>
          </div>
          <span>{{ image.size }}</span>
          <el-button size="small" type="danger" text :aria-label="'删除镜像 ' + (image.tags[0] ?? image.id)" :loading="submitting && pending === image" :disabled="submitting" @click="ask(image)">删除</el-button>
        </div>
      </ListState>
    </section>
  </div>
  <el-dialog v-model="confirmOpen" :title="pending === 'prune' ? '清理闲置镜像' : '删除镜像'" width="min(520px, calc(100vw - 32px))" :close-on-click-modal="false" append-to-body @opened="cancelButton?.ref?.focus()">
    <p v-if="pending === 'prune'">将删除所有未被容器使用的镜像，包括带标签的镜像。正在运行或已停止的容器所使用的镜像会保留。</p>
    <p v-else-if="pending" class="image-confirm-text">确定删除镜像「{{ pending.tags[0] ?? pending.id }}」？</p>
    <template #footer>
      <el-button ref="cancelButton" @click="confirmOpen = false">取消</el-button>
      <el-button type="danger" @click="confirm">{{ pending === 'prune' ? '清理' : '删除' }}</el-button>
    </template>
  </el-dialog>
</template>
<style scoped>
@media(min-width:821px) {
  .panel-h { position: sticky; top: 0; background: var(--surface); z-index: 1; }
}
.image { display: grid; grid-template-columns: auto minmax(0,1fr) auto auto; gap: 12px 20px; padding: 18px var(--pad); align-items: center; }
.image + .image { border-top: 1px solid var(--line); }
.image:hover { background: var(--wash); }
.tags { overflow-wrap: anywhere; }
strong { display: block; }
@media(max-width:650px) {
  .image { grid-template-columns: 1fr auto; gap: 6px; }
  .tags { grid-column: 1/-1; }
  .tile { display: none; }
}
</style>
