import type { BroadcastItem } from "@/lib/types";

export type BroadcastBox = Pick<BroadcastItem, "pos_x" | "pos_y" | "width" | "height">;
export type ResizeCorner = "nw" | "ne" | "sw" | "se";

export const MIN_BOX_SIZE = 0.5;

export function boxOf({ pos_x, pos_y, width, height }: BroadcastBox): BroadcastBox {
  return { pos_x, pos_y, width, height };
}

function clamp(value: number, min: number, max: number) {
  return Math.round(Math.max(min, Math.min(max, value)) * 100) / 100;
}

export function editBox(box: BroadcastBox, field: keyof BroadcastBox, value: number): BroadcastBox {
  switch (field) {
    case "pos_x": return { ...box, pos_x: clamp(value, 0, 100 - box.width) };
    case "pos_y": return { ...box, pos_y: clamp(value, 0, 100 - box.height) };
    case "width": return { ...box, width: clamp(value, Math.min(MIN_BOX_SIZE, 100 - box.pos_x), 100 - box.pos_x) };
    case "height": return { ...box, height: clamp(value, Math.min(MIN_BOX_SIZE, 100 - box.pos_y), 100 - box.pos_y) };
  }
}

export function moveBox(box: BroadcastBox, x: number, y: number): BroadcastBox {
  return editBox(editBox(box, "pos_x", x), "pos_y", y);
}

export function resizeBox(box: BroadcastBox, corner: ResizeCorner, dx: number, dy: number): BroadcastBox {
  const right = box.pos_x + box.width;
  const bottom = box.pos_y + box.height;
  const minWidth = Math.min(box.width, MIN_BOX_SIZE);
  const minHeight = Math.min(box.height, MIN_BOX_SIZE);
  const west = corner.endsWith("w");
  const north = corner.startsWith("n");
  const left = west ? clamp(box.pos_x + dx, 0, right - minWidth) : box.pos_x;
  const top = north ? clamp(box.pos_y + dy, 0, bottom - minHeight) : box.pos_y;
  const nextRight = west ? right : clamp(right + dx, left + minWidth, 100);
  const nextBottom = north ? bottom : clamp(bottom + dy, top + minHeight, 100);
  return { pos_x: left, pos_y: top, width: clamp(nextRight - left, 0, 100), height: clamp(nextBottom - top, 0, 100) };
}
