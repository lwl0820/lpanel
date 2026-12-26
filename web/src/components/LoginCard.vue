<script setup lang="ts">
import { ref } from 'vue'
import { ElButton, ElInput } from 'element-plus'
import type { LoginCaptcha } from '../api'
import AppIcon from './AppIcon.vue'
import ServerStack from './ServerStack.vue'
import ThemeButton from './ThemeButton.vue'
defineProps<{ error: string; submitting: boolean; captcha: LoginCaptcha; captchaLoading: boolean; captchaError: string; totpRequired: boolean }>()
const code = defineModel<string>('code', { required: true })
const emit = defineEmits<{ submit: [username: string, password: string]; refreshCaptcha: [] }>()
const captchaAnswer = defineModel<string>('captchaAnswer', { required: true })
const username = ref('')
const password = ref('')
const host = window.location.host
</script>

<template>
  <main class="login">
    <ThemeButton class="theme"/>
    <div class="drawing">
      <div class="brand"><AppIcon name="logo"/>LPanel</div>
      <ServerStack class="stack"/>
    </div>
    <div class="login-body">
      <form class="login-form" @submit.prevent="emit('submit', username.trim(), password)">
        <h1>登录控制台</h1>
        <p class="host"><AppIcon name="server"/>{{ host }}</p>
        <label for="login-account">账号</label>
        <el-input id="login-account" v-model="username" name="username" autocomplete="username" placeholder="请输入账号">
          <template #prefix><AppIcon name="user"/></template>
        </el-input>
        <label for="login-password">密码</label>
        <el-input id="login-password" v-model="password" name="password" autocomplete="current-password" type="password" show-password placeholder="请输入密码">
          <template #prefix><AppIcon name="lock"/></template>
        </el-input>
        <template v-if="totpRequired">
          <label for="login-totp">动态码</label>
          <el-input id="login-totp" v-model="code" name="otp" autofocus autocomplete="one-time-code" inputmode="numeric" maxlength="6" placeholder="验证器中的 6 位数字"/>
        </template>
        <template v-if="captcha.required">
          <label for="login-code">图片验证码</label>
          <div class="captcha-line">
            <el-input id="login-code" v-model="captchaAnswer" name="captcha" autocomplete="off" inputmode="numeric" placeholder="输入图中的数字"/>
            <button v-if="captcha.image" type="button" title="换一张" aria-label="换一张验证码" :disabled="captchaLoading" @click="emit('refreshCaptcha')">
              <img :src="captcha.image" alt="验证码"/>
            </button>
          </div>
        </template>
        <p v-if="captchaError" class="form-error" role="alert">{{ captchaError }} <button type="button" class="link" :disabled="captchaLoading" @click="emit('refreshCaptcha')">重新加载</button></p>
        <p v-if="error" class="form-error" role="alert">{{ error }}</p>
        <el-button type="primary" native-type="submit" :loading="submitting" :disabled="captchaLoading || (captcha.required && !captcha.image)">
          {{ submitting ? '正在登录' : '登录' }}<AppIcon v-if="!submitting" name="arrow"/>
        </el-button>
      </form>
    </div>
  </main>
</template>

<style scoped>
.theme { position: absolute; right: 24px; top: 24px; z-index: 1; }
.login { min-height: 100dvh; display: grid; grid-template-columns: 53fr 47fr; background: var(--surface); }
.drawing {
  display: grid; place-items: center; position: relative; overflow: hidden;
  background: radial-gradient(ellipse at 48% 39%, #f6fffa, transparent 58%), linear-gradient(138deg,#e7f5ef,#d3ece4);
}
.drawing::before {
  content: ''; position: absolute; inset: 0;
  background: repeating-linear-gradient(28deg, #3a897420 0 1px, transparent 1px 46px),
    repeating-linear-gradient(-28deg, #3a897420 0 1px, transparent 1px 46px);
  mask-image: radial-gradient(ellipse, black 12%, transparent 78%);
}
.drawing .stack { width: min(96%, 86vh, 900px); position: relative; }
:global(html.dark .login .drawing) { background: radial-gradient(ellipse at center, #214c47, #122825 80%); }
:global(html.dark .login .stack) { filter: brightness(.86); }
.drawing .brand { position: absolute; top: 44px; left: 7%; }
.login-body { display: grid; place-items: center; padding: 48px 9%; }
.login-form { width: min(100%,380px); --el-component-size: 48px; }
h1 { font-size: 32px; font-weight: 650; letter-spacing: -.8px; }
.host { display: flex; gap: 8px; align-items: center; margin: 10px 0 36px; color: var(--muted); overflow-wrap: anywhere; }
label { display: block; margin: 22px 0 9px; font-weight: 600; }
.login-form :deep(.el-input__wrapper) { padding-inline: 15px; }
.login-form :deep(.el-input__inner) { font-size: 16px; }
.login-form .el-button { width: 100%; margin-top: 32px; font-size: 16px; height: 50px; }
.captcha-line { display: flex; gap: 12px; }
.captcha-line img { display: block; max-width: min(35vw, 158px); border-radius: 6px; }
@media(min-width: 821px) {
  .login { height: 100dvh; grid-template-rows: minmax(0,1fr); }
  .login-body { overflow: auto; }
}
@media(max-width: 820px) {
  .theme { right: 12px; top: 10px; }
  .login { grid-template-columns: minmax(0,1fr); place-content: center; justify-items: center; padding: 52px 7% 32px; background: linear-gradient(var(--tint), var(--surface) 46vh); }
  .drawing, .login-body { width: min(100%,380px); padding: 0; }
  .drawing { display: flex; justify-content: space-between; height: clamp(90px,17vh,150px); background: none; margin-bottom: 20px; }
  :global(html.dark .login .drawing) { background: none; }
  .drawing .brand { position: static; }
  .drawing .stack { width: 50%; max-height: 100%; }
  .drawing::before { display: none; }
  h1 { font-size: 27px; }
}
@media(max-width: 820px) and (max-height: 680px) {
  .drawing { height: auto; }
  .drawing .stack { display: none; }
}
</style>
