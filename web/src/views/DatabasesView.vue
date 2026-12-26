<script setup lang="ts">
import { computed, ref, useTemplateRef, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ElButton, ElCheckbox, ElDialog, ElForm, ElFormItem, ElInput, ElMessage, ElOption, ElSelect, ElSwitch } from 'element-plus'
import { databases, engines, type Catalog, type DatabaseItem, type DatabaseServer } from '../database-api'
import { errorText, formatBytes } from '../format'
import { confirmAction, useResource } from '../useResource'
import AppIcon from '../components/AppIcon.vue'
import DatabaseUsers from '../components/DatabaseUsers.vue'
import ListState from '../components/ListState.vue'
import PageHeader from '../components/PageHeader.vue'
import ToolInstallNotice from '../components/ToolInstallNotice.vue'

const { data, loading, error, reload, saving, run } = useResource(databases.list)
const route = useRoute()
const selected = ref(String(route.query.id || ''))
const current = computed(() => data.value?.find(s => s.id === selected.value))
const catalog = ref<Catalog>()
const focus = ref(String(route.query.database || ''))
const shown = computed(() => catalog.value?.databases.filter(d => !focus.value || d.name === focus.value) ?? [])
watch(selected, () => { focus.value = '' })
const catalogError = ref('')
const pending = ref(false)
const tab = ref('数据库')
const revision = ref(0)
const redis = computed(() => current.value?.engine === 'redis')
watch(data, items => { if (!items?.some(s => s.id === selected.value)) selected.value = items?.[0]?.id || '' })
watch([current, revision], async ([s], _, cleanup) => {
  if (!s) return
  const controller = new AbortController()
  cleanup(() => controller.abort())
  pending.value = true
  catalog.value = undefined
  catalogError.value = ''
  try {
    const result = await databases.catalog(s.id, controller.signal)
    if (!controller.signal.aborted) catalog.value = result
  } catch (e) {
    if (!controller.signal.aborted) catalogError.value = errorText(e, '读取数据库失败')
  } finally { if (!controller.signal.aborted) pending.value = false }
})
const empty = (): DatabaseServer => ({ id: '', name: '', engine: 'mysql', host: '127.0.0.1', port: 3306, username: 'root', password: '', tls: false, catalog: '' })
const form = ref(empty())
const editing = ref(false)
const busy = ref(false)
const message = ref('')
function edit(item?: DatabaseServer) {
  message.value = ''
  form.value = item ? { ...item, password: '' } : empty()
  editing.value = true
}
function engineChanged(key: DatabaseServer['engine']) {
  form.value.port = { mysql: 3306, postgres: 5432, redis: 6379 }[key]
  form.value.username = { mysql: 'root', postgres: 'postgres', redis: '' }[key]
}
async function save() {
  busy.value = true
  message.value = ''
  try {
    const saved = await databases.save(form.value)
    await reload()
    selected.value = saved.id
    editing.value = false
    ElMessage.success('已验证并保存连接')
  } catch (e) { message.value = errorText(e, '保存连接失败') } finally { busy.value = false }
}
async function remove(s: DatabaseServer) {
  if (await confirmAction('移除连接', `从面板移除「${s.name}」？数据库和用户将保留，引用该连接的备份计划将无法执行。`, '移除')) {
    await run(() => databases.remove(s.id), '已移除连接')
  }
}
const creating = ref(false)
const dbName = ref('')
async function operate(operation: 'create' | 'drop', name: string) {
  const s = current.value
  if (!s) return
  const verb = redis.value ? '清空' : '删除'
  if (operation === 'drop' && !await confirmAction(verb + '数据库', `将${verb} ${s.name} 中的「${name}」及其中的全部数据，操作无法撤销。`, verb)) return
  busy.value = true
  try {
    await databases.action(s.id, { operation, database: name })
    revision.value++
    creating.value = false
    ElMessage.success(operation === 'create' ? '已创建数据库' : '操作成功')
  } catch (e) { ElMessage.error(errorText(e, '操作失败')) } finally { busy.value = false }
}
const importing = ref(false)
const file = useTemplateRef('file')
const objects = ref(0)
const overwrite = ref(false)
async function prepare(item: DatabaseItem) {
  if (!current.value) return
  busy.value = true
  message.value = ''
  try {
    const result = await databases.inspect(current.value.id, item.name)
    objects.value = result.objects
    overwrite.value = false
    dbName.value = item.name
    importing.value = true
  } catch (e) { ElMessage.error(errorText(e, '检查目标库失败')) } finally { busy.value = false }
}
async function importFile() {
  const selectedFile = file.value?.files?.[0]
  if (!selectedFile || !current.value) { message.value = '请选择文件'; return }
  busy.value = true
  try {
    await databases.importFile(current.value.id, dbName.value, selectedFile, overwrite.value)
    importing.value = false
    revision.value++
    ElMessage.success('导入完成')
  } catch (e) { message.value = errorText(e, '导入失败') } finally { busy.value = false }
}
</script>

