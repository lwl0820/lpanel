<script setup lang="ts">
defineProps<{ items: { label: string; value: string | number; detail?: string; danger?: boolean }[] }>()
</script>

<template>
  <div class="strip">
    <section v-for="item in items" :key="item.label" class="panel metric">
      <h2>{{ item.label }}</h2>
      <strong :class="{ danger: item.danger }">{{ item.value }}</strong>
      <p v-if="item.detail" class="sub">{{ item.detail }}</p>
    </section>
  </div>
</template>

<style scoped>
.strip { display: grid; grid-auto-columns: 1fr; grid-auto-flow: column; gap: var(--gap); }
.metric { padding: 17px var(--pad); }
h2 { font-size: 14px; font-weight: 500; color: var(--secondary); }
strong { display: block; margin-top: 7px; font-size: clamp(20px, 2vw, 28px); font-weight: 630; letter-spacing: -.04em; font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
@media(max-width:980px) { .strip { grid-template-columns: repeat(2,minmax(0,1fr)); grid-auto-flow: row; } }
@media(max-width:580px) { .metric { padding: 12px; } h2 { font-size: 13px; } strong { font-size: 18px; } }
</style>
