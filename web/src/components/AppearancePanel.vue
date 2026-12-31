<script setup lang="ts">
import { darkMode, layout, layouts, selectLayout, toggleTheme } from '../theme'
import AppIcon from './AppIcon.vue'
</script>

<template>
  <section class="appearance">
    <div class="setting-line panel panel-b">
      <div><h2>界面风格</h2><p class="sub">选择后立即生效，保存在当前浏览器中。</p></div>
      <div class="segments inline">
        <button v-for="dark in [false,true]" :key="String(dark)" :aria-pressed="darkMode === dark" @click="darkMode !== dark && toggleTheme()">
          <AppIcon :name="dark ? 'moon' : 'sun'"/> {{ dark ? '深色' : '浅色' }}
        </button>
      </div>
    </div>
    <div class="choices">
      <button v-for="(item,i) in layouts" :key="item.id" class="panel choice" :aria-pressed="layout === item.id" @click="selectLayout(item.id)">
        <span class="preview" :data-preview="item.id" aria-hidden="true">
          <span class="menu"><i v-for="k in 6" :key="k"/></span>
          <span class="bar"/>
          <span class="stats"><i v-for="k in 4" :key="k"/></span>
          <span class="chart">
            <svg viewBox="0 0 180 48" preserveAspectRatio="none">
              <path d="M0 35 12 27 20 31 28 12 35 28 45 26 52 33 65 31 78 16 91 23 98 18 113 29 121 24 130 26 146 9 157 20 166 16 180 22V48H0Z" fill="currentColor" opacity=".12"/>
              <path d="M0 35 12 27 20 31 28 12 35 28 45 26 52 33 65 31 78 16 91 23 98 18 113 29 121 24 130 26 146 9 157 20 166 16 180 22" fill="none" stroke="currentColor" stroke-width="2"/>
            </svg>
          </span>
          <span class="list"><i/><i/><i/></span>
        </span>
        <span class="caption"><strong>{{ 'ABCDE'[i] }} · {{ item.name }}</strong><AppIcon v-if="layout === item.id" name="check"/></span>
        <span class="sub">{{ item.detail }}</span>
      </button>
    </div>
  </section>
</template>

<style scoped>
.appearance { display: grid; gap: var(--gap); }
.choices { display: grid; grid-template-columns: repeat(3,minmax(0,1fr)); gap: var(--gap); padding: 2px; }
.choice { text-align: left; padding: 12px; display: flex; flex-direction: column; }
.choice:hover, .choice[aria-pressed=true] { border-color: var(--accent); }
.choice[aria-pressed=true] { box-shadow: 0 0 0 1px var(--accent); }
.caption { display: flex; align-items: center; justify-content: space-between; width: 100%; color: var(--accent); margin: 12px 0 2px; }
.caption strong { font-size: 16px; }
.preview {
  --paper: white; --tone: #3565d3; color: var(--tone); background: #edf1fa; border-radius: 7px;
  display: grid; width: 100%; height: clamp(115px,17vh,184px); gap: 5px; padding: 7px;
  grid-template: 'menu bar bar' 15% 'menu stats stats' 24% 'menu chart list' 1fr / 19% 1fr 24%;
}
.preview > span, .stats i { min-width: 0; min-height: 0; background: var(--paper); border-radius: 3px; }
.menu, .list { display: flex; flex-direction: column; justify-content: space-evenly; padding: 0 12%; }
.menu { grid-area: menu; }
.bar { grid-area: bar; }
.preview .stats { grid-area: stats; display: flex; gap: 4px; background: transparent; }
.stats i { flex: 1; border-left: 3px solid currentColor; }
.chart { grid-area: chart; position: relative; }
.chart svg { position: absolute; inset: 5%; width: 90%; height: 90%; }
.list { grid-area: list; }
.list i, .menu i { background: currentColor; opacity: .22; height: 4px; border-radius: 2px; }
.menu i:first-child, .list i:first-child { opacity: .85; }
[data-preview=top] { --tone: #08775f; background: #e3eee9; grid-template: 'menu menu' 15% 'bar bar' 10% 'stats stats' 19% 'chart list' 1fr / 1fr 23%; }
[data-preview=top] .menu, [data-preview=tasks] .menu { flex-direction: row; align-items: center; padding: 0; }
[data-preview=top] .menu { background: #103d36; color: white; }
[data-preview=top] .menu i, [data-preview=tasks] .menu i { width: 10%; }
[data-preview=workbench] { --tone: #63dacf; --paper: #202b39; background: #0e141d; grid-template: 'menu bar' 14% 'menu stats' 16% 'menu chart' 1fr 'menu list' 22% / 9% 1fr; }
[data-preview=workbench] .list { padding: 0 66% 0 3%; }
[data-preview=tree] { --tone: #684acc; background: #eeecf7; grid-template: 'menu bar bar' 16% 'menu chart stats' 1fr 'menu list list' 20% / 27% 1fr 26%; }
[data-preview=tree] .menu i:nth-child(n+2):nth-child(-n+4) { margin-left: 24%; }
[data-preview=tree] .stats { display: grid; grid-template-columns: repeat(2,1fr); }
[data-preview=tasks] { --tone: #bb492a; background: #f3efe7; grid-template: 'menu menu' 15% 'list stats' 22% 'list chart' 1fr 'list bar' 14% / 31% 1fr; }
@media(min-width:1280px) { .choices { grid-template-columns: repeat(5,1fr); } }
@media(max-width:980px) { .choices { grid-template-columns: repeat(2,minmax(0,1fr)); } }
@media(max-width:680px) {
  .choices { grid-template-columns: 1fr; }
  .choice { display: grid; grid-template-columns: 35% 1fr; gap: 2px 12px; align-items: center; }
  .caption { margin: 0; }
  .preview { grid-row: span 2; height: 82px; padding: 4px; gap: 3px; }
  .preview i { height: 2px; }
  .stats i { height: auto; }
}
</style>
