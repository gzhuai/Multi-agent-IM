// 频道列表预览文案：优先使用已加载消息；否则用 /api/channels 返回的 last_message（非当前频道也能看到最新消息）。

import type { Channel, ChatMessage, Employee } from "./types";

export function channelPreview(
  c: Channel,
  employees: Employee[],
  messages: ChatMessage[] = [],
): string {
  const last = [...messages].reverse().find((m) => m.sender_type !== "system") || messages.slice(-1)[0];
  if (last) {
    const who =
      last.sender_type === "agent"
        ? last.sender_name || employees.find((e) => e.id === last.sender_id)?.name || "员工"
        : last.sender_type === "human"
          ? "你"
          : "系统";
    return `${who}：${last.content}`;
  }
  if (c.last_message) {
    const who =
      c.last_message_sender_type === "agent"
        ? employees.find((e) => e.id === c.last_message_sender_id)?.name || "员工"
        : c.last_message_sender_type === "human"
          ? "你"
          : "系统";
    return `${who}：${c.last_message}`;
  }
  return c.type === "direct" ? "私聊 · 直接对话" : "暂无消息";
}
