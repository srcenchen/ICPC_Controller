<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from "vue";
import { screenFrameURL } from "@/lib/api";
import { fetchFrame } from "@/lib/framePool";

const props = defineProps<{ id: number; room: string; interval: number; paused?: boolean }>();

const src = ref("");
const error = ref("");
const loading = ref(false);
const tile = ref<HTMLElement | null>(null);
const inView = ref(false);
const foreground = ref(false);
let observer: IntersectionObserver | null = null;

function setFrame(url: string) {
  if (src.value) URL.revokeObjectURL(src.value);
  src.value = url;
}

function wait(ms: number, signal: AbortSignal) {
  if (signal.aborted) return Promise.resolve();
  return new Promise<void>((resolve) => {
    const finish = () => {
      clearTimeout(timer);
      signal.removeEventListener("abort", finish);
      resolve();
    };
    const timer = setTimeout(finish, ms);
    signal.addEventListener("abort", finish, { once: true });
  });
}

async function refresh(url: string, signal: AbortSignal) {
  while (!signal.aborted) {
    const started = Date.now();
    try {
      const frame = await fetchFrame(url, signal);
      if (signal.aborted) {
        URL.revokeObjectURL(frame);
        return;
      }
      setFrame(frame);
      error.value = "";
    } catch (err) {
      if (signal.aborted) return;
      error.value = err instanceof Error && err.name !== "AbortError" ? err.message : "画面不可用";
    } finally {
      if (!signal.aborted) loading.value = false;
    }
    const interval = error.value ? Math.max(props.interval * 3, 5000) : props.interval;
    await wait(Math.max(0, interval - (Date.now() - started)), signal);
  }
}

function updateVisibility() {
  foreground.value = document.visibilityState === "visible";
}

watch(
  [inView, foreground, () => props.paused, () => props.room, () => props.id],
  ([visible, active, paused, room, id], previous, onCleanup) => {
    if (!active || !visible || previous[3] !== room || previous[4] !== id) {
      setFrame("");
      error.value = "";
    }
    loading.value = false;
    if (!visible || !active || paused) return;
    const controller = new AbortController();
    onCleanup(() => controller.abort());
    loading.value = !src.value;
    void refresh(screenFrameURL(room, id), controller.signal);
  },
);

onMounted(() => {
  observer = new IntersectionObserver(([entry]) => {
    inView.value = entry.isIntersecting && entry.intersectionRect.width > 0 && entry.intersectionRect.height > 0;
  }, { threshold: [0, 0.001] });
  if (tile.value) observer.observe(tile.value);
  document.addEventListener("visibilitychange", updateVisibility);
  updateVisibility();
});

onBeforeUnmount(() => {
  observer?.disconnect();
  document.removeEventListener("visibilitychange", updateVisibility);
  setFrame("");
});
</script>

<template>
  <div ref="tile" class="tile-frame">
    <img v-if="inView && foreground && src" :src="src" alt="" draggable="false" :class="{ stale: !!error }" />
    <div v-if="inView && foreground && (!src || error)" class="overlay">
      <span v-if="paused">已暂停</span>
      <span v-else-if="loading">加载中…</span>
      <span v-else>{{ error || "无画面" }}</span>
    </div>
  </div>
</template>

<style scoped>
.tile-frame { position: relative; aspect-ratio: 16 / 9; background: #0b0c0e; overflow: hidden; }
img { width: 100%; height: 100%; object-fit: contain; display: block; }
img.stale { opacity: .35; filter: grayscale(1); }
.overlay { position: absolute; inset: 0; display: grid; place-items: center; color: #9aa3ad; font-size: 12px; text-align: center; padding: 8px; }
</style>
