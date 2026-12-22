// v3 通讯录：数字员工名录（点击卡片 / 头像 → 身份名片；新建员工 → 三步安置向导）

import { useMemo, useState } from "react";
import type { CSSProperties } from "react";
import { Icon } from "./icons";
import { PlatformBadge, avatarEmoji, avatarGrad } from "./ui";
import { useV3Store } from "./store";
import type { Employee } from "./types";

interface Props {
  onOpenProfile: (empId: string) => void;
  onNewEmployee: () => void;
}

const FILTERS: Array<{ key: string; label: string; match: (e: Employee) => boolean }> = [
  { key: "all", label: "全部", match: () => true },
  { key: "openclaw", label: "🦞 OpenClaw", match: (e) => e.platform === "openclaw" },
  { key: "hermes", label: "🔮 Hermes", match: (e) => e.platform === "hermes" },
  { key: "local_dev", label: "🧪 local_dev", match: (e) => e.platform === "local_dev" },
  { key: "claude_code", label: "⚡ 工人", match: (e) => e.platform === "claude_code" },
];

export function DirectoryView({ onOpenProfile, onNewEmployee }: Props) {
  const employees = useV3Store((s) => s.employees);
  const agentActivity = useV3Store((s) => s.agentActivity);
  const [filter, setFilter] = useState("all");

  const active = FILTERS.find((f) => f.key === filter) ?? FILTERS[0];
  const list = useMemo(() => employees.filter(active.match), [employees, active]);

  return (
    <section className="main panel scrollable" id="main-panel">
      <div className="view">
        <div className="view-head">
          <div>
            <div className="view-kicker">通讯录 · Directory</div>
            <h1 className="view-title">数字员工名录</h1>
            <div className="view-sub">
              身份名片在这里，大脑与记忆住在各自的平台。
              <b style={{ color: "var(--violet)" }}>点任意卡片或头像</b>
              可查看安置端点 / 角色文档 / 灵魂设定；点「新建员工」把它安置到 OpenClaw / Hermes / local_dev / Claude Code。
            </div>
          </div>
          <div className="view-actions">
            <button className="btn btn-primary" onClick={onNewEmployee}>
              <Icon name="plus" /> 新建员工
            </button>
          </div>
        </div>

        <div className="filter-row">
          {FILTERS.map((f) => {
            const n = employees.filter(f.match).length;
            return (
              <button
                key={f.key}
                className={`filter-chip ${filter === f.key ? "active" : ""}`}
                onClick={() => setFilter(f.key)}
              >
                {f.label} · {n}
              </button>
            );
          })}
        </div>

        <div className="dir-grid">
          {list.length === 0 ? (
            <div className="empty-state">这个平台还没有员工。点「新建员工」创建一个吧。</div>
          ) : (
            list.map((emp, i) => {
              const st = agentActivity[emp.id]?.state || "idle";
              const dotColor =
                st === "thinking" ? "#f59e0b" : st === "working" ? "#10b981" : st === "conversation" ? "#6d5cff" : "#c9c5d8";
              const cardStyle = {
                "--card-accent": avatarGrad(emp),
                animationDelay: `${Math.min(i, 8) * 35}ms`,
              } as CSSProperties;
              return (
                <div
                  key={emp.id}
                  className="emp-card"
                  style={cardStyle}
                  title="点击查看身份名片：安置端点 / 角色文档 / 灵魂设定"
                  onClick={() => onOpenProfile(emp.id)}
                >
                  <div className="emp-card-top">
                    <div className="emp-avatar" style={{ background: avatarGrad(emp) }}>
                      {avatarEmoji(emp)}
                      <span className="st-ring" style={{ background: dotColor }} />
                    </div>
                    <div style={{ minWidth: 0 }}>
                      <div className="emp-name">
                        {emp.name} {emp.is_real_worker ? <span className="real-badge">真实 CLI</span> : null}
                      </div>
                      <div className="emp-role">
                        {emp.role}
                        {emp.team ? ` · ${emp.team}` : ""}
                      </div>
                    </div>
                  </div>
                  <div className="emp-tags">
                    {(emp.tags || []).map((t, idx) => (
                      <span key={idx} className={`tag ${idx === 1 ? "coral" : idx === 2 ? "teal" : ""}`}>
                        {t}
                      </span>
                    ))}
                    <PlatformBadge platform={emp.platform} />
                  </div>
                  <div className="emp-card-foot">
                    <span>
                      {emp.placement ? "已安置" : "未安置"} · {emp.placement?.endpoint || "—"}
                    </span>
                    <span className="emp-model">{emp.model || "—"}</span>
                  </div>
                </div>
              );
            })
          )}
        </div>
      </div>
    </section>
  );
}
