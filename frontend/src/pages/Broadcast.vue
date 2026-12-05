<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import { ArrowDown, CopyDocument, Delete, FullScreen, MoreFilled, Operation, Plus, Setting, Upload, VideoPlay, View } from "@element-plus/icons-vue";
import BroadcastCanvas from "@/components/BroadcastCanvas.vue";
import BroadcastOutline from "@/components/BroadcastOutline.vue";
import { api } from "@/lib/api";
import { boxOf, editBox, type BroadcastBox } from "@/lib/broadcastGeometry";
import { store, isCloud, go, run, toast, confirmAction } from "@/lib/store";
import type { BroadcastConfig, BroadcastFont, BroadcastItem, BroadcastPage, Room } from "@/lib/types";

type ModeId = "before" | "contesting" | "after";
type PublishAction = "sync" | "start" | "stop" | "reset";
const MODES: { label: string; value: ModeId }[] = [
  { label: "赛前", value: "before" }, { label: "赛中", value: "contesting" }, { label: "赛后", value: "after" },
];
const ITEM_TYPES = [
  { key: "text", label: "文字" }, { key: "image", label: "图片" }, { key: "clock", label: "时钟" },
  { key: "countdown", label: "倒计时" }, { key: "scrolling_notice", label: "滚动通知" },
] as const;
const ITEM_LABELS = Object.fromEntries(ITEM_TYPES.map(({ key, label }) => [key, label]));
const BOX_FIELDS = [
  { key: "pos_x", label: "左侧 X" }, { key: "pos_y", label: "顶部 Y" },
  { key: "width", label: "宽度" }, { key: "height", label: "高度" },
] as const;

const mode = ref<ModeId>("before");
const pages = ref<BroadcastPage[]>([]);
const pageID = ref<number | null>(null);
const itemID = ref<number | null>(null);
const panel = ref<"page" | "layer">("page");
const outlineOpen = ref(false);
const settingsOpen = ref(false);
const expandedCanvas = ref(false);
const busy = ref(false);

const currentPage = computed(() => pages.value.find((p) => p.id === pageID.value) || null);
const currentItem = computed(() => currentPage.value?.items?.find((item) => item.id === itemID.value) || null);
const layers = computed(() => [...(currentPage.value?.items || [])].sort((a, b) => b.z_index - a.z_index || b.id - a.id));

function pageFields(page: BroadcastPage | null) {
  return {
    title: page?.title || "",
    durationSec: Math.max(1, Math.round((page?.duration_ms || 10000) / 1000)),
    bg_color: page?.bg_color || "#000000",
    transition: page?.transition || "fade",
  };
}

const pageForm = ref(pageFields(null));
const draft = ref<BroadcastItem | null>(null);
watch(currentPage, (page) => { pageForm.value = pageFields(page); }, { flush: "sync" });
watch(currentItem, (item) => { draft.value = item ? { ...item } : null; }, { flush: "sync" });

const pageDirty = computed(() => !!currentPage.value && JSON.stringify(pageForm.value) !== JSON.stringify(pageFields(currentPage.value)));
const itemDirty = computed(() => !!draft.value && JSON.stringify(draft.value) !== JSON.stringify(currentItem.value));

async function edit<T>(action: () => Promise<T>, success?: string) {
  if (busy.value) return;
  busy.value = true;
  try {
    return await run(action, success);
  } finally {
    busy.value = false;
  }
}

function pageList(stage = mode.value) {
  return api<{ pages: BroadcastPage[] }>("/api/broadcast/pages?mode=" + stage);
}

function showPage(id: number | null) {
  itemID.value = null;
  pageID.value = id;
  panel.value = "page";
  outlineOpen.value = false;
}

function showLayer(id: number | null) {
  itemID.value = id;
  panel.value = id === null ? "page" : "layer";
  outlineOpen.value = false;
}

function discardChanges() {
  return confirmAction("放弃未保存的修改并继续？", { confirmText: "放弃修改" });
}

async function selectPage(id: number) {
  if (busy.value) return;
  if (pageID.value === id) {
    panel.value = "page";
    outlineOpen.value = false;
    return;
  }
  if ((itemDirty.value || pageDirty.value) && !(await discardChanges())) return;
  showPage(id);
}

async function selectLayer(id: number | null) {
  if (busy.value) return;
  if (itemID.value !== id && itemDirty.value && !(await discardChanges())) return;
  showLayer(id);
}

async function switchMode(next: ModeId) {
  if (next === mode.value || busy.value) return;
  if ((itemDirty.value || pageDirty.value) && !(await discardChanges())) return;
  await edit(async () => {
    const data = await pageList(next);
    mode.value = next;
    pages.value = data.pages || [];
    showPage(pages.value[0]?.id ?? null);
  });
}

