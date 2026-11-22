<script setup lang="ts">
import { onMounted, ref } from "vue";
import { Plus, Delete, Lock, Unlock } from "@element-plus/icons-vue";
import { api } from "@/lib/api";
import { store, isCloudAll, run, toast, confirmAction, takePendingTargets, queueFleet, onlineDevices, toastError } from "@/lib/store";
import type { NetRule } from "@/lib/types";
import TargetPicker from "@/components/TargetPicker.vue";
import FleetTable from "@/components/FleetTable.vue";
import JobsTable from "@/components/JobsTable.vue";

const TYPES = [
  { value: "DOMAIN-SUFFIX", label: "域名后缀" },
  { value: "DOMAIN-KEYWORD", label: "包含关键字" },
  { value: "DOMAIN", label: "完整域名" },
];

const rules = ref<NetRule[]>([]);
const saved = ref("");
const mode = ref<"online" | "picked">("online");
const picked = ref<number[]>([]);
const bulk = ref("");
const showBulk = ref(false);
const jobs = ref<{ load: () => void } | null>(null);

function snapshot(list: NetRule[]) {
  return JSON.stringify(list.map((r) => ({ type: r.type, value: r.value.trim() })).filter((r) => r.value));
}

async function load() {
  rules.value = (await api<NetRule[]>("/api/network/rules").catch((err) => (toastError(err), []))) || [];
  saved.value = snapshot(rules.value);
}

async function save(silent = false) {
  const clean = rules.value.map((r) => ({ type: r.type, value: r.value.trim() })).filter((r) => r.value);
  const result = await run(() => api<NetRule[]>("/api/network/rules", { method: "PUT", json: clean }), silent ? undefined : "规则已保存");
  if (result) {
    rules.value = result;
    saved.value = snapshot(result);
  }
  return result !== undefined;
}

function addBulk() {
  const lines = bulk.value.split(/[\n,，\s]+/).map((s) => s.trim().replace(/^https?:\/\//, "").replace(/\/.*$/, "")).filter(Boolean);
  const existing = new Set(rules.value.map((r) => r.value));
  lines.forEach((value) => !existing.has(value) && rules.value.push({ type: "DOMAIN-SUFFIX", value }));
  bulk.value = "";
  showBulk.value = false;
}

async function act(kind: "apply" | "remove") {
  if (kind === "apply" && snapshot(rules.value) !== saved.value && !(await save(true))) return;
  if (kind === "apply" && !rules.value.length && !(await confirmAction("当前没有任何规则，应用后选手机几乎无法访问任何网站。确定继续？", { danger: true }))) return;
  if (isCloudAll.value) {
    if (!store.fleet.length) return toast("请先勾选设备", "warning");
    if (!(await confirmAction(kind === "apply" ? `把白名单应用到 ${store.fleet.length} 台设备？` : `解除 ${store.fleet.length} 台设备的网络限制？`))) return;
    await run(() => queueFleet(store.fleet, kind === "apply" ? "network_apply" : "network_remove", kind === "apply" ? { rules: rules.value } : {}), "已加入队列");
    return jobs.value?.load();
  }
  const ids = mode.value === "online" ? onlineDevices.value.map((d) => d.assigned_id) : picked.value;
  if (!ids.length) return toast(mode.value === "online" ? "当前没有在线设备" : "请先勾选设备", "warning");
  const target = mode.value === "online" ? `全部在线设备（${ids.length} 台）` : `${ids.length} 台设备`;
  if (!(await confirmAction(kind === "apply" ? `对 ${target} 启用网络白名单？` : `解除 ${target} 的网络限制？`, { danger: kind === "apply" }))) return;
  const body = mode.value === "online" ? { target_type: "broadcast" } : { target_type: "list", target_ids: ids };
  await run(() => api(`/api/network/${kind}`, { json: body }), kind === "apply" ? `已对 ${target} 应用白名单` : `已解除 ${target} 的限制`);
}

onMounted(() => {
  const ids = takePendingTargets();
  if (ids.length) {
    mode.value = "picked";
    picked.value = ids;
  }
  load();
});
</script>

<template>
  <div class="page">
    <div class="page-head">
      <h1>网络管控</h1>
      <div class="actions">
        <el-button type="danger" plain :icon="Lock" @click="act('apply')">应用白名单</el-button>
        <el-button :icon="Unlock" @click="act('remove')">解除限制</el-button>
      </div>
    </div>
    <FleetTable v-if="isCloudAll" height="300px" />
    <div :class="isCloudAll ? 'stack' : 'workspace'">
      <el-card v-if="!isCloudAll" shadow="never" class="sticky">
        <template #header><div class="card-title">目标</div></template>
        <TargetPicker v-model:mode="mode" v-model:selected="picked" :devices="store.devices" height="calc(100vh - 380px)" />
      </el-card>
      <div class="stack">
        <el-card shadow="never">
          <template #header>
            <div class="card-title">放行规则 ({{ rules.length }})
              <el-tag v-if="snapshot(rules) !== saved" size="small" type="warning">未保存</el-tag>
              <div class="actions">
                <el-button size="small" @click="showBulk = !showBulk">批量添加</el-button>
                <el-button size="small" type="primary" :disabled="snapshot(rules) === saved" @click="save()">保存</el-button>
              </div>
            </div>
          </template>
          <div v-if="showBulk" class="bulk">
            <el-input v-model="bulk" type="textarea" :rows="4" aria-label="批量域名" placeholder="acm.example.com&#10;docs.oracle.com" />
            <el-button type="primary" size="small" :disabled="!bulk.trim()" @click="addBulk">添加</el-button>
          </div>
          <div v-for="(rule, index) in rules" :key="index" class="rule">
            <el-select v-model="rule.type" aria-label="匹配类型" class="rule-type">
              <el-option v-for="t in TYPES" :key="t.value" :label="t.label" :value="t.value" />
            </el-select>
            <el-input v-model="rule.value" class="mono" aria-label="域名规则" placeholder="acm.example.com" />
            <el-button :icon="Delete" circle text type="danger" aria-label="删除规则" @click="rules.splice(index, 1)" />
          </div>
          <el-empty v-if="!rules.length" description="暂无规则" :image-size="60" />
          <el-button :icon="Plus" class="add" @click="rules.push({ type: 'DOMAIN-SUFFIX', value: '' })">添加规则</el-button>
        </el-card>
        <JobsTable v-if="isCloudAll" ref="jobs" />
      </div>
    </div>
  </div>
</template>

<style scoped>
.rule { display: flex; gap: 8px; margin-bottom: 8px; align-items: center; }
.rule-type { width: 124px; flex: none; }
.bulk { display: flex; flex-direction: column; gap: 8px; align-items: flex-start; margin-bottom: 12px; }
.add { width: 100%; border-style: dashed; }
</style>
