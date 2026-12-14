<script setup lang="ts">
import AppIcon from './AppIcon.vue'
defineProps<{ placeholder: string }>()
const query = defineModel<string>({ required: true })
</script>

<template>
  <label class="query-field">
    <AppIcon name="search"/>
    <input v-model="query" type="search" :placeholder="placeholder" :aria-label="placeholder" @keydown.esc="query = ''"/>
  </label>
</template>

<style scoped>
.query-field { min-width: 0; max-width: 100%; width: 272px; }
@media(max-width:580px) { .query-field { width: 100%; } }
</style>
