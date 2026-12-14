<script setup lang="ts">
import { icons, type IconName } from '../icons'
defineProps<{ name: IconName | 'logo' }>()
</script>

<template>
  <svg v-if="name === 'logo'" class="icon logo" viewBox="0 0 32 32" aria-hidden="true">
    <path fill="#08775f" d="M2 8 15 1 28 8 15 15Z"/>
    <path fill="#14ad85" d="M2 12 15 19 28 12V18L15 25 2 18Z"/>
    <path fill="#064b41" d="M2 21 15 28 28 21V25L15 32 2 25Z"/>
  </svg>
  <svg v-else class="icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" :stroke-width="name === 'more' ? 3.5 : 1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <path :d="icons[name]"/>
  </svg>
</template>
