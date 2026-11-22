<script setup lang="ts">
import { computed, onMounted, ref, watch } from "vue";
import { Search, Monitor, InfoFilled, VideoPause, VideoPlay, Refresh } from "@element-plus/icons-vue";
import { api } from "@/lib/api";
import { store, isCloudAll, run, onlineDevices } from "@/lib/store";
import { checkinLabel, matchDevice, parseIP } from "@/lib/utils";
import { framePool } from "@/lib/framePool";
import ScreenTile from "@/components/ScreenTile.vue";

const enabled = ref<boolean | null>(null);
const query = ref("");
const checkinFilter = ref<"" | "1" | "0">("");
const manualPause = ref(false);
const refreshKey = ref(0);
const size = ref(Number(localStorage.getItem("icpc-screen-size")) || 260);
const interval = ref(Number(localStorage.getItem("icpc-screen-interval")) || 2000);

watch(size, (v) => localStorage.setItem("icpc-screen-size", String(v)));
watch(interval, (v) => localStorage.setItem("icpc-screen-interval", String(v)));

// Cap concurrent frame fetches well below the browser's 6-connection/origin HTTP/1.1 limit
// so dozens or hundreds of machines never block API calls or hang the page.
framePool.setLimit(store.roomID ? 3 : 4);

const shown = computed(() =>
  onlineDevices.value.filter((d) => {
    if (checkinFilter.value === "1" && d.checkin_status !== 1) return false;
    if (checkinFilter.value === "0" && d.checkin_status === 1) return false;
    return matchDevice(d, query.value);
  }),
);
const paused = computed(() => manualPause.value || store.screenID != null || store.terminalID != null || enabled.value === false);

async function loadState() {
  if (isCloudAll.value) return;
  const res = await api<{ enabled: boolean }>("/api/settings/screen").catch(() => null);
  enabled.value = res ? !!res.enabled : null;
}

onMounted(loadState);

async function toggle(next: boolean) {
  const res = await run(() => api<{ enabled: boolean }>("/api/settings/screen", { method: "PUT", json: { enabled: next } }), next ? "已开启屏幕采集" : "已关闭屏幕采集");
  if (res !== undefined) {
    enabled.value = next;
    if (next) refreshKey.value++;
  }
}
</script>

<template>
  <div class="page">
    <el-empty v-if="isCloudAll" description="请先选择机房" />
    <template v-else>
      <div class="page-head">
        <h1>屏幕墙</h1>
        <div class="actions">
          <el-switch
            :model-value="!!enabled"
            :loading="enabled === null"
            aria-label="屏幕采集开关"
            style="--el-switch-off-color: #909399"
            inline-prompt
            active-text="采集中"
            inactive-text="已关闭"
            @change="(v: string | number | boolean) => toggle(!!v)"
          />
        </div>
      </div>

      <el-card shadow="never" body-style="padding: 12px 16px">
        <div class="row toolbar">
          <el-input v-model="query" :prefix-icon="Search" aria-label="搜索设备" placeholder="搜索编号 / 姓名 / IP" clearable class="search" />
          <el-radio-group v-model="checkinFilter" aria-label="签到筛选">
            <el-radio-button value="">在线 {{ onlineDevices.length }}</el-radio-button>
            <el-radio-button value="1">已签到</el-radio-button>
            <el-radio-button value="0">未签到</el-radio-button>
          </el-radio-group>
          <span class="spacer" />
          <div class="row nowrap controls">
            <el-button :icon="manualPause ? VideoPlay : VideoPause" @click="manualPause = !manualPause">{{ manualPause ? "继续" : "暂停" }}</el-button>
            <el-button :icon="Refresh" :disabled="!enabled" @click="refreshKey++">刷新</el-button>
            <el-select v-model="interval" aria-label="刷新间隔" style="width: 88px">
              <el-option :value="1000" label="每 1 秒" />
              <el-option :value="2000" label="每 2 秒" />
              <el-option :value="5000" label="每 5 秒" />
              <el-option :value="10000" label="每 10 秒" />
            </el-select>
            <el-slider v-model="size" aria-label="画面尺寸" :min="180" :max="520" :step="20" style="width: 84px" :show-tooltip="false" />
          </div>
        </div>
      </el-card>

      <el-empty v-if="enabled === false" description="屏幕采集已关闭">
        <el-button type="primary" @click="toggle(true)">开启屏幕采集</el-button>
      </el-empty>
      <div v-else-if="shown.length" :key="refreshKey" class="wall" :style="{ gridTemplateColumns: `repeat(auto-fill, minmax(${size}px, 1fr))` }">
        <div v-for="d in shown" :key="d.assigned_id" class="tile" @click="store.screenID = d.assigned_id">
          <ScreenTile :id="d.assigned_id" :room="store.roomID" :interval="interval" :paused="paused" />
          <div class="caption">
            <b class="mono">#{{ d.assigned_id }}</b>
            <div class="grow ellipsis">
              <span>{{ d.student_name || d.hostname }}</span>
              <span class="muted small"> {{ d.student_num || parseIP(d.local_ip) || checkinLabel(d.checkin_status) }}</span>
            </div>
            <el-tooltip content="设备详情">
              <el-button size="small" text circle :icon="InfoFilled" aria-label="设备详情" @click.stop="store.detailID = d.assigned_id" />
            </el-tooltip>
            <el-tooltip content="远程终端">
              <el-button size="small" text circle :icon="Monitor" aria-label="远程终端" @click.stop="store.terminalID = d.assigned_id" />
            </el-tooltip>
          </div>
        </div>
      </div>
      <el-empty v-else :description="onlineDevices.length ? '没有匹配的在线设备' : '没有在线设备'" />
    </template>
  </div>
</template>

<style scoped>
.toolbar { gap: 8px; }
.search { flex: 1; min-width: 130px; max-width: 210px; }
.controls { flex-shrink: 0; }
.wall { display: grid; gap: 12px; }
.tile { background: var(--el-bg-color); border: 1px solid var(--app-border); border-radius: 10px; overflow: hidden; cursor: pointer; transition: box-shadow .15s, border-color .15s; }
.tile:hover { border-color: var(--el-color-primary-light-5); box-shadow: var(--el-box-shadow-light); }
.caption { display: flex; align-items: center; gap: 4px; padding: 6px 8px 6px 10px; font-size: 13px; }
.caption .el-button + .el-button { margin-left: 0; }
</style>