async function createPage() {
  if (busy.value || ((itemDirty.value || pageDirty.value) && !(await discardChanges()))) return;
  await edit(async () => {
    const created = await api<BroadcastPage>("/api/broadcast/pages", {
      json: { mode: mode.value, title: "页面 " + (pages.value.length + 1), sort_order: pages.value.length, duration_ms: 10000, bg_color: "#000000", transition: "fade" },
    });
    pages.value.push(created);
    showPage(created.id);
  }, "已新建页面");
}

async function movePage(index: number, delta: number) {
  const next = index + delta;
  if (next < 0 || next >= pages.value.length) return;
  const reordered = pages.value.slice();
  const [moved] = reordered.splice(index, 1);
  reordered.splice(next, 0, moved);
  await edit(async () => {
    await api("/api/broadcast/pages/reorder", {
      method: "PUT", json: reordered.map(({ id }, sort_order) => ({ id, sort_order })),
    });
    reordered.forEach((p, index) => { p.sort_order = index; });
    pages.value = reordered;
  });
}

async function savePage() {
  const page = currentPage.value;
  if (!page) return;
  const form = pageForm.value;
  await edit(async () => {
    const saved = await api<BroadcastPage>("/api/broadcast/pages/" + page.id, {
      method: "PUT",
      json: {
        ...page, title: form.title.trim() || "未命名", duration_ms: Math.max(1, form.durationSec) * 1000,
        bg_color: form.bg_color || "#000000", transition: form.transition,
      },
    });
    Object.assign(page, { title: saved.title, duration_ms: saved.duration_ms, bg_color: saved.bg_color, transition: saved.transition });
    pageForm.value = pageFields(page);
  }, "页面属性已保存");
}

async function duplicatePage() {
  const page = currentPage.value;
  if (!page || busy.value) return;
  if ((itemDirty.value || pageDirty.value) && !(await discardChanges())) return;
  await edit(async () => {
    const copied = await api<{ id: number }>("/api/broadcast/pages/" + page.id + "/duplicate", { method: "POST" });
    pages.value = (await pageList()).pages || [];
    showPage(copied.id);
  }, "已复制页面");
}

async function deletePage() {
  const page = currentPage.value;
  if (!page || busy.value || !(await confirmAction("删除这个页面及其所有图层？", { danger: true, confirmText: "删除" }))) return;
  await edit(async () => {
    await api("/api/broadcast/pages/" + page.id, { method: "DELETE" });
    const index = pages.value.findIndex((entry) => entry.id === page.id);
    pages.value.splice(index, 1);
    showPage(pages.value[index]?.id ?? pages.value[index - 1]?.id ?? null);
  }, "已删除页面");
}

function pickFile(accept: string) {
  return new Promise<FormData | null>((resolve) => {
    const input = document.createElement("input");
    input.type = "file";
    input.accept = accept;
    input.oncancel = () => resolve(null);
    input.onchange = () => {
      const file = input.files?.[0];
      if (!file) return resolve(null);
      const body = new FormData();
      body.append("file", file);
      resolve(body);
    };
    input.click();
  });
}

async function addItem(type: string) {
  const page = currentPage.value;
  if (!page || busy.value || (itemDirty.value && !(await discardChanges()))) return;
  const body = type === "image" ? await pickFile("image/*") : null;
  if (currentPage.value !== page || (type === "image" && !body)) return;

  await edit(async () => {
    let content = type === "text" ? "输入文字" : type === "scrolling_notice" ? "比赛通知内容" : "";
    if (body) content = (await api<{ url: string }>("/api/broadcast/images/upload", { method: "POST", body })).url;
    const created = await api<BroadcastItem>("/api/broadcast/items", {
      json: {
        page_id: page.id, item_type: type, content, pos_x: 15, pos_y: 15,
        width: type === "scrolling_notice" ? 70 : 36,
        height: type === "image" ? 36 : 16,
        font_size: "4", font_color: "#ffffff", font_weight: "600", text_align: "center",
        bg_color: "transparent", border_radius: "0", animation: "",
        z_index: Math.min(999, Math.max(9, ...(page.items || []).map((item) => item.z_index)) + 1),
        extra_json: "{}",
      },
    });
    (page.items ??= []).push(created);
    showLayer(created.id);
  }, "已添加图层");
}

async function replaceImage() {
  const item = draft.value;
  if (!item || busy.value) return;
  const body = await pickFile("image/*");
  if (!body || item !== draft.value) return;
  await edit(async () => {
    item.content = (await api<{ url: string }>("/api/broadcast/images/upload", { method: "POST", body })).url;
  }, "图片已上传");
}

