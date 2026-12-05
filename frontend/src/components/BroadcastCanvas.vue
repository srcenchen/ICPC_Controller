<script setup lang="ts">
import { computed, ref, type CSSProperties } from "vue";
import { Rank } from "@element-plus/icons-vue";
import { boxOf, moveBox, resizeBox, type BroadcastBox, type ResizeCorner } from "@/lib/broadcastGeometry";
import type { BroadcastItem } from "@/lib/types";

const props = defineProps<{
  items: BroadcastItem[];
  background: string;
  draft: BroadcastItem | null;
  hasItemChanges: boolean;
  disabled: boolean;
  labels: Record<string, string>;
}>();

const emit = defineEmits<{
  select: [id: number | null];
  position: [id: number, box: BroadcastBox];
}>();

const corners = ["nw", "ne", "sw", "se"] as const;
const alignments: Record<string, string> = { left: "flex-start", center: "center", right: "flex-end" };
const arrows: Record<string, [number, number]> = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] };
const stage = ref<HTMLElement | null>(null);
const pointer = ref<{
  id: number;
  itemID: number;
  handle: ResizeCorner | "move";
  x: number;
  y: number;
  stageWidth: number;
  stageHeight: number;
  initial: BroadcastBox;
  latest: BroadcastBox | null;
} | null>(null);

const orderedItems = computed(() => [...props.items].sort((a, b) => a.z_index - b.z_index || a.id - b.id));
const selection = computed(() => props.draft && position(props.draft));
const gripSide = computed(() => {
  const box = selection.value;
  if (!box) return "inside";
  if (box.pos_y >= 8) return "above";
  return box.pos_y + box.height <= 92 ? "below" : "inside";
});

function preview(item: BroadcastItem) {
  return props.draft?.id === item.id ? props.draft : item;
}

function position(item: BroadcastItem) {
  return pointer.value?.itemID === item.id && pointer.value.latest ? pointer.value.latest : preview(item);
}

function positionStyle({ pos_x, pos_y, width, height }: BroadcastBox): CSSProperties {
  return { left: pos_x + "%", top: pos_y + "%", width: width + "%", height: height + "%" };
}

function itemStyle(item: BroadcastItem): CSSProperties {
  const shown = preview(item);
  return {
    ...positionStyle(position(item)),
    color: shown.font_color || "#fff",
    backgroundColor: shown.bg_color,
    fontSize: (Number(shown.font_size) || 4) + "cqh",
    fontWeight: shown.font_weight || "600",
    borderRadius: (shown.border_radius || "0") + "px",
    zIndex: shown.z_index,
  };
}

function shownText(item: BroadcastItem) {
  if (item.item_type === "clock") return "12:00:00";
  if (item.item_type === "countdown") return "04:59:59";
  return preview(item).content || props.labels[item.item_type] || item.item_type;
}

function begin(event: PointerEvent, item: BroadcastItem, handle: ResizeCorner | "move" = "move") {
  const element = stage.value;
  if (!element || props.disabled || pointer.value || !event.isPrimary || event.button !== 0) return;
  event.preventDefault();
  element.focus({ preventScroll: true });
  if (props.draft?.id !== item.id) {
    emit("select", item.id);
    if (props.hasItemChanges) return;
  }
  const bounds = element.getBoundingClientRect();
  if (!bounds.width || !bounds.height) return;
  element.setPointerCapture(event.pointerId);
  pointer.value = {
    id: event.pointerId, itemID: item.id, handle, x: event.clientX, y: event.clientY,
    stageWidth: bounds.width, stageHeight: bounds.height, initial: boxOf(preview(item)), latest: null,
  };
}

function drag(event: PointerEvent) {
  const active = pointer.value;
  if (!active || active.id !== event.pointerId) return;
  const dx = event.clientX - active.x;
  const dy = event.clientY - active.y;
  if (!active.latest && Math.hypot(dx, dy) < 3) return;
  const x = dx * 100 / active.stageWidth;
  const y = dy * 100 / active.stageHeight;
  active.latest = active.handle === "move"
    ? moveBox(active.initial, active.initial.pos_x + x, active.initial.pos_y + y)
    : resizeBox(active.initial, active.handle, x, y);
}

function finish(event: PointerEvent, accept: boolean) {
  const active = pointer.value;
  if (!active || active.id !== event.pointerId) return;
  if (accept) drag(event);
  pointer.value = null;
  if (accept && active.latest) emit("position", active.itemID, active.latest);
}

