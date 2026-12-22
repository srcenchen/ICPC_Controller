import { api, errorText } from "./api";
import { store, isCloudAll, toast } from "./store";

type Result = { sent: number; failed: number[] };
export type DesktopTarget = { room: string; id: number };

// Notifications are immediate. An offline room must never replay an outdated
// contest announcement after reconnecting.
export async function desktopAction(action: "notice" | "show" | "hide", targets?: DesktopTarget[], text?: string) {
  const groups = new Map<string, number[]>();
  if (targets) {
    for (const { room, id } of targets) {
      if (!groups.has(room)) groups.set(room, []);
      groups.get(room)!.push(id);
    }
  } else {
    for (const id of isCloudAll.value ? store.rooms.map(r => r.id) : [""]) groups.set(id, []);
  }
  if (!groups.size) {
    toast("没有可操作的设备或机房", "warning");
    return;
  }
  let total = 0;
  const errors: string[] = [];
  await Promise.all(Array.from(groups, async ([room, ids]) => {
    const prefix = room ? (store.rooms.find(r => r.id === room)?.name || room) + " " : "";
    const path = room ? "/api/cluster/rooms/" + encodeURIComponent(room) + "/proxy/announcements" : "/api/announcements";
    try {
      const res = await api<Result>(path, { json: { action, text, all: !targets, target_ids: ids } });
      total += res.sent;
      if (res.failed.length) errors.push(prefix + "未下发 " + res.failed.map(id => "#" + id).join("、"));
    } catch (e) {
      errors.push(prefix + errorText(e));
    }
  }));
  const result = "已下发 " + total + " 台";
  toast(errors.length ? result + "，" + errors.join("；") : result, errors.length || !total ? "warning" : "success");
  return { total, errors };
}
