<script setup lang="ts">
import { ArrowDown, ArrowUp, Plus } from "@element-plus/icons-vue";
import type { BroadcastItem, BroadcastPage } from "@/lib/types";

const props = defineProps<{
  pages: BroadcastPage[];
  layers: BroadcastItem[];
  pageId: number | null;
  itemId: number | null;
  labels: Record<string, string>;
  disabled: boolean;
}>();

const emit = defineEmits<{
  create: [];
  selectPage: [id: number];
  selectLayer: [id: number];
  move: [index: number, delta: number];
}>();

function layerName(item: BroadcastItem) {
  if (item.item_type === "image") return item.content.split("/").at(-1) || "图片";
  return item.content || props.labels[item.item_type] || item.item_type;
}
</script>

<template>
  <div class="outline-contents">
    <section class="outline-section page-section" aria-label="页面列表">
      <header class="outline-heading">
        <h2>页面 <span>{{ pages.length }}</span></h2>
        <el-button size="small" text :icon="Plus" :disabled="disabled" aria-label="新建页面" @click="emit('create')">新建</el-button>
      </header>
      <div v-if="pages.length" class="outline-scroll">
        <div v-for="(page, index) in pages" :key="page.id" class="page-line" :class="{ active: page.id === pageId }">
          <button type="button" class="outline-row page-row" :aria-pressed="page.id === pageId" :disabled="disabled" @click="emit('selectPage', page.id)">
            <span class="ordinal">{{ index + 1 }}</span>
            <span class="row-name">
              <span class="ellipsis" :title="page.title">{{ page.title || '未命名' }}</span>
              <span class="row-meta">{{ Math.round((page.duration_ms || 10000) / 1000) }} 秒</span>
            </span>
          </button>
          <div v-if="pages.length > 1" class="page-order">
            <el-button size="small" text :icon="ArrowUp" aria-label="上移页面" :disabled="disabled || index === 0" @click="emit('move', index, -1)" />
            <el-button size="small" text :icon="ArrowDown" aria-label="下移页面" :disabled="disabled || index === pages.length - 1" @click="emit('move', index, 1)" />
          </div>
        </div>
      </div>
      <p v-else class="outline-empty">暂无页面</p>
    </section>

    <section v-if="pageId !== null" class="outline-section layer-section" aria-label="图层列表">
      <header class="outline-heading"><h2>图层 <span>{{ layers.length }}</span></h2></header>
      <div v-if="layers.length" class="outline-scroll">
        <button
          v-for="item in layers"
          :key="item.id"
          type="button"
          class="outline-row layer-row"
          :class="{ active: item.id === itemId }"
          :aria-pressed="item.id === itemId"
          :disabled="disabled"
          @click="emit('selectLayer', item.id)"
        >
          <span class="layer-kind">{{ labels[item.item_type] || item.item_type }}</span>
          <span class="ellipsis" :title="layerName(item)">{{ layerName(item) }}</span>
        </button>
      </div>
      <p v-else class="outline-empty">暂无图层</p>
    </section>
  </div>
</template>

<style scoped>
.outline-contents { display: flex; flex-direction: column; height: 100%; min-height: 0; }
.outline-section { display: flex; flex-direction: column; min-height: 0; }
.page-section { flex: 0 1 auto; max-height: 42%; }
.layer-section { flex: 1; border-top: 1px solid var(--app-border); }
.outline-heading { min-height: 43px; padding: 6px 10px 6px 12px; display: flex; align-items: center; justify-content: space-between; gap: 5px; }
.outline-heading h2 { font-size: 13px; font-weight: 650; margin: 0; }
.outline-heading h2 span { color: var(--el-text-color-secondary); font-size: 11px; font-weight: 500; margin-left: 4px; }
.outline-scroll { overflow: auto; min-height: 0; padding: 0 6px 8px; }
.outline-empty { color: var(--el-text-color-secondary); font-size: 12px; margin: 7px 12px 16px; }
.outline-row { display: flex; align-items: center; gap: 7px; width: 100%; min-width: 0; min-height: 35px; padding: 6px; border: 0; border-radius: 6px; background: transparent; color: var(--el-text-color-primary); text-align: left; font: inherit; font-size: 12px; cursor: pointer; }
.outline-row:hover:not(:disabled) { background: var(--el-fill-color-light); }
.outline-row:focus-visible { outline: 2px solid var(--el-color-primary); outline-offset: -2px; }
.outline-row:disabled { cursor: default; }
.page-line { display: flex; align-items: center; border-radius: 6px; }
.page-line.active, .layer-row.active { background: var(--el-color-primary-light-9); }
.active .outline-row, .outline-row.active { color: var(--el-color-primary); }
.page-line .page-row { flex: 1; }
.row-name { display: grid; min-width: 0; gap: 3px; }
.row-meta { color: var(--el-text-color-secondary); font-size: 11px; }
.ordinal { display: grid; place-items: center; flex: 0 0 20px; height: 23px; border-radius: 4px; background: var(--el-fill-color); font-size: 11px; font-variant-numeric: tabular-nums; }
.page-order { display: flex; align-items: center; flex: none; }
.page-order :deep(.el-button) { margin: 0; padding: 4px; }
.layer-kind { flex: none; color: var(--el-text-color-secondary); font-size: 10px; padding: 2px 4px; border-radius: 4px; background: var(--el-fill-color); }
.layer-row .ellipsis { flex: 1; min-width: 0; }
</style>
