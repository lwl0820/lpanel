<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElButton } from 'element-plus'
import { systemTools, type ToolFeature } from '../system-tools-api'
import { errorText } from '../format'
import { useOperation } from '../useOperation'
import AppIcon from './AppIcon.vue'

const titles: Record<ToolFeature, string> = {
  disks: '缺少磁盘管理工具', swap: '缺少交换空间管理工具', firewall: '未安装 UFW 防火墙',
  time: '手动校时缺少 systemd-timesyncd', dns: '缺少 DNS 查询工具', files: '缺少文件复制工具',
  overview: '缺少处理器信息查询工具', sites: '缺少网站管理工具', certificates: '缺少证书管理工具',
  projects: '缺少编排工具', images: '缺少镜像管理工具',
  mysql: '缺少 MySQL 导入导出工具', postgres: '缺少 PostgreSQL 导入导出工具',
  statistics: '网站日志尚未自动轮换',
}
const props = defineProps<{ feature: ToolFeature; missing?: string[]; disabled?: boolean }>()
const emit = defineEmits<{ installed: [] }>()
const installing = defineModel<boolean>('installing', { default: false })
const detected = ref<string[]>([])
const tools = computed(() => props.missing ?? detected.value)
const { operation, track } = useOperation(systemTools.operation)
const error = ref('')
const checkError = ref('')
const showLog = ref(false)

const title = computed(() => {
  if (checkError.value) return '无法检查所需工具'
  if (props.feature === 'statistics') return installing.value ? '正在启用自动轮换' : titles.statistics
  if (installing.value) return '正在安装所需工具'
  return error.value ? '安装未完成' : titles[props.feature]
})

const description = computed(() => {
  switch (props.feature) {
    case 'firewall': return '仅安装 UFW，启用防火墙需单独操作。'
    case 'statistics': return tools.value.includes('logrotate.timer') ? '启动系统日志轮换定时器后，每天自动归档访问日志。' : '需要安装 ' + tools.value.join('、') + ' 并启用系统日志轮换定时器。'
    case 'time': return '安装后可立即同步时间，系统也可能开启自动校时。'
    case 'images': return '安装 Docker 后可管理本机镜像。'
    case 'projects': return tools.value.includes('docker') ? '需要安装 Docker 和 Compose 插件。' : '需要安装 Docker Compose 插件。'
    case 'dns': return '安装 systemd-resolved 后可使用 resolvectl 读取系统 DNS 设置。'
    default: {
      const uses: Record<string, string> = {
        lsblk: '列出磁盘', blkid: '识别文件系统', wipefs: '检查空白磁盘', parted: '分区',
        'mkfs.ext4': 'Ext4 格式化', 'mkfs.xfs': 'XFS 格式化', mount: '挂载', umount: '卸载',
        dd: '创建交换文件', mkswap: '初始化交换空间', swapon: '启用交换空间', swapoff: '停用交换空间',
        cp: '复制文件和目录', lscpu: '读取处理器型号', nginx: '管理网站入口', certbot: '申请证书',
      }
      return tools.value.map(tool => uses[tool] ? `${uses[tool]}（${tool}）` : tool).join('、')
    }
  }
})

const buttonText = computed(() => {
  if (props.feature === 'statistics') return installing.value ? '启用中' : '启用自动轮换'
  if (installing.value) return '安装中'
  if (error.value) return '重试安装'
  if (props.feature === 'firewall') return '安装 UFW'
  if (props.feature === 'time') return '安装校时服务'
  return '安装缺少的工具'
})

async function check() {
  checkError.value = ''
  try {
    const result = await systemTools.check(props.feature)
    detected.value = result.missing_tools ?? []
  } catch (e) {
    checkError.value = errorText(e, '请稍后重新检查')
  }
}

onMounted(() => {
  if (!props.missing) void check()
})

async function install() {
  installing.value = true
  error.value = ''
  showLog.value = false
  operation.value = null
  try {
    const started = await systemTools.install(props.feature)
    const result = props.feature === 'statistics' ? await track(started, '启用自动轮换', '网站日志自动轮换已启用') : await track(started, '安装工具', '所需工具已就绪')
    if (result?.status === 'success') {
      detected.value = []
      emit('installed')
    } else if (result?.status === 'failed') {
      error.value = result.error || '请查看安装日志'
    }
  } catch (e) {
    error.value = errorText(e, '无法提交安装操作')
  } finally {
    installing.value = false
  }
}
</script>

<template>
  <div v-if="tools.length || installing || checkError" class="banner tool-notice" :class="installing ? 'run' : error ? 'bad' : 'warn'" :role="error ? 'alert' : 'status'">
    <AppIcon :name="installing ? 'download' : 'alert'"/>
    <div class="txt">
      <b>{{ title }}</b>
      <p>{{ checkError || error || description }}</p>
      <button v-if="error && operation?.log" type="button" class="link" :aria-expanded="showLog" @click="showLog = !showLog">{{ showLog ? '收起日志' : '查看日志' }}</button>
    </div>
    <el-button v-if="checkError" @click="check">重新检查</el-button>
    <el-button v-else type="primary" :loading="installing" :disabled="disabled" @click="install">
      <AppIcon v-if="!installing" name="download"/>
      {{ buttonText }}
    </el-button>
    <pre v-if="showLog && operation?.log" class="log">{{ operation.log }}</pre>
  </div>
</template>

<style scoped>
.tool-notice { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; gap: 10px 12px; }
.tool-notice > .icon { align-self: start; margin-top: 3px; }
.tool-notice p { font-size: 13px; line-height: 1.6; margin-top: 3px; }
.tool-notice .log { grid-column: 1 / -1; min-width: 0; }
@media(max-width: 600px) {
  .tool-notice { grid-template-columns: auto minmax(0, 1fr); }
  .tool-notice .el-button { grid-column: 1 / -1; }
}
</style>
