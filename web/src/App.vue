<script setup lang="ts">
import { onMounted, ref, watchEffect } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import { APIError, auth, type LoginCaptcha, type User } from './api'
import { errorText } from './format'
import { LOGIN_TITLE, pageTitle } from './router'
import AppIcon from './components/AppIcon.vue'
import LoginCard from './components/LoginCard.vue'
import type { IconName } from './icons'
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
const navigation: { path: string; label: string; shortLabel?: string; icon: IconName }[] = [
  { path: '/', label: '概览', icon: 'overview' },
  { path: '/projects', label: '容器管理', shortLabel: '容器', icon: 'projects' },
  { path: '/programs', label: '程序管理', shortLabel: '程序', icon: 'play' },
  { path: '/sites', label: '静态网站', shortLabel: '网站', icon: 'sites' },
  { path: '/domains', label: '域名与证书', shortLabel: '域名', icon: 'domains' },
  { path: '/server', label: '服务器管理', shortLabel: '服务器', icon: 'server' },
  { path: '/settings', label: '面板设置', shortLabel: '设置', icon: 'settings' },
]
watchEffect(() => { document.title = user.value ? pageTitle(route) : LOGIN_TITLE })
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
  <div v-if="loading" class="loading-screen" role="status"><span class="spin"></span>正在连接面板…</div>
  <LoginCard v-else-if="!user" v-model:captcha-answer="captchaAnswer" :error="error" :submitting="submitting" :captcha="captcha" :captcha-loading="captchaLoading" :captcha-error="captchaError" @submit="login" @refresh-captcha="loadCaptcha(true)"/>
  <div v-else class="app">
    <aside class="side">
      <RouterLink class="brand" to="/"><AppIcon name="logo"/>LPanel</RouterLink>
      <nav class="nav" aria-label="主导航">
        <RouterLink v-for="item in navigation" :key="item.path" :to="item.path" :aria-label="item.label" :class="{ active: route.path.startsWith(`${item.path}/`) || (item.path === '/projects' && route.meta.section === 'containers') }" active-class="" exact-active-class="active">
          <AppIcon :name="item.icon"/><span :class="{ 'nav-full': item.shortLabel }">{{ item.label }}</span><span v-if="item.shortLabel" class="nav-short">{{ item.shortLabel }}</span>
        </RouterLink>
      </nav>
      <div class="side-foot"><span class="avatar">{{ user.username.slice(0, 1).toUpperCase() }}</span><span class="who">{{ user.username }}<span>管理员</span></span><button type="button" class="icon-btn" aria-label="退出登录" title="退出登录" @click="logout"><AppIcon name="logout"/></button></div>
    </aside>
    <div class="main-col">
      <header class="topbar"><RouterLink class="brand" to="/"><AppIcon name="logo"/>LPanel</RouterLink><el-button text size="small" @click="logout">退出</el-button></header>
      <main class="main">
        <div class="content">
          <nav v-if="route.meta.section === 'containers'" class="section-nav" aria-label="容器管理">
            <RouterLink to="/projects">编排项目</RouterLink>
            <RouterLink to="/images">镜像管理</RouterLink>
          </nav>
          <nav v-if="route.path.startsWith('/server/')" class="section-nav" aria-label="服务器管理">
            <RouterLink to="/server/monitor">服务器监控</RouterLink>
            <RouterLink to="/server/processes">实时进程</RouterLink>
            <RouterLink to="/server/files">文件管理</RouterLink>
            <RouterLink to="/server/firewall">防火墙</RouterLink>
            <RouterLink to="/server/swap">交换空间</RouterLink>
            <RouterLink to="/server/time">时区与时间同步</RouterLink>
            <RouterLink to="/server/dns">DNS 设置</RouterLink>
          </nav>
          <RouterView :key="route.path === '/server/files' ? route.fullPath : undefined"/>
        </div>
      </main>
    </div>
  </div>
</template>
