<script setup lang="ts">
import AppIcon from './AppIcon.vue'
import { ElButton } from 'element-plus'
import type { IconName } from '../icons'
defineProps<{ loading: boolean; error: string; empty?: boolean; icon?: IconName; title?: string; description?: string }>()
defineEmits<{ retry: [] }>()
</script>

<template>
  <div v-if="loading" role="status" class="state"><AppIcon class="spin" name="refresh"/>正在加载…</div>
  <div v-else-if="error" role="alert" class="state">
    <div class="symbol failure"><AppIcon name="alert"/></div>
    <h3>加载失败</h3><p>{{ error }}</p>
    <el-button @click="$emit('retry')"><AppIcon name="refresh"/>重试</el-button>
  </div>
  <div v-else-if="empty" class="state">
    <div v-if="icon" class="symbol"><AppIcon :name="icon"/></div>
    <h3>{{ title }}</h3><p v-if="description">{{ description }}</p>
    <slot name="empty-action"/>
  </div>
  <slot v-else/>
</template>

<style scoped>
.state { padding: 52px var(--pad); min-height: 210px; display: flex; flex-direction: column; justify-content: center; align-items: center; text-align: center; color: var(--muted); gap: 8px; }
.symbol { width: 60px; height: 60px; display: grid; place-items: center; margin-bottom: 12px; border-radius: 19px; color: var(--accent); background: var(--tint); box-shadow: 0 0 0 7px var(--selected); }
.symbol.failure { color: var(--red); background: var(--el-color-danger-light-9); box-shadow: 0 0 0 7px var(--wash); }
.symbol .icon { width: 28px; height: 28px; }
h3 { font-size: 17px; }
p { max-width: 38em; overflow-wrap: anywhere; }
.state :deep(.el-button) { margin-top: 12px; }
</style>
