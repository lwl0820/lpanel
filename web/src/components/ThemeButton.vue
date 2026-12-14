<script setup lang="ts">
import { computed } from 'vue'
import { darkMode, toggleTheme } from '../theme'
import AppIcon from './AppIcon.vue'

const label = computed(() => darkMode.value ? '切换到浅色模式' : '切换到深色模式')
</script>

<template>
  <button type="button" class="icon-btn" :aria-label="label" :title="label" @click="toggleTheme">
    <AppIcon :name="darkMode ? 'sun' : 'moon'"/>
  </button>
</template>
