<script setup lang="ts">
defineProps<{ title: string; description?: string }>()
</script>

<template>
  <header class="page-head">
    <div>
      <h1>{{ title }}</h1>
      <p v-if="description" class="muted">{{ description }}</p>
    </div>
    <div v-if="$slots.default" class="actions"><slot/></div>
  </header>
</template>

<style scoped>
.page-head { display: flex; align-items: center; flex-wrap: wrap; gap: 14px 20px; justify-content: space-between; min-height: 42px; margin-bottom: 4px; }
.page-head > div:first-child { flex: 1 1 auto; }
p { margin: 6px 0 0; }
@media (max-width: 580px) {
  .page-head { margin: 0; }
  p { font-size: 13px; }
}
</style>
