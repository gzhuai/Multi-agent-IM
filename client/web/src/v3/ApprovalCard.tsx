// 审批卡片（v3.1）：Agent 执行 HIGH 风险操作前请求人类批准。
// 批准 / 拒绝 → POST /api/approvals/{id} → Adapter Host → 唤醒挂起的适配器。

import { useEffect, useRef, useState } from "react";
import { Icon } from "./icons";
import { useV3Store } from "./store";
import type { ApprovalRequest } from "./types";

const RISK_LABELS: Record<string, string> = {
  safe: "安全",
  low: "低风险",
  medium: "中风险",
  high: "高风险",
  critical: "严重风险",
};

export function ApprovalCard({
  approval,
  channelId,
}: {
  approval: ApprovalRequest;
  channelId: string;
}) {
  const timeout = approval.timeout_seconds ?? 300;
  const deadline = (approval.received_at ?? Date.now()) + timeout * 1000;
  const [now, setNow] = useState(() => Date.now());
  const [busy, setBusy] = useState<"approve" | "deny" | null>(null);
  const submitted = useRef(false);

  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, []);

  const remaining = Math.max(0, Math.ceil((deadline - now) / 1000));

  const decide = (approved: boolean, comment?: string) => {
    if (submitted.current) return;
    submitted.current = true;
    setBusy(approved ? "approve" : "deny");
    void useV3Store.getState().resolveApproval(channelId, approval.approval_id, approved, comment);
  };

  useEffect(() => {
    if (remaining <= 0 && !submitted.current) {
      submitted.current = true;
      void useV3Store
        .getState()
        .resolveApproval(channelId, approval.approval_id, false, "超时自动拒绝");
    }
  }, [remaining, channelId, approval.approval_id]);

  const risk = approval.risk_level || "high";
  const minutes = Math.floor(remaining / 60);
  const seconds = remaining % 60;
  const params = approval.tool_params ? JSON.stringify(approval.tool_params, null, 2) : "";

  return (
    <div className="approval-card">
      <div className="approval-head">
        <span className="approval-ico">
          <Icon name="zap" />
        </span>
        <span className="approval-title">
          {approval.agent_name} 请求执行高风险操作
        </span>
        <span className={`approval-risk ${risk}`}>{RISK_LABELS[risk] || risk}</span>
      </div>
      <div className="approval-body">
        <div className="approval-action">
          <span className="approval-tool">{approval.tool_name}</span>
          {approval.action_description ? <span>{approval.action_description}</span> : null}
        </div>
        {params ? <pre className="approval-params">{params.slice(0, 400)}</pre> : null}
        <div className="approval-timer">
          ⏱ 剩余 {minutes}:{seconds.toString().padStart(2, "0")}（超时自动拒绝）
        </div>
      </div>
      <div className="approval-actions">
        <button
          className="approval-btn approve"
          disabled={!!busy || remaining <= 0}
          onClick={() => decide(true, "批准")}
        >
          {busy === "approve" ? "提交中…" : "✅ 批准"}
        </button>
        <button
          className="approval-btn deny"
          disabled={!!busy || remaining <= 0}
          onClick={() => decide(false, "拒绝")}
        >
          {busy === "deny" ? "提交中…" : "❌ 拒绝"}
        </button>
      </div>
    </div>
  );
}
