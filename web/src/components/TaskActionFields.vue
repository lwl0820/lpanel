<script setup lang="ts">
import { ref, watch } from 'vue'
import { ElFormItem, ElInput, ElOption, ElSelect } from 'element-plus'
import { request } from '../api'
import { errorText } from '../format'
import { taskKinds, type TaskAction } from '../tasks-api'

const model = defineModel<TaskAction>({ required: true })
const props = defineProps<{ batch?: boolean }>()
const logs = { journal: '系统日志', audit: '面板操作及登录记录', history: '计划任务历史', statistics: '网站统计记录' }
const backups = ref<{ id: string; name: string }[]>([])
const error = ref('')
watch(() => model.value.kind, async kind => {
  error.value = ''
  if (kind === 'backup') {
    try { backups.value = (await request<{ plans: { id: string; name: string }[] }>('/server/backups')).plans }
    catch (e) { error.value = errorText(e, '读取备份计划失败') }
  }
}, { immediate: true })
function change(kind: TaskAction['kind']) {
  model.value = { ...model.value, kind, target: kind === 'cleanup' ? 'journal' : '' }
}
</script>
<template>
  <el-form-item label="操作类型">
    <el-select :model-value="model.kind" @change="change">
      <template v-for="(name,key) in taskKinds" :key="key">
        <el-option v-if="!props.batch || key !== 'backup'" :label="name" :value="key"/>
      </template>
    </el-select>
  </el-form-item>
  <el-form-item v-if="model.kind === 'script'" label="Bash 脚本" required>
    <el-input v-model="model.target" type="textarea" class="mono-input" :rows="6" placeholder="例如 df -h"/>
    <p class="hint">将使用面板服务账号运行，默认具有 root 权限。</p>
  </el-form-item>
  <el-form-item v-else-if="model.kind === 'service'" label="systemd 服务名" required>
    <el-input v-model="model.target" placeholder="例如 nginx.service"/>
  </el-form-item>
  <el-form-item v-else-if="model.kind === 'url'" label="访问地址" required>
    <el-input v-model="model.target" placeholder="https://example.org/health"/>
    <p class="hint">使用 GET 请求，执行记录保留响应正文的前 64 KiB。</p>
  </el-form-item>
  <template v-else-if="model.kind === 'cleanup'">
    <el-form-item label="清理对象"><el-select v-model="model.target"><el-option v-for="(label,k) in logs" :key="k" :label="label" :value="k"/></el-select></el-form-item>
    <el-form-item label="保留天数"><el-input v-model.number="model.days" type="number" min="1"/></el-form-item>
  </template>
  <el-form-item v-else-if="model.kind === 'backup'" label="备份计划">
    <el-select v-model="model.target" filterable placeholder="选择已保存的备份计划">
      <el-option v-for="p in backups" :key="p.id" :value="p.id" :label="p.name"/>
    </el-select>
    <p v-if="error" class="form-error">{{ error }}</p>
    <router-link v-else-if="!backups.length" class="link" to="/backups">创建备份计划</router-link>
  </el-form-item>
</template>