async function saveItem() {
  const item = currentItem.value;
  const content = draft.value;
  if (!item || !content) return;
  await edit(async () => {
    const saved = await api<BroadcastItem>("/api/broadcast/items/" + item.id, { method: "PUT", json: content });
    Object.assign(item, saved);
    draft.value = { ...item };
  }, "元素已保存");
}

async function deleteItem() {
  const page = currentPage.value;
  const item = currentItem.value;
  if (!page || !item || busy.value || !(await confirmAction("删除当前选中的图层？", { danger: true, confirmText: "删除" }))) return;
  await edit(async () => {
    await api("/api/broadcast/items/" + item.id, { method: "DELETE" });
    page.items = page.items?.filter((entry) => entry.id !== item.id);
    showLayer(null);
  }, "已删除图层");
}

function parseOptions(value?: string): Record<string, unknown> {
  try {
    const options = JSON.parse(value || "{}");
    return options && typeof options === "object" && !Array.isArray(options) ? options : {};
  } catch {
    return {};
  }
}

const scrollSpeed = computed(() => {
  const speed = Number(parseOptions(draft.value?.extra_json).scroll_speed);
  return Number.isFinite(speed) && speed > 0 ? speed : 120;
});

function setScrollSpeed(speed?: number | null) {
  if (!draft.value || typeof speed !== "number" || !Number.isFinite(speed) || speed <= 0) return;
  const options = parseOptions(draft.value.extra_json);
  if (options.scroll_speed === speed) return;
  draft.value.extra_json = JSON.stringify({ ...options, scroll_speed: speed });
}

function updateGeometry(field: keyof BroadcastBox, event: Event) {
  if (!draft.value) return;
  const input = event.target as HTMLInputElement;
  if (Number.isFinite(input.valueAsNumber)) {
    Object.assign(draft.value, editBox(boxOf(draft.value), field, input.valueAsNumber));
  }
  input.value = String(draft.value[field]);
}

function centerItem(direction: "x" | "y") {
  const item = draft.value;
  if (!item) return;
  const field = direction === "x" ? "pos_x" : "pos_y";
  const extent = direction === "x" ? item.width : item.height;
  Object.assign(item, editBox(boxOf(item), field, (100 - extent) / 2));
}

function fitCanvas() {
  if (draft.value) Object.assign(draft.value, { pos_x: 0, pos_y: 0, width: 100, height: 100 });
}

async function persistPosition(id: number, box: BroadcastBox) {
  const item = currentPage.value?.items?.find((entry) => entry.id === id);
  const selected = draft.value?.id === id ? draft.value : null;
  if (!item || busy.value) return;
  const previous = boxOf(selected || item);
  if (Object.keys(box).every((key) => box[key as keyof BroadcastBox] === previous[key as keyof BroadcastBox])) return;
  if (selected) Object.assign(selected, box);
  const result = await edit(async () => {
    await api("/api/broadcast/items/" + id + "/position", { method: "PATCH", json: box });
    Object.assign(item, box);
    return true;
  });
  if (!result && selected && selected === draft.value) Object.assign(selected, previous);
}

const fonts = ref<BroadcastFont[]>([]);
const config = ref<BroadcastConfig | null>(null);
const countdownDate = ref<Date | null>(null);
const baseURL = ref("");

async function loadSettings() {
  const [fontList, next] = await Promise.all([
    api<BroadcastFont[]>("/api/broadcast/fonts").catch(() => []),
    api<BroadcastConfig>("/api/broadcast/config"),
  ]);
  fonts.value = fontList || [];
  config.value = next;
  countdownDate.value = next.countdown_target ? new Date(next.countdown_target) : null;
  baseURL.value = next.base_url || "";
}

onMounted(() => edit(async () => {
  await Promise.all([
    pageList().then((data) => {
      pages.value = data.pages || [];
      showPage(pages.value[0]?.id ?? null);
    }),
    loadSettings(),
  ]);
}));

async function uploadFont() {
  const body = await pickFile(".ttf,.woff,.woff2");
  if (!body) return;
  await edit(async () => {
    await api("/api/broadcast/fonts", { method: "POST", body });
    await loadSettings();
  }, "字体已上传");
}

async function removeFont(font: BroadcastFont) {
  if (!(await confirmAction("删除字体「" + font.name + "」？", { danger: true, confirmText: "删除" }))) return;
  await edit(async () => {
    await api("/api/broadcast/fonts/" + font.id, { method: "DELETE" });
    await loadSettings();
  }, "已删除字体");
}

async function saveGlobalConfig(patch: Record<string, unknown>, message = "配置已保存") {
  await edit(async () => {
    await api("/api/broadcast/config", { method: "PUT", json: patch });
    await loadSettings();
  }, message);
}

