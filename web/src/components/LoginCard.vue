<script setup lang="ts">
import { ref } from 'vue'
import type { LoginCaptcha } from '../api'
import AppIcon from './AppIcon.vue'
defineProps<{ error: string; submitting: boolean; captcha: LoginCaptcha; captchaLoading: boolean; captchaError: string }>()
const emit = defineEmits<{ submit: [username: string, password: string]; refreshCaptcha: [] }>()
const captchaAnswer = defineModel<string>('captchaAnswer', { required: true })
const username = ref('')
const password = ref('')
// 登录成功后由 App 卸载本组件，密码随之清除
const submit = () => emit('submit', username.value.trim(), password.value)
</script>
<template>
  <main class="login">
    <el-form class="login-card" label-position="top" @submit.prevent="submit">
      <div class="brand"><AppIcon name="logo"/>LPanel</div>
      <div><h1>登录服务器面板</h1><p class="sub">使用初始化时设置的管理员账号。</p></div>
      <el-alert v-if="error" :title="error" type="error" :closable="false" show-icon/>
      <div>
        <el-form-item label="用户名"><el-input v-model="username" name="username" autocomplete="username" autocapitalize="none" autocorrect="off" :spellcheck="false" placeholder="请输入用户名"/></el-form-item>
        <el-form-item label="密码"><el-input v-model="password" name="password" type="password" show-password autocomplete="current-password" placeholder="请输入密码"/></el-form-item>
        <el-form-item v-if="captcha.required" label="验证码" for="login-captcha">
          <div class="login-captcha">
            <el-input id="login-captcha" v-model="captchaAnswer" name="captcha" autocomplete="off" inputmode="numeric" autocapitalize="none" :spellcheck="false" placeholder="请输入图片中的数字" :disabled="!captcha.image || captchaLoading || submitting" required/>
            <img v-if="captcha.image" :src="captcha.image" alt="登录验证码图片">
            <el-button v-if="!captchaError" native-type="button" :loading="captchaLoading" :disabled="submitting" @click="emit('refreshCaptcha')">换一张</el-button>
          </div>
        </el-form-item>
      </div>
      <div v-if="captchaError">
        <el-alert :title="captchaError" type="error" :closable="false" show-icon/>
        <el-button native-type="button" text type="primary" :disabled="submitting" @click="emit('refreshCaptcha')">重新加载验证码</el-button>
      </div>
      <el-button native-type="submit" type="primary" size="large" :loading="submitting" :disabled="captchaLoading || (captcha.required && !captcha.image)" class="login-submit">登录</el-button>
      <p class="login-foot">LPanel · 服务器管理面板</p>
    </el-form>
  </main>
</template>
