<script setup lang="ts">
import { onMounted, ref } from "vue";
import { api } from "@/lib/api";
import { store, isCloudAll, confirmAction, run, loadDevices } from "@/lib/store";
import { desktopAction } from "@/lib/desktop";

const manual = ref<boolean>();
const busy = ref(false);
const emit = defineEmits<{ reset: [] }>();
onMounted(async () => {
  if (isCloudAll.value) return;
  const res = await run(() => api<{ manual: boolean }>("/api/settings/numbering"));
  manual.value = res?.manual;
});
async function toggle() {
  const next = !manual.value;
  const message = next
    ? "开启后，所有设备将重新登记，新接入的设备也要填写编号。登记前使用 9000–9999 的临时编号。请先升级全部客户端。"
    : "关闭后将恢复自动编号。已确认的编号会保留，未确认的设备优先恢复原号。";
  if (!(await confirmAction(message + " 切换会重连设备并清除上一轮分发的补传记录。", { title: next ? "开启手动编号" : "恢复自动编号" }))) return;
  busy.value = true;
  try {
    const res = await run(() => api<{ manual: boolean }>("/api/settings/numbering", { method: "PUT", json: { manual: next } }), "编号模式已更新");
    if (res) {
      manual.value = res.manual;
      emit("reset");
      store.fleet = [];
      await loadDevices();
    }
  } finally { busy.value = false; }
}
async function display(action: "show" | "hide") {
  busy.value = true;
  try { await desktopAction(action); } finally { busy.value = false; }
}
</script>

<template>
  <el-card shadow="never" body-style="padding: 12px 16px">
    <div class="row">
      <b>设备编号</b>
      <template v-if="!isCloudAll">
        <el-switch :model-value="manual" :disabled="busy || manual === undefined" active-text="手动登记" inactive-text="自动编号" @change="toggle" />
        <span v-if="manual" class="small muted">登记后自动放大显示，断线重连无需重填</span>
      </template>
      <span v-else class="small muted">选择具体机房可切换编号模式</span>
      <span class="spacer" />
      <el-button-group>
        <el-button :disabled="busy" @click="display('show')">全部展示编号</el-button>
        <el-button :disabled="busy" @click="display('hide')">全部隐藏编号</el-button>
      </el-button-group>
    </div>
  </el-card>
</template>