const targetScope = ref<"all" | "custom">(store.roomID ? "custom" : "all");
const pickedRooms = ref<string[]>(store.roomID ? [store.roomID] : []);
const pickedSet = computed(() => new Set(pickedRooms.value));
const validRooms = computed(() => store.rooms.filter((room) => pickedSet.value.has(room.id)));
const effectiveTargets = computed(() => store.rooms.length <= 1 || targetScope.value === "all" ? store.rooms : validRooms.value);
const onlineRooms = computed(() => store.rooms.filter((room) => room.online));
const scopeOptions = [
  { label: "全部机房", value: "all" }, { label: "指定机房", value: "custom" },
];
const targetLabel = computed(() => {
  if (!store.rooms.length) return "推送目标";
  if (store.rooms.length === 1) return store.rooms[0].name;
  if (targetScope.value === "all") return "全部机房 · " + store.rooms.length;
  return effectiveTargets.value.length ? "已选 " + effectiveTargets.value.length + " 个机房" : "选择机房";
});

function roomStatus(room: Room) {
  if (!room.online) return "离线";
  return (room.devices || []).filter((device) => device.connected).length + "/" + (room.devices || []).length;
}

function toggleTarget(id: string) {
  pickedRooms.value = pickedSet.value.has(id) ? pickedRooms.value.filter((entry) => entry !== id) : [...pickedRooms.value, id];
}

function modeName(value: string) {
  return MODES.find((entry) => entry.value === value)?.label || value;
}

async function localPush(start: boolean) {
  if (!start && !(await confirmAction("关闭本机房所有在线选手机上的广播全屏窗口？"))) return;
  await edit(async () => {
    if (start) {
      await api("/api/broadcast/config", { method: "PUT", json: { sync_reset: mode.value, pushed_state: mode.value } });
      const base = (baseURL.value.trim() || config.value?.base_url || "http://icpc-server.local:8080").replace(/\/$/, "");
      await api("/api/commands", { json: { target_type: "broadcast", command: "full-firefox kill; full-firefox '" + base + "/broadcast/" + mode.value + "'" } });
    } else {
      await api("/api/broadcast/config", { method: "PUT", json: { pushed_state: "" } });
      await api("/api/commands", { json: { target_type: "broadcast", command: "full-firefox kill" } });
    }
    await loadSettings();
  }, start ? "已向全部在线选手机推送广播" : "已关闭选手机广播");
}

async function publish(action: PublishAction) {
  if (busy.value) return;
  if (itemDirty.value || pageDirty.value) return toast("请先保存页面与图层的修改", "warning");
  if (!isCloud.value) {
    if (action === "reset") await saveGlobalConfig({ sync_reset: mode.value }, "轮播已复位");
    else await localPush(action === "start");
    return;
  }

  const targets = effectiveTargets.value;
  if (!targets.length) return toast(store.rooms.length ? "请先选择目标机房" : "当前暂无已接入机房", "warning");
  const phase = "「" + modeName(mode.value) + "」";
  const labels = {
    sync: "同步" + phase + "内容与素材", start: "同步素材并推送" + phase + "广播",
    stop: "关闭选手机广播", reset: "复位" + phase + "轮播顺序",
  };
  const names = targets.slice(0, 3).map((room) => room.name || room.id).join("、");
  const scope = targets.length > 3 ? names + " 等 " + targets.length + " 个机房" : names;
  if (!(await confirmAction("对「" + scope + "」执行" + labels[action] + "？", {
    danger: action === "stop", confirmText: action === "stop" ? "关闭广播" : "确定",
  }))) return;
  const success = action === "stop" ? "关闭广播指令发送成功" : action === "reset" ? "复位指令发送成功" : "发布推送指令成功";
  await edit(() => api("/api/cluster/broadcast", {
    json: { room_ids: targets.map((room) => room.id), action, mode: mode.value },
  }), success);
}

function menu(command: Exclude<PublishAction, "start"> | "settings") {
  if (command === "settings") settingsOpen.value = true;
  else void publish(command);
}

function openPreview() {
  window.open("/broadcast/" + mode.value, "_blank");
}
</script>