<template>
  <div class="page">
    <PageHeader title="数据库">
      <el-button :loading="loading || pending" @click="reload"><AppIcon v-if="!loading && !pending" name="refresh"/>刷新</el-button>
      <el-button type="primary" @click="edit()"><AppIcon name="plus"/>添加连接</el-button>
    </PageHeader>
    <ListState :loading="loading && !data" :error="error" :empty="!data?.length" icon="disk" title="还没有数据库连接" description="连接已有的 MySQL、PostgreSQL 或 Redis 实例，管理数据库、用户、权限和备份。" @retry="reload">
      <template v-if="current">
        <section class="panel panel-h">
          <div class="inline">
            <el-select v-model="selected" filterable aria-label="切换数据库连接" style="width: 205px">
              <el-option v-for="s in data" :key="s.id" :label="s.name" :value="s.id"/>
            </el-select>
            <span class="tag">{{ engines[current.engine] }}</span>
            <span class="muted">{{ current.host }}:{{ current.port }} {{ current.tls ? '· TLS' : '' }}</span>
          </div>
          <div class="row-act"><button class="link" @click="edit(current)">编辑连接</button><button class="link danger" :disabled="saving" @click="remove(current)">移除</button></div>
        </section>
        <ToolInstallNotice v-if="current.engine !== 'redis'" :key="current.engine" :feature="current.engine"/>
        <div><div class="segments"><button v-for="name in ['数据库','用户与权限']" :key="name" :aria-pressed="tab === name" @click="tab = name">{{ name }}</button></div></div>
        <section class="panel">
          <ListState :loading="pending" :error="catalogError" @retry="revision++">
            <DatabaseUsers v-if="catalog && tab !== '数据库'" :key="current.id" :server="current" :catalog="catalog" @refresh="revision++"/>
            <template v-else-if="catalog">
              <div class="panel-h"><h2>{{ redis ? '逻辑库' : '数据库' }} <span class="tag">{{ shown.length }}</span>
                <button v-if="focus" class="link" @click="focus = ''">显示全部</button></h2>
                <el-button v-if="!redis" @click="dbName = ''; creating = true"><AppIcon name="plus"/>新建数据库</el-button></div>
              <div v-if="!shown.length" class="state">暂无匹配的数据库</div>
              <div v-else class="tbl-wrap"><table class="rtable">
                <thead><tr><th>名称</th><th>{{ redis ? '键数量' : '大小' }}</th><th>操作</th></tr></thead>
                <tbody><tr v-for="d in shown" :key="d.name">
                  <td><strong>{{ redis ? 'DB ' + d.name : d.name }}</strong><span v-if="d.owner" class="sub">所有者 {{ d.owner }}</span></td>
                  <td :data-label="redis ? '键数量' : '大小'">{{ redis ? d.size.toLocaleString() : formatBytes(d.size) }}</td>
                  <td><div class="row-act">
                    <a class="link" :href="databases.exportURL(selected,d.name)">导出</a>
                    <button class="link" :disabled="busy" @click="prepare(d)">导入</button>
                    <router-link class="link" :to="{ path: '/backups', query: { kind: 'database', resource: selected, database: d.name } }">备份</router-link>
                    <button class="link danger" :disabled="busy" @click="operate('drop', d.name)">{{ redis ? '清空' : '删除' }}</button>
                  </div></td>
                </tr></tbody>
              </table></div>
            </template>
          </ListState>
        </section>
      </template>
    </ListState>
    <el-dialog v-model="editing" :title="form.id ? '编辑数据库连接' : '添加数据库连接'" width="515px" :close-on-click-modal="false" @closed="form.password = ''">
      <el-form label-position="top" @submit.prevent="save">
        <el-form-item label="连接名称" required><el-input v-model="form.name" placeholder="例如 生产库"/></el-form-item>
        <el-form-item label="类型"><el-select v-model="form.engine" :disabled="!!form.id" @change="engineChanged">
          <el-option v-for="(label,key) in engines" :key="key" :value="key" :label="label"/>
        </el-select></el-form-item>
        <div class="endpoint">
          <el-form-item label="主机" required><el-input v-model="form.host"/></el-form-item>
          <el-form-item label="端口" required><el-input v-model.number="form.port" type="number"/></el-form-item>
        </div>
        <el-form-item v-if="form.engine === 'postgres'" label="维护数据库"><el-input v-model="form.catalog" placeholder="postgres"/></el-form-item>
        <el-form-item label="用户名"><el-input v-model="form.username" :placeholder="form.engine === 'redis' ? '默认账号可留空' : ''"/></el-form-item>
        <el-form-item label="密码"><el-input v-model="form.password" type="password" show-password autocomplete="new-password" :placeholder="form.id ? '留空保留已保存的密码' : ''"/></el-form-item>
        <el-form-item><el-switch v-model="form.tls" active-text="启用 TLS 并验证证书"/></el-form-item>
        <p v-if="message" class="form-error">{{ message }}</p>
        <el-button type="primary" native-type="submit" :loading="busy">测试并保存</el-button>
      </el-form>
    </el-dialog>
    <el-dialog v-model="creating" title="新建数据库" width="430px">
      <el-form label-position="top" @submit.prevent="operate('create', dbName.trim())">
        <el-form-item label="名称" required><el-input v-model="dbName" autofocus/></el-form-item>
        <el-button type="primary" native-type="submit" :loading="busy">创建</el-button>
      </el-form>
    </el-dialog>
    <el-dialog v-model="importing" title="导入数据库" width="475px" destroy-on-close :close-on-click-modal="false">
      <p>将导入到 {{ current?.name }} 的 {{ redis ? 'DB ' : '' }}{{ dbName }}。</p>
      <p class="hint">{{ redis ? '请选择面板导出的 Redis JSONL 文件。已过期的键会跳过。' : '请选择 SQL 文件，将在目标库连接上执行文件中的命令。' }}</p>
      <input ref="file" type="file" aria-label="备份文件" :accept="redis ? '.jsonl' : '.sql,.txt'"/>
      <div v-if="objects" class="banner warn">目标库已有 {{ objects }} {{ redis ? '个键' : '张表或视图' }}，同名数据可能被覆盖。</div>
      <el-checkbox v-if="objects" v-model="overwrite">我已确认目标，允许覆盖现有数据</el-checkbox>
      <p v-if="message" class="form-error">{{ message }}</p>
      <template #footer><el-button :loading="busy" type="primary" :disabled="!!objects && !overwrite" @click="importFile">开始导入</el-button></template>
    </el-dialog>
  </div>
</template>

<style scoped>
.endpoint { display: grid; grid-template-columns: minmax(0,1fr) 110px; gap: 15px; }
input[type=file] { max-width: 100%; margin: 16px 0; }
.el-checkbox { margin-top: 12px; }
@media(min-width:981px) { th:last-child { width: 240px; } }
</style>