function useArrows(event: KeyboardEvent) {
  const item = props.draft;
  const direction = arrows[event.key];
  if (!item || !direction || event.metaKey || event.ctrlKey || event.altKey) return;
  event.preventDefault();
  if (props.disabled || pointer.value) return;
  const distance = event.shiftKey ? 5 : 0.5;
  emit("position", item.id, moveBox(boxOf(item), item.pos_x + direction[0] * distance, item.pos_y + direction[1] * distance));
}
</script>

<template>
  <div class="canvas-viewport">
    <div
      ref="stage"
      class="broadcast-stage"
      tabindex="0"
      aria-label="广播画布"
      :style="{ backgroundColor: background }"
      @keydown.self="useArrows"
      @pointerdown.left.self="emit('select', null)"
      @pointermove="drag"
      @pointerup="finish($event, true)"
      @pointercancel="finish($event, false)"
      @lostpointercapture="finish($event, false)"
    >
      <div class="artwork" @pointerdown.left.self="emit('select', null)">
        <div
          v-for="item in orderedItems"
          :key="item.id"
          class="canvas-item"
          :style="itemStyle(item)"
          @pointerdown="begin($event, item)"
        >
          <img v-if="item.item_type === 'image' && preview(item).content" :src="preview(item).content" alt="" draggable="false" />
          <div
            v-else
            class="item-text"
            :class="{ ticker: item.item_type === 'scrolling_notice' }"
            :style="{ textAlign: preview(item).text_align as CSSProperties['textAlign'], justifyContent: alignments[preview(item).text_align] || 'center' }"
          >{{ shownText(item) }}</div>
        </div>
      </div>
      <div v-if="draft && selection" class="selection" :style="positionStyle(selection)">
        <span class="move-grip" :class="gripSide" title="拖动选中图层" @pointerdown="begin($event, draft)">
          <el-icon><Rank /></el-icon>
        </span>
        <span
          v-for="corner in corners"
          :key="corner"
          class="handle"
          :class="corner"
          @pointerdown="begin($event, draft, corner)"
        />
      </div>
    </div>
  </div>
</template>

<style scoped>
.canvas-viewport {
  display: grid;
  place-items: center;
  min-width: 0;
  min-height: 0;
  padding: clamp(8px, 1.8cqw, 22px);
  container-type: size;
  background: var(--el-fill-color);
}
.broadcast-stage {
  position: relative;
  width: min(100cqw, 177.777cqh, 1280px);
  aspect-ratio: 16 / 9;
  overflow: hidden;
  container-type: size;
  box-shadow: 0 6px 22px rgb(0 0 0 / 18%);
  outline: 1px solid var(--app-border);
  user-select: none;
  touch-action: none;
}
.broadcast-stage:focus-visible { outline: 2px solid var(--el-color-primary); }
.artwork { position: absolute; inset: 0; z-index: 0; }
.canvas-item { position: absolute; overflow: hidden; cursor: move; }
.canvas-item img { width: 100%; height: 100%; object-fit: contain; display: block; pointer-events: none; }
.item-text { width: 100%; height: 100%; display: flex; align-items: center; white-space: pre-wrap; overflow-wrap: anywhere; padding: 0 0.5cqw; }
.item-text.ticker { white-space: nowrap; overflow: hidden; justify-content: flex-start !important; }
.selection { position: absolute; z-index: 1; pointer-events: none; box-shadow: inset 0 0 0 1px var(--el-color-primary); }
.move-grip, .handle { position: absolute; pointer-events: auto; display: grid; place-items: center; color: #fff; background: var(--el-color-primary); }
.move-grip { top: 4px; left: 50%; width: 22px; height: 13px; transform: translateX(-50%); border-radius: 3px; font-size: 13px; cursor: move; }
.move-grip.above { top: auto; bottom: calc(100% + 3px); }
.move-grip.below { top: calc(100% + 3px); }
.handle { width: 10px; height: 10px; border: 1px solid #fff; border-radius: 2px; }
.handle.nw { top: 0; left: 0; cursor: nwse-resize; }
.handle.ne { top: 0; right: 0; cursor: nesw-resize; }
.handle.sw { bottom: 0; left: 0; cursor: nesw-resize; }
.handle.se { bottom: 0; right: 0; cursor: nwse-resize; }
</style>
