// 对话复制 / 存文档工具函数

import type { ChatMessage, Employee } from "./types";

export function senderName(msg: ChatMessage, employees: Employee[] = []): string {
  if (msg.sender_type === "human") return msg.sender_name || "你";
  if (msg.sender_type === "system") return "系统";
  return msg.sender_name || employees.find((e) => e.id === msg.sender_id)?.name || "员工";
}

export function messagesToMarkdown(messages: ChatMessage[], employees: Employee[] = []): string {
  return messages
    .map((m) => {
      const who = senderName(m, employees);
      const at = m.created_at ? new Date(m.created_at).toLocaleString("zh-CN", { hour12: false }) : "";
      return `### ${who}${at ? ` · ${at}` : ""}\n\n${m.content}`;
    })
    .join("\n\n---\n\n");
}

export function docNameFromMessage(msg: ChatMessage, employees: Employee[] = []): string {
  const heading = mheading(msg.content);
  const base =
    heading ||
    `${senderName(msg, employees)}回复-${new Date(toMs(msg.created_at)).toLocaleString("zh-CN", { hour12: false })}`;
  const safe = base.trim().replace(/[\\/:*?"<>|\r\n]+/g, "_").slice(0, 80) || "对话摘录";
  return safe.toLowerCase().endsWith(".md") ? safe : `${safe}.md`;
}

function mheading(text: string): string {
  const m = (text || "").match(/^#{1,3}\s+(.+)$/m);
  return m ? m[1].trim() : "";
}

function toMs(s?: string): number {
  const t = s ? Date.parse(s) : NaN;
  return Number.isFinite(t) ? t : Date.now();
}

export async function copyText(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    // fall through to execCommand
  }
  try {
    const ta = document.createElement("textarea");
    ta.value = text;
    ta.style.position = "fixed";
    ta.style.opacity = "0";
    document.body.appendChild(ta);
    ta.select();
    const ok = document.execCommand("copy");
    ta.remove();
    return ok;
  } catch {
    return false;
  }
}
