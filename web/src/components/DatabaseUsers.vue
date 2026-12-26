<script setup lang="ts">
import { ref } from 'vue'
import { ElButton, ElDialog, ElForm, ElFormItem, ElInput, ElMessage, ElOption, ElSelect } from 'element-plus'
import { databases, type Catalog, type DatabaseServer, type DBUser } from '../database-api'
import { errorText } from '../format'
import { confirmAction } from '../useResource'
import AppIcon from './AppIcon.vue'

const props = defineProps<{ server: DatabaseServer; catalog: Catalog }>()
const emit = defineEmits<{ refresh: [] }>()
const labels = { create_user: '添加用户', password: '修改密码', permissions: '查看权限', grant: '授予权限', revoke: '撤销权限', drop_user: '删除用户' }
const visible = ref(false)
const busy = ref(false)
const operation = ref<keyof typeof labels>('create_user')
const user = ref('')
const host = ref('')
const database = ref('')
const password = ref('')
const permission = ref('read')
const keys = ref('*')
const output = ref('')
const error = ref('')
function open(action: keyof typeof labels, item?: DBUser) {
  operation.value = action
  user.value = item?.name || ''
  host.value = item?.host || 'localhost'
  database.value = props.catalog.databases[0]?.name ?? ''
  password.value = ''
  keys.value = '*'
  permission.value = 'read'
  output.value = ''
  error.value = ''
  visible.value = true
  if (action === 'permissions' && props.server.engine !== 'postgres') void submit()
}
async function submit() {
  const action = operation.value
  if (action === 'drop_user' && !await confirmAction('删除用户', `确认删除 ${props.server.name} 的用户 ${user.value}？`, '删除')) return
  busy.value = true
  error.value = ''
  try {
    const result = await databases.action(props.server.id, {
      operation: action, user: user.value, host: host.value, database: database.value,
      password: password.value, permission: permission.value, keys: keys.value,
    })
    if (action === 'permissions') output.value = result.message
    else {
      ElMessage.success(result.message)
      visible.value = false
      emit('refresh')
    }
  } catch (e) { error.value = errorText(e, '数据库用户操作失败') } finally { busy.value = false }
}
</script>

<template>
  <div class="panel-h">
    <h2>数据库用户 <span class="tag">{{ catalog.users.length }}</span></h2>
    <el-button @click="open('create_user')"><AppIcon name="plus"/>添加用户</el-button>
  </div>
  <p v-if="catalog.user_error" class="panel-b danger">无法读取用户。{{ catalog.user_error }}</p>
  <div v-else class="tbl-wrap">
    <table class="rtable">
      <thead><tr><th>用户</th><th>操作</th></tr></thead>
      <tbody><tr v-for="u in catalog.users" :key="u.name + '@' + u.host">
        <td><strong>{{ u.name }}</strong><span v-if="u.host" class="sub">允许来源 {{ u.host }}</span></td>
        <td><div class="row-act">
          <button class="link" @click="open('permissions',u)">查看权限</button>
          <button class="link" @click="open('grant',u)">授权</button>
          <button class="link" @click="open('revoke',u)">撤销</button>
          <button class="link" @click="open('password',u)">修改密码</button>
          <button class="link danger" @click="open('drop_user',u)">删除</button>
        </div></td>
      </tr></tbody>
    </table>
  </div>
  <el-dialog v-model="visible" :title="labels[operation]" width="540px" @closed="password = ''">
    <el-form label-position="top" @submit.prevent="submit">
      <el-form-item label="用户名" required><el-input v-model="user" :readonly="operation !== 'create_user'"/></el-form-item>
      <el-form-item v-if="server.engine === 'mysql'" label="允许来源"><el-input v-model="host" :readonly="operation !== 'create_user'" placeholder="localhost"/></el-form-item>
      <el-form-item v-if="operation === 'password' || operation === 'create_user'" label="密码" required>
        <el-input v-model="password" type="password" autocomplete="new-password" show-password/>
      </el-form-item>
      <el-form-item v-if="server.engine !== 'redis' && (operation === 'grant' || operation === 'revoke' || (operation === 'permissions' && server.engine === 'postgres'))" label="数据库">
        <el-select v-model="database" filterable @change="output = ''"><el-option v-for="d in catalog.databases" :key="d.name" :label="d.name" :value="d.name"/></el-select>
      </el-form-item>
      <template v-if="operation === 'grant'">
        <el-form-item label="权限">
          <el-select v-model="permission">
            <el-option value="read" label="读取"/><el-option value="write" label="读写"/><el-option value="all" label="全部权限"/>
          </el-select>
          <p v-if="server.engine === 'postgres'" class="hint">授予库连接、public 中已有表和序列，以及当前账号后续在 public 中创建的表和序列的对应权限。</p>
          <p v-if="server.engine !== 'redis'" class="hint">本次授权会追加权限。降低权限时，请先撤销原授权。</p>
          <p v-else class="hint">替换当前用户的命令与键范围规则，对所有逻辑库生效。全部权限包含实例管理命令。</p>
        </el-form-item>
        <el-form-item v-if="server.engine === 'redis'" label="允许访问的键"><el-input v-model="keys" placeholder="例如 cache:* 或 *"/></el-form-item>
      </template>
      <p v-if="operation === 'revoke'" class="hint">{{ server.engine === 'redis' ? '将撤销该用户的命令与键访问权限。' : '撤销该用户在所选库上的直接授权，继承权限仍可能有效。' }}</p>
      <pre v-if="output">{{ output }}</pre>
      <p v-if="error" class="form-error">{{ error }}</p>
      <el-button native-type="submit" :type="['drop_user','revoke'].includes(operation) ? 'danger' : 'primary'" :loading="busy">{{ labels[operation] }}</el-button>
    </el-form>
  </el-dialog>
</template>

<style scoped>
th:first-child { width: 37%; }
.el-form > .hint, pre { margin-bottom: 16px; }
</style>
