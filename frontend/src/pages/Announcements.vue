<script setup lang="ts">
import { computed, ref } from "vue";
import { Bell } from "@element-plus/icons-vue";
import { store, isCloudAll, fleetDevices, onlineDevices, confirmAction, takePendingTargets } from "@/lib/store";
import { desktopAction } from "@/lib/desktop";
import TargetPicker from "@/components/TargetPicker.vue";
import FleetTable from "@/components/FleetTable.vue";

const picked = ref<number[]>(takePendingTargets());
const mode = ref<"online" | "picked">(picked.value.length || isCloudAll.value ? "picked" : "online");
const text = ref("");
const sending = ref(false);
const result = ref<{ total: number; errors: string[] }>();
const targets = computed(() => {
  if (!isCloudAll.value) return (mode.value === "online" ? onlineDevices.value.map(d => d.assigned_id) : picked.value)
    .map(id => ({ room: "", id }));
  const selected = new Set(store.fleet);
  const online = new Set(store.rooms.filter(r => r.online).map(r => r.id));
  return fleetDevices.value.filter(d => mode.value === "online" ? online.has(d.room_id) && d.connected : selected.has(d.key))
    .map(d => ({ room: d.room_id, id: d.assigned_id }));
});
async function send() {
  const recipients = targets.value;
  const content = text.value.trim();
  if (!content || !recipients.length || sending.value) return;
  if (!(await confirmAction(`向 ${recipients.length} 台选手机发送桌面通知？\n${content.slice(0, 120)}`, { confirmText: "发送通知" }))) return;
  sending.value = true;
  try { result.value = await desktopAction("notice", recipients, content); }
  finally { sending.value = false; }
}
</script>

<template>
  <div class="page">
    <div class="page-head"><h1>广播通知</h1></div>
    <el-radio-group v-if="isCloudAll" v-model="mode">
      <el-radio-button value="picked">指定设备</el-radio-button>
      <el-radio-button value="online">全部机房在线设备</el-radio-button>
    </el-radio-group>
    <FleetTable v-if="isCloudAll && mode === 'picked'" height="310px" />
    <div :class="isCloudAll ? 'stack' : 'workspace'">
      <el-card v-if="!isCloudAll" shadow="never">
        <template #header><div class="card-title">接收设备</div></template>
        <TargetPicker v-model:mode="mode" v-model:selected="picked" :devices="store.devices" height="calc(100vh - 380px)" />
      </el-card>
      <div class="stack">
        <el-card shadow="never">
          <template #header><div class="card-title"><el-icon><Bell /></el-icon>桌面通知</div></template>
          <div class="stack">
            <el-input v-model="text" type="textarea" :rows="7" maxlength="1000" show-word-limit placeholder="输入通知内容，可换行" aria-label="通知内容" />
            <div class="row">
              <span class="muted small">以置顶弹窗显示。离线设备不补发，不影响现有广播。</span>
              <span class="spacer" />
              <el-button type="primary" :disabled="!text.trim() || !targets.length" :loading="sending" @click="send">发送通知 · {{ targets.length }} 台</el-button>
            </div>
          </div>
        </el-card>
        <el-alert v-if="result" :type="result.errors.length ? 'warning' : 'success'" :title="'已下发 ' + result.total + ' 台'" :description="result.errors.join('；') || '下发数量不代表已读人数。'" @close="result = undefined" />
      </div>
    </div>
  </div>
</template>
