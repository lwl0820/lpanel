<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import { ElFormItem, ElInput, ElOption, ElSelect, ElSwitch } from 'element-plus'
import { backups, sourceKinds, type ArchiveSource, type BackupOptions } from '../backup-api'
import { engines, type Catalog } from '../database-api'
import { errorText, formatUnix } from '../format'
import { nodeRequest } from '../nodes-api'

const props = defineProps<{ server: string; transfer?: boolean }>()
const model = defineModel<ArchiveSource>({ required: true })
const emit = defineEmits<{ options: [data?: BackupOptions] }>()
const options = shallowRef<BackupOptions>()
const loading = ref(false)
const error = ref('')
const catalog = ref<Catalog>()
const dbError = ref('')
const items = computed(() => {
  const data = options.value
  if (!data) return []
  switch (model.value.kind) {
    case 'site': return data.sites
    case 'project': return data.projects
    case 'program': return data.programs
    case 'volume': return data.volumes.map(id => ({ id, name: id }))
    case 'database': return data.databases.map(s => ({ id: s.id, name: s.name + ' · ' + engines[s.engine] }))
    case 'backup': return data.archives.map(a => ({ id: a.id, name: a.name + ' · ' + sourceKinds[a.kind] + ' · ' + formatUnix(a.created) }))
    default: return []
  }
})
watch(() => props.server, async (server, previous, cleanup) => {
  if (previous !== undefined) model.value = { ...model.value, resource: '', database: '' }
  const controller = new AbortController()
  cleanup(() => controller.abort())
  options.value = undefined
  emit('options')
  error.value = ''
  loading.value = true
  try {
    const available = await backups.options(server, controller.signal)
    if (!controller.signal.aborted) {
      options.value = available
      emit('options', available)
    }
  } catch (e) {
    if (!controller.signal.aborted) error.value = errorText(e, '读取服务器资源失败')
  } finally { if (!controller.signal.aborted) loading.value = false }
}, { immediate: true })

watch(() => [props.server, model.value.kind, model.value.resource], async ([server, kind, id], _, cleanup) => {
  catalog.value = undefined
  dbError.value = ''
  if (kind !== 'database' || !id) return
  const controller = new AbortController()
  cleanup(() => controller.abort())
  try {
    const result = await nodeRequest<Catalog>(server, '/server/databases/' + id + '/catalog', { signal: controller.signal })
    if (!controller.signal.aborted) catalog.value = result
  } catch (e) {
    if (!controller.signal.aborted) dbError.value = errorText(e, '读取数据库失败')
  }
}, { immediate: true })

function change(kind: ArchiveSource['kind']) {
  model.value = { ...model.value, kind, resource: '', database: '', pause: false }
}
</script>

<template>
  <el-form-item :label="transfer ? '资源类型' : '备份类型'" required>
    <el-select :model-value="model.kind" @change="change">
      <template v-for="(name, key) in sourceKinds" :key="key"><el-option v-if="key !== 'backup' || transfer" :label="name" :value="key"/></template>
    </el-select>
  </el-form-item>
  <el-form-item v-if="model.kind === 'file'" label="源文件或目录" required>
    <el-input v-model="model.resource" placeholder="例如 /srv/www/index.html"/>
  </el-form-item>
  <p v-else-if="model.kind === 'panel'" class="hint scope">包含应用配置、域名、计划任务、通知和数据库连接等。登录与接入设置、网站文件、数据卷和数据库内容不在其中。</p>
  <template v-else>
    <el-form-item :label="model.kind === 'database' ? '数据库连接' : sourceKinds[model.kind]" required>
      <el-select v-model="model.resource" filterable :loading="loading" placeholder="请选择" @change="model.database = ''">
        <el-option v-for="item in items" :key="item.id" :label="item.name" :value="item.id"/>
      </el-select>
      <p v-if="error" class="form-error">{{ error }}</p>
      <p v-else-if="model.kind === 'volume' && options?.volume_error" class="form-error">无法列出数据卷，请检查 Docker 服务。</p>
    </el-form-item>
    <el-form-item v-if="model.kind === 'database'" label="库名" required>
      <el-select v-model="model.database" filterable placeholder="请选择数据库">
        <el-option v-for="db in catalog?.databases" :key="db.name" :label="db.name" :value="db.name"/>
      </el-select>
      <p v-if="dbError" class="form-error">{{ dbError }}</p>
    </el-form-item>
    <el-form-item v-if="model.kind === 'project'" label="打包期间">
      <el-switch v-model="model.pause" active-text="暂停运行中的容器" aria-label="暂停运行中的容器"/>
      <p class="hint">包含项目文件、命名卷和项目外的挂载数据。{{ model.pause ? '打包完成后恢复原先运行的容器。' : '容器保持在线，持续写入的数据可能不一致。' }}</p>
    </el-form-item>
  </template>
</template>

<style scoped>
.scope { margin: 0 0 18px; line-height: 1.65; }
</style>
