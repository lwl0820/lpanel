<script setup lang="ts">
import { onMounted, ref, watchEffect } from 'vue'
import { ElConfigProvider, ElMessage } from 'element-plus'
import { useRoute } from 'vue-router'
import zhCn from 'element-plus/es/locale/lang/zh-cn'
import { APIError, auth, type LoginCaptcha, type User } from './api'
import { errorText } from './format'
import { LOGIN_TITLE, pageTitle } from './router'
import { activeNode } from './nodes-api'
import AppIcon from './components/AppIcon.vue'
import LoginCard from './components/LoginCard.vue'
import WorkspaceShell from './components/WorkspaceShell.vue'
const props = defineProps<{ loginPath: string }>()
const route = useRoute()
const user = ref<User | null>(null)
const loading = ref(true)
const submitting = ref(false)
const error = ref('')
const captcha = ref<LoginCaptcha>({ required: false })
const captchaAnswer = ref('')
const captchaLoading = ref(false)
const captchaError = ref('')
watchEffect(() => {
  const prefix = activeNode.value ? `${activeNode.value.name} · ` : ''
  document.title = user.value ? prefix + pageTitle(route) : LOGIN_TITLE
})
onMounted(async () => {
  try {
    const currentUser = await auth.me()
    if (props.loginPath) {
      window.location.replace('/')
      return
    }
    user.value = currentUser
  } catch (e) {
    const guest = e instanceof APIError && (e.status === 401 || (props.loginPath && e.status === 404))
    if (guest) await loadCaptcha()
    else error.value = errorText(e, '连接服务器失败')
  }
  loading.value = false
})
async function loadCaptcha(refresh = false) {
  captchaLoading.value = true
  captchaError.value = ''
  captchaAnswer.value = ''
  try {
    captcha.value = await auth.captcha(props.loginPath, refresh)
  } catch {
    captcha.value = { required: captcha.value.required }
    captchaError.value = '验证码加载失败，请重试'
  } finally {
    captchaLoading.value = false
  }
}
async function login(username: string, password: string) {
  if (submitting.value || captchaLoading.value || (captcha.value.required && !captcha.value.image)) return
  if (!username || !password) { error.value = '请输入管理员账号和密码'; return }
  submitting.value = true; error.value = ''
  try {
    const currentUser = await auth.login(username, password, props.loginPath, captchaAnswer.value.trim() || undefined)
    if (props.loginPath) {
      window.location.replace('/')
      return
    }
    user.value = currentUser
  } catch (e) {
    error.value = errorText(e, '登录失败')
    if (captcha.value.required || (e instanceof APIError && ['invalid_credentials', 'captcha_required', 'invalid_captcha'].includes(e.code))) {
      captcha.value = { required: true }
      await loadCaptcha()
    }
  } finally {
    submitting.value = false
  }
}
async function logout() {
  try { await auth.logout() } catch (e) {
    if (!(e instanceof APIError && (e.status === 401 || e.status === 404))) {
      ElMessage.error(e instanceof Error ? e.message : '退出失败')
      return
    }
  }
  window.location.replace('/')
}
</script>

<template>
  <el-config-provider :locale="zhCn">
    <div v-if="loading" class="boot" role="status"><AppIcon name="logo"/>正在连接面板…</div>
    <LoginCard v-else-if="!user" v-model:captcha-answer="captchaAnswer" :error="error" :submitting="submitting"
      :captcha="captcha" :captcha-loading="captchaLoading" :captcha-error="captchaError" @refresh-captcha="loadCaptcha(true)" @submit="login"/>
    <WorkspaceShell v-else :username="user.username" @logout="logout">
      <router-view/>
    </WorkspaceShell>
  </el-config-provider>
</template>
