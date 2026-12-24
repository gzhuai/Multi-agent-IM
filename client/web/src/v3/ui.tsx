// v3 通用展示小组件与格式化工具

import type { Employee } from "./types";
import { platformInfo } from "./types";

const PLATFORM_GRAD: Record<string, string> = {
  openclaw: "linear-gradient(135deg,#FF7A4A,#FFB03A)",
  hermes: "linear-gradient(135deg,#7C3AED,#E040FB)",
  claude_code: "linear-gradient(135deg,#00C896,#0EA5E9)",
  local_dev: "linear-gradient(135deg,#2E6BFF,#6D5CFF)",
};

export function avatarGrad(emp?: Pick<Employee, "platform" | "avatar_grad"> | null): string {
  if (emp?.avatar_grad) return emp.avatar_grad;
  return PLATFORM_GRAD[emp?.platform || ""] ?? "linear-gradient(135deg,#2E6BFF,#B85CFF)";
}

export function avatarEmoji(emp?: Pick<Employee, "platform" | "avatar_emoji"> | null): string {
  if (emp?.avatar_emoji) return emp.avatar_emoji;
  return platformInfo(emp?.platform).emoji;
}

export function PlatformBadge({ platform }: { platform?: string }) {
  const p = platformInfo(platform);
  const cls = p.name === "local_dev" ? "local_dev" : p.name === "Claude Code" ? "claude_code" : p.name === "OpenClaw" ? "openclaw" : p.name === "Hermes" ? "hermes" : "openclaw";
  return (
    <span className={`platform-badge ${cls}`}>
      {p.emoji} {p.name}
    </span>
  );
}

export function fmtTime(iso?: string): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const hh = String(d.getHours()).padStart(2, "0");
  const mm = String(d.getMinutes()).padStart(2, "0");
  return `${hh}:${mm}`;
}

export function fmtTokens(n: number): string {
  if (n >= 1000) return `${(n / 1000).toFixed(1)}k`;
  return String(n);
}

export const STATUS_LABELS: Record<string, string> = {
  THINKING: "思考中",
  WORKING: "工作中",
  WAITING: "等待审批",
  IDLE: "空闲",
  OFFLINE: "离线",
  thinking: "思考中",
  working: "工作中",
  waiting: "等待审批",
  conversation: "对话中",
  idle: "空闲",
  offline: "离线",
};

export function errMsg(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}
