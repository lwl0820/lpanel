<script setup lang="ts">
defineProps<{ message: string }>()
</script>

<template>
  <span>
    {{ message }}
    <router-link v-if="message.includes('Nginx')" class="link" to="/logs?source=error">查看 Nginx 错误日志</router-link>
  </span>
</template>
