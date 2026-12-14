<script setup lang="ts">
import AppIcon from './AppIcon.vue'
import { ElDropdown, ElDropdownItem, ElDropdownMenu } from 'element-plus'
import type { IconName } from '../icons'
export interface MenuItem { label: string; icon: IconName; danger?: boolean; disabled?: boolean; divided?: boolean; onSelect: () => void }
const props = defineProps<{ items: MenuItem[]; label: string; disabled?: boolean; triggerText?: string }>()
const select = (index: number) => props.items[index].onSelect()
</script>

<template>
  <el-dropdown trigger="click" placement="bottom-end" :disabled="disabled" @command="select">
    <button type="button" :disabled="disabled" :class="triggerText ? 'link' : 'icon-btn'" :aria-label="label" :title="label">
      {{ triggerText }}<AppIcon :name="triggerText ? 'down' : 'more'"/>
    </button>
    <template #dropdown>
      <el-dropdown-menu>
        <el-dropdown-item v-for="(item,i) in items" :key="item.label" :command="i" :disabled="item.disabled" :divided="item.divided" :class="{ danger: item.danger }">
          <AppIcon :name="item.icon"/>{{ item.label }}
        </el-dropdown-item>
      </el-dropdown-menu>
    </template>
  </el-dropdown>
</template>