<template>
  <div class="page broadcast-page">
    <header class="studio-panel studio-top">
      <div class="studio-heading">
        <h1>广播</h1>
        <el-segmented :model-value="mode" :options="MODES" :disabled="busy" @change="(v: string) => switchMode(v as ModeId)" />
        <span v-if="config?.pushed_state" class="live-state small">
          <span class="dot on" /> {{ modeName(config.pushed_state) }}推送中
        </span>
      </div>
      <div class="studio-actions">
        <el-popover v-if="isCloud" trigger="click" placement="bottom-end" width="min(340px, 85vw)">
          <template #reference>
            <el-button :icon="ArrowDown" :disabled="busy" class="target-button">
              <span class="ellipsis">{{ targetLabel }}</span>
            </el-button>
          </template>
          <div class="target-picker">
            <strong>推送目标</strong>
            <template v-if="store.rooms.length">
              <el-segmented v-if="store.rooms.length > 1" v-model="targetScope" :options="scopeOptions" size="small" />
              <div v-if="store.rooms.length > 1 && targetScope === 'custom'" class="row">
                <el-button size="small" link type="primary" @click="pickedRooms = onlineRooms.map((room) => room.id)">选在线</el-button>
                <el-button size="small" link @click="pickedRooms = []">清空</el-button>
              </div>
              <div class="target-list">
                <div v-for="room in store.rooms" :key="room.id" class="target-row">
                  <el-checkbox
                    v-if="store.rooms.length > 1 && targetScope === 'custom'"
                    :model-value="pickedSet.has(room.id)"
                    class="grow"
                    @change="toggleTarget(room.id)"
                  >{{ room.name }}</el-checkbox>
                  <span v-else class="grow ellipsis">{{ room.name }}</span>
                  <span class="small muted">{{ roomStatus(room) }}</span>
                </div>
              </div>
              <span class="small muted">{{ onlineRooms.length }} / {{ store.rooms.length }} 个机房在线</span>
            </template>
            <el-button v-else link type="primary" @click="go('rooms')">前往机房总览</el-button>
          </div>
        </el-popover>
        <el-button :icon="View" :disabled="!currentPage" aria-label="预览广播" @click="openPreview"><span class="action-label">预览</span></el-button>
        <el-button type="primary" :icon="VideoPlay" :disabled="busy || !currentPage" @click="publish('start')">发布推送</el-button>
        <el-dropdown trigger="click" @command="menu">
          <el-button :icon="MoreFilled" aria-label="更多广播操作" :disabled="busy" />
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item v-if="isCloud" command="sync" :disabled="!currentPage">仅同步素材</el-dropdown-item>
              <el-dropdown-item command="reset" :disabled="!currentPage">复位轮播</el-dropdown-item>
              <el-dropdown-item command="stop">关闭广播</el-dropdown-item>
              <el-dropdown-item command="settings" :icon="Setting" divided>全局设置</el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
      </div>
    </header>

    <div class="studio" :class="{ 'is-expanded': expandedCanvas }">
      <aside class="studio-panel desktop-outline" aria-label="页面与图层">
        <BroadcastOutline
          :pages="pages" :layers="layers" :page-id="pageID" :item-id="itemID" :labels="ITEM_LABELS" :disabled="busy"
          @create="createPage" @select-page="selectPage" @select-layer="selectLayer" @move="movePage"
        />
      </aside>

      <section class="studio-panel canvas-panel" aria-label="画布工作区">
        <header class="canvas-bar">
          <div class="canvas-controls">
            <el-button size="small" class="outline-trigger" :icon="Operation" @click="outlineOpen = true">页面与图层</el-button>
            <el-dropdown trigger="click" @command="addItem">
              <el-button size="small" :icon="Plus" :disabled="!currentPage || busy">添加图层</el-button>
              <template #dropdown>
                <el-dropdown-menu>
                  <el-dropdown-item v-for="type in ITEM_TYPES" :key="type.key" :command="type.key">{{ type.label }}</el-dropdown-item>
                </el-dropdown-menu>
              </template>
            </el-dropdown>
          </div>
          <el-button size="small" text :icon="FullScreen" @click="expandedCanvas = !expandedCanvas">
            {{ expandedCanvas ? "恢复工作区" : "放大画布" }}
          </el-button>
        </header>
        <BroadcastCanvas
          v-if="currentPage" :items="currentPage.items || []" :draft="draft" :background="pageForm.bg_color || '#000'"
          :has-item-changes="itemDirty" :disabled="busy" :labels="ITEM_LABELS"
          @select="selectLayer" @position="persistPosition"
        />
        <div v-else class="canvas-empty">
          <el-empty description="本阶段还没有页面" :image-size="60">
            <el-button type="primary" :icon="Plus" :disabled="busy" @click="createPage">新建页面</el-button>
          </el-empty>
        </div>
        <footer class="canvas-footer">
          <span class="ellipsis">{{ currentPage?.title || "画布" }}</span>
          <span v-if="currentPage" class="canvas-help">16:9 <span v-if="draft">· 方向键微调，Shift 加速</span></span>
        </footer>
      </section>

      <aside class="studio-panel inspector" aria-label="属性编辑器">
        <header class="inspector-tabs">
          <button type="button" :aria-pressed="panel === 'page'" @click="panel = 'page'">
            页面属性 <span v-if="pageDirty" class="unsaved" aria-label="未保存" />
          </button>
          <button type="button" :aria-pressed="panel === 'layer'" :disabled="!draft" @click="panel = 'layer'">
            图层属性 <span v-if="itemDirty" class="unsaved" aria-label="未保存" />
          </button>
        </header>
        <template v-if="panel === 'layer' && draft">
          <div class="inspector-body">
            <el-form label-position="top" size="small" :disabled="busy" @submit.prevent="saveItem">
              <div class="inspector-section">
                <div class="section-title">{{ ITEM_LABELS[draft.item_type] || "图层" }}</div>
                <el-form-item v-if="draft.item_type === 'image'" label="素材">
                  <el-button :icon="Upload" @click="replaceImage">更换图片</el-button>
                </el-form-item>
                <el-form-item v-else-if="draft.item_type !== 'clock' && draft.item_type !== 'countdown'" label="内容">
                  <el-input v-model="draft.content" type="textarea" :autosize="{ minRows: 2, maxRows: 5 }" />
                </el-form-item>
                <el-form-item v-if="draft.item_type === 'scrolling_notice'" label="滚动速度">
                  <div class="row nowrap property-width">
                    <el-input-number :model-value="scrollSpeed" :min="1" :step="5" @update:model-value="setScrollSpeed" />
                    <span class="muted small">像素/秒</span>
                  </div>
                </el-form-item>
              </div>

              <div class="inspector-section">
                <div class="section-title section-with-unit">位置与尺寸 <span>%</span></div>
                <div class="geometry-fields">
                  <label v-for="field in BOX_FIELDS" :key="field.key">
                    <span>{{ field.label }}</span>
                    <input
                      type="number" step="any" :value="draft[field.key]" :disabled="busy"
                      @blur="updateGeometry(field.key, $event)" @keydown.enter.prevent="($event.target as HTMLInputElement).blur()"
                    />
                  </label>
                </div>
                <div class="align-actions">
                  <el-button size="small" @click="centerItem('x')">水平居中</el-button>
                  <el-button size="small" @click="centerItem('y')">垂直居中</el-button>
                  <el-button v-if="draft.item_type === 'image'" size="small" @click="fitCanvas">铺满画布</el-button>
                </div>
              </div>

              <div class="inspector-section">
                <div class="section-title">样式</div>
                <div v-if="draft.item_type !== 'image'" class="two-fields">
                  <el-form-item label="字号"><el-input v-model="draft.font_size" placeholder="4" /></el-form-item>
                  <el-form-item label="字重">
                    <el-select v-model="draft.font_weight">
                      <el-option value="400" label="常规" />
                      <el-option value="600" label="半粗" />
                      <el-option value="700" label="粗体" />
                    </el-select>
                  </el-form-item>
                </div>
                <el-form-item v-if="draft.item_type !== 'image'" label="文字颜色">
                  <div class="row nowrap property-width">
                    <el-color-picker v-model="draft.font_color" />
                    <el-input v-model="draft.font_color" class="mono" />
                  </div>
                </el-form-item>
                <el-form-item label="背景色">
                  <div class="row nowrap property-width">
                    <el-color-picker :model-value="draft.bg_color === 'transparent' ? '' : draft.bg_color" show-alpha @change="draft.bg_color = $event || 'transparent'" />
                    <el-button size="small" @click="draft.bg_color = 'transparent'">设为透明</el-button>
                  </div>
                </el-form-item>
                <div class="two-fields">
                  <el-form-item v-if="draft.item_type !== 'image' && draft.item_type !== 'scrolling_notice'" label="对齐">
                    <el-select v-model="draft.text_align">
                      <el-option value="left" label="居左" />
                      <el-option value="center" label="居中" />
                      <el-option value="right" label="居右" />
                    </el-select>
                  </el-form-item>
                  <el-form-item label="层级">
                    <el-input-number v-model="draft.z_index" :min="0" :max="999" :controls="false" />
                  </el-form-item>
                </div>
              </div>
            </el-form>
          </div>
          <footer class="inspector-footer">
            <el-button type="danger" text :icon="Delete" aria-label="删除图层" :disabled="busy" @click="deleteItem" />
            <el-button class="grow" type="primary" :disabled="!itemDirty || busy" @click="saveItem">保存图层</el-button>
          </footer>
        </template>

        <template v-else-if="currentPage">
          <div class="inspector-body">
            <el-form label-position="top" size="small" :disabled="busy" @submit.prevent="savePage">
              <div class="inspector-section">
                <el-form-item label="页面标题"><el-input v-model="pageForm.title" /></el-form-item>
                <el-form-item label="停留时间（秒）"><el-input-number v-model="pageForm.durationSec" :min="1" :max="3600" /></el-form-item>
                <el-form-item label="背景颜色">
                  <div class="row nowrap property-width">
                    <el-color-picker v-model="pageForm.bg_color" />
                    <el-input v-model="pageForm.bg_color" class="mono" />
                  </div>
                </el-form-item>
                <el-form-item label="切换动画">
                  <el-select v-model="pageForm.transition">
                    <el-option value="fade" label="淡入淡出" />
                    <el-option value="slide" label="滑动" />
                    <el-option value="none" label="无动画" />
                  </el-select>
                </el-form-item>
              </div>
            </el-form>
          </div>
          <footer class="inspector-footer">
            <el-tooltip content="复制页面">
              <el-button text :icon="CopyDocument" aria-label="复制页面" :disabled="busy" @click="duplicatePage" />
            </el-tooltip>
            <el-tooltip content="删除页面">
              <el-button type="danger" text :icon="Delete" aria-label="删除页面" :disabled="busy" @click="deletePage" />
            </el-tooltip>
            <el-button class="grow" type="primary" :disabled="!pageDirty || busy" @click="savePage">保存页面</el-button>
          </footer>
        </template>
        <p v-else class="inspector-empty">新建页面后可编辑属性</p>
      </aside>
    </div>

    <el-drawer v-model="outlineOpen" title="页面与图层" direction="ltr" size="min(320px, 88vw)" append-to-body destroy-on-close class="broadcast-outline-drawer">
      <BroadcastOutline
        :pages="pages" :layers="layers" :page-id="pageID" :item-id="itemID" :labels="ITEM_LABELS" :disabled="busy"
        @create="createPage" @select-page="selectPage" @select-layer="selectLayer" @move="movePage"
      />
    </el-drawer>

    <el-dialog v-model="settingsOpen" title="广播全局设置" width="min(440px, 92vw)" append-to-body>
      <el-form label-position="top" size="small" :disabled="busy">
        <el-form-item label="倒计时目标">
          <el-date-picker
            v-model="countdownDate" type="datetime" placeholder="选择时间" class="property-width"
            @change="(date: Date | null) => saveGlobalConfig({ countdown_target: date ? date.toISOString() : '' }, '倒计时已更新')"
          />
        </el-form-item>
        <el-form-item v-if="!isCloud" label="推送地址">
          <div class="row nowrap property-width">
            <el-input v-model="baseURL" placeholder="http://192.168.1.10:8080" />
            <el-button @click="saveGlobalConfig({ base_url: baseURL.trim() })">保存</el-button>
          </div>
        </el-form-item>
        <el-form-item label="字体">
          <el-select :model-value="config?.active_font || ''" @change="(font: string) => saveGlobalConfig({ active_font: font }, '字体已切换')">
            <el-option value="" label="系统默认" />
            <el-option v-for="font in fonts" :key="font.id" :value="font.filename" :label="font.name" />
          </el-select>
        </el-form-item>
        <el-button :icon="Upload" @click="uploadFont">上传字体</el-button>
        <div v-for="font in fonts" :key="font.id" class="row font-row">
          <span class="grow ellipsis">{{ font.name }}</span>
          <el-button link type="danger" size="small" @click="removeFont(font)">删除</el-button>
        </div>
      </el-form>
    </el-dialog>
  </div>
