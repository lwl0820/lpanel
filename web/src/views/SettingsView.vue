<script setup lang="ts">
import { computed } from 'vue'
import { ElTabPane, ElTabs } from 'element-plus'
import { useRoute, useRouter } from 'vue-router'
import AppIcon from '../components/AppIcon.vue'
import PageHeader from '../components/PageHeader.vue'
import ToolInstallNotice from '../components/ToolInstallNotice.vue'
import AppearancePanel from '../components/AppearancePanel.vue'
import AccessPanel from '../components/AccessPanel.vue'
import MCPPanel from '../components/MCPPanel.vue'
import UpgradePanel from '../components/UpgradePanel.vue'
const route = useRoute()
const router = useRouter()
const tab = computed({
  get: () => route.query.tab === 'appearance' || route.query.tab === 'upgrade' || route.query.tab === 'mcp' ? route.query.tab : 'access',
  set: (value: string | number) => {
    void router.replace({ query: { ...route.query, tab: value === 'access' ? undefined : String(value) } })
  },
})
</script>
<template>
  <div class="page">
    <PageHeader title="面板设置"/>
    <ToolInstallNotice v-if="tab === 'access'" feature="sites"/>
    <el-tabs v-model="tab" class="settings" aria-label="面板设置分类">
      <el-tab-pane name="access" lazy>
        <template #label><AppIcon name="lock"/>访问设置</template>
        <AccessPanel/>
      </el-tab-pane>
      <el-tab-pane name="appearance" lazy>
        <template #label><AppIcon name="overview"/>界面风格</template>
        <AppearancePanel/>
      </el-tab-pane>
      <el-tab-pane name="mcp" lazy>
        <template #label><AppIcon name="key"/>MCP 接入</template>
        <MCPPanel/>
      </el-tab-pane>
      <el-tab-pane name="upgrade" lazy>
        <template #label><AppIcon name="up"/>版本升级</template>
        <UpgradePanel/>
      </el-tab-pane>
    </el-tabs>
  </div>
</template>

<style scoped>
.settings { min-width: 0; min-height: 0; display: flex; flex-direction: column; }
.settings :deep(.el-tabs__item) { gap: 8px; font-size: 15px; padding-bottom: 10px; }
.settings :deep(.el-tabs__header) { flex: none; margin-bottom: var(--gap); }
.settings :deep(.el-tabs__nav-wrap)::after { background: var(--line); height: 1px; }
.settings :deep(.el-tabs__content) { min-height: 0; overflow: auto; }

@media(max-width:560px) {
  .settings :deep(.el-tabs__item) { font-size: 14px; padding-inline: 9px; }
  .settings :deep(.el-tabs__item .icon) { display: none; }
}
</style>