</template>

<style scoped>
.broadcast-page { max-width: none; gap: 12px; container: broadcast / inline-size; }
.studio-panel { background: var(--el-bg-color); border: 1px solid var(--app-border); border-radius: 9px; min-width: 0; min-height: 0; }
.studio-top { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 12px; padding: 10px 12px; }
.studio-heading, .studio-actions, .canvas-controls { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; min-width: 0; }
.studio-heading h1 { margin: 0 4px 0 0; font-size: 19px; line-height: 1.3; font-weight: 650; }
.studio-actions :deep(.el-button + .el-button) { margin-left: 0; }
.live-state { display: inline-flex; gap: 8px; align-items: center; color: var(--el-text-color-secondary); margin-left: 4px; }
.target-button { max-width: 166px; }
.target-button :deep(span) { min-width: 0; }
.target-picker { display: grid; gap: 9px; }
.target-list { max-height: 255px; overflow: auto; }
.target-row { display: flex; align-items: center; gap: 8px; min-height: 34px; border-bottom: 1px solid var(--app-border); }
.target-row :deep(.el-checkbox__label) { overflow: hidden; text-overflow: ellipsis; }
.studio { display: grid; grid-template-columns: minmax(150px, 172px) minmax(0, 1fr) minmax(220px, 250px); gap: 10px; height: clamp(450px, calc(100dvh - 166px), 900px); }
.desktop-outline, .canvas-panel, .inspector { overflow: hidden; }
.canvas-panel, .inspector { display: grid; grid-template-rows: auto minmax(0, 1fr) auto; }
.canvas-bar, .canvas-footer { display: flex; justify-content: space-between; align-items: center; gap: 6px; min-width: 0; padding: 8px 10px; }
.canvas-bar { border-bottom: 1px solid var(--app-border); flex-wrap: wrap; }
.canvas-footer { border-top: 1px solid var(--app-border); color: var(--el-text-color-secondary); font-size: 12px; min-height: 33px; }
.canvas-help { flex: none; font-size: 11px; }
.canvas-empty { display: grid; place-items: center; background: var(--el-fill-color); }
.outline-trigger { display: none; }
.inspector-tabs { display: flex; gap: 4px; border-bottom: 1px solid var(--app-border); padding: 7px; }
.inspector-tabs button { flex: 1; background: transparent; padding: 7px 5px; border: 0; border-radius: 5px; font: inherit; font-size: 12px; color: var(--el-text-color-secondary); cursor: pointer; }
.inspector-tabs button[aria-pressed="true"] { font-weight: 650; color: var(--el-color-primary); background: var(--el-color-primary-light-9); }
.inspector-tabs button:disabled { opacity: .46; cursor: default; }
.inspector-tabs button:focus-visible { outline: 2px solid var(--el-color-primary); outline-offset: -2px; }
.unsaved { display: inline-block; vertical-align: middle; margin-left: 2px; width: 5px; height: 5px; border-radius: 50%; background: var(--el-color-warning); }
.inspector-body { overflow: auto; min-height: 0; }
.inspector-section { padding: 11px 11px 4px; }
.inspector-section + .inspector-section { border-top: 1px solid var(--app-border); }
.section-title { font-size: 12px; font-weight: 650; margin-bottom: 8px; }
.section-with-unit { display: flex; justify-content: space-between; }
.section-with-unit span { color: var(--el-text-color-secondary); font-weight: 400; }
.inspector :deep(.el-form-item) { margin-bottom: 10px; }
.inspector :deep(.el-form-item__label) { margin-bottom: 4px; }
.inspector :deep(.el-input-number), .property-width { width: 100%; }
.geometry-fields, .two-fields { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; }
.geometry-fields label { display: flex; flex-direction: column; gap: 4px; color: var(--el-text-color-secondary); font-size: 12px; }
.geometry-fields input { min-width: 0; height: 24px; padding: 0 6px; border: 1px solid var(--el-border-color); border-radius: 4px; color: var(--el-text-color-regular); background: var(--el-fill-color-blank); }
.geometry-fields input:focus { outline: 1px solid var(--el-color-primary); border-color: var(--el-color-primary); }
.align-actions { display: flex; gap: 5px; flex-wrap: wrap; margin: 8px 0 6px; }
.align-actions :deep(.el-button), .inspector-footer :deep(.el-button) { margin: 0; }
.align-actions :deep(.el-button) { padding-inline: 5px; }
.inspector-footer { display: flex; gap: 6px; border-top: 1px solid var(--app-border); padding: 8px; }
.inspector-empty { margin: 15px; color: var(--el-text-color-secondary); font-size: 12px; }
.font-row { margin-top: 5px; }
.studio.is-expanded { grid-template-columns: minmax(0, 1fr); }
.is-expanded .desktop-outline, .is-expanded .inspector { display: none; }
.is-expanded .outline-trigger { display: inline-flex; }
:global(.broadcast-outline-drawer .el-drawer__header) { margin-bottom: 6px; }
:global(.broadcast-outline-drawer .el-drawer__body) { padding: 0; min-height: 0; }

@container broadcast (max-width: 820px) {
  .studio { grid-template-columns: minmax(0, 1fr) minmax(205px, 228px); }
  .desktop-outline { display: none; }
  .outline-trigger { display: inline-flex; }
}

@container broadcast (max-width: 560px) {
  .studio { grid-template-columns: minmax(0, 1fr); height: auto; }
  .canvas-panel { min-height: 300px; height: 53vh; max-height: 500px; }
  .inspector { min-height: 260px; max-height: 580px; }
  .studio-top { gap: 8px; }
  .studio-actions { gap: 6px; }
  .studio-actions :deep(.el-button) { padding-inline: 8px; }
  .target-button { max-width: 128px; }
}

@container broadcast (max-width: 350px) {
  .action-label { display: none; }
  .canvas-help span { display: none; }
}
</style>
