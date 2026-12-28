// v3 右侧面板：公告 / 成员 / 动态（上下文用量 + 归档 + 群主）

import { Icon } from "./icons";
import { PlatformBadge, STATUS_LABELS, avatarEmoji, avatarGrad, fmtTime, fmtTokens } from "./ui";
import { useV3Store } from "./store";
import { api, errText } from "./api";
import { WorkspacePanel } from "./WorkspacePanel";
import type { Archive, ChannelDocument, Employee, ReviewWorkflow } from "./types";

interface Props {
  onOpenProfile: (empId: string) => void;
  onPreviewArchive: (arc: Archive) => void;
  onOpenDoc: (doc: ChannelDocument | null) => void;
  onStartReview: () => void;
}

const WF_STATUS: Record<string, string> = {
  reviewing: "评审中",
  revising: "作者修改中",
  passed: "已通过",
  escalated: "待人工决策",
  cancelled: "已取消",
};

const TABS: Array<{ key: "announce" | "members" | "feed" | "work"; label: string }> = [
  { key: "announce", label: "公告" },
  { key: "members", label: "成员" },
  { key: "work", label: "工作区" },
  { key: "feed", label: "动态" },
];

export function RightPanel({ onOpenProfile, onPreviewArchive, onOpenDoc, onStartReview }: Props) {
  const store = useV3Store();
  const {
    activeChannelId,
    rightTab,
    settingsByChannel,
    archivesByChannel,
    documentsByChannel,
    reviewsByChannel,
    membersByChannel,
    employees,
    feed,
    agentActivity,
  } = store;
  if (!activeChannelId) return null;
  const channel = store.channels.find((c) => c.id === activeChannelId);
  if (!channel) return null;

  const settings = settingsByChannel[activeChannelId];
  const archives = archivesByChannel[activeChannelId] ?? [];
  const docs = documentsByChannel[activeChannelId] ?? [];
  const workflows: ReviewWorkflow[] = reviewsByChannel[activeChannelId] ?? [];
  const members = membersByChannel[activeChannelId] ?? [];
  const fmtBytes = (n: number) => (n >= 1024 ? `${(n / 1024).toFixed(1)} KB` : `${n} B`);
  const isDirect = channel.type === "direct";
  const tabs = isDirect ? TABS.filter((t) => t.key !== "members") : TABS;
  const activeTab = tabs.some((t) => t.key === rightTab) ? rightTab : tabs[0].key;

  const tokens = settings?.context_tokens ?? 0;
  const limit = settings?.context_limit ?? 200000;
  const pct = Math.min(100, Math.max(2, (tokens / limit) * 100));
  const owner = employees.find((e) => e.id === settings?.owner_id);
  const ann = settings?.announcement;

  const downloadArchive = async (arc: Archive) => {
    try {
      const full = await api.conversation.archive(arc.id);
      const blob = new Blob([full.markdown || ""], { type: "text/markdown;charset=utf-8" });
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = arc.name;
      document.body.appendChild(a);
      a.click();
      a.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 1500);
      store.showToast(`已下载 ${arc.name}`);
    } catch (e) {
      store.showToast(`下载失败：${errText(e)}`);
    }
  };

  const memberCards = members
    .filter((m) => m.member_type === "agent")
    .map((m) => employees.find((e) => e.id === m.member_id))
    .filter((e): e is Employee => !!e);

  return (
    <aside className="right panel" id="right">
      <div id="right-inner" style={{ display: "flex", flexDirection: "column", minHeight: 0, flex: 1 }}>
        <div className="right-tabs">
          {tabs.map((t) => (
            <button
              key={t.key}
              className={`tab ${activeTab === t.key ? "active" : ""}`}
              onClick={() => store.setRightTab(t.key)}
            >
              {t.label}
            </button>
          ))}
        </div>

        <div className="right-body">
          {activeTab === "announce" ? (
            <>
              <div className="card">
                <div className="card-title">
                  <Icon name="pin" /> 群公告 · 文档库
                  <span style={{ marginLeft: "auto", display: "flex", gap: 6 }}>
                    <button className="ctx-btn" onClick={() => onOpenDoc(null)} title="新建文档">
                      <Icon name="plus" /> 新建
                    </button>
                    <button
                      className="ctx-btn"
                      onClick={onStartReview}
                      disabled={docs.length === 0}
                      title="对选中文档发起「评审官 → 作者修订 → 复审」工作流"
                    >
                      <Icon name="zap" /> 发起评审
                    </button>
                  </span>
                </div>
                <div className="ann-card-body">
                  {ann?.title || "共享工作区 · 所有员工可见"}
                  {ann?.path ? (
                    <>
                      <br />
                      <span className="ann-path">{ann.path}</span>
                    </>
                  ) : null}
                </div>
                {docs.length > 0 ? (
                  <div className="doc-list">
                    {docs.map((d) => (
                      <div
                        key={d.id}
                        className="doc-item"
                        style={{ cursor: "pointer" }}
                        onClick={() => onOpenDoc(d)}
                        title="点击查看 / 编辑"
                      >
                        <span className="d-ico">
                          <Icon name="file" />
                        </span>
                        <span className="d-name">{d.name}</span>
                        <span className="d-size">{fmtBytes(d.size_bytes || 0)}</span>
                      </div>
                    ))}
                  </div>
                ) : (
                  <div className="meter-hint">暂无文档。点「新建」写 Markdown，或上传 .md / .txt 文件。</div>
                )}
                <div className="meter-hint" style={{ marginTop: 6 }}>
                  文档会自动作为群公告上下文注入员工的每次对话。
                </div>
              </div>

              {workflows.length > 0 ? (
                <div className="card">
                  <div className="card-title">
                    <Icon name="zap" /> 评审工作流 · {workflows.length}
                  </div>
                  {workflows.slice(0, 6).map((w) => {
                    const author = employees.find((e) => e.id === w.author_id);
                    const reviewer = employees.find((e) => e.id === w.reviewer_id);
                    const tone =
                      w.status === "passed"
                        ? "ok"
                        : w.status === "escalated"
                          ? "hot"
                          : w.status === "reviewing" || w.status === "revising"
                            ? "warn"
                            : "";
                    return (
                      <div key={w.id} className="doc-item" style={{ cursor: "default", marginTop: 6 }}>
                        <span className="d-ico">
                          <Icon name="zap" />
                        </span>
                        <div style={{ flex: 1, minWidth: 0 }}>
                          <div style={{ fontWeight: 800, fontSize: 12 }}>
                            《{w.document_name}》 v{w.current_version} · 第 {w.round}/{w.max_rounds} 轮
                          </div>
                          <div style={{ fontSize: 10.5, color: "var(--muted)" }}>
                            {author?.name || w.author_id.slice(0, 6)} → {reviewer?.name || w.reviewer_id.slice(0, 6)}
                          </div>
                        </div>
                        <span className={`fdot ${tone}`} />
                        <span style={{ fontSize: 11, fontWeight: 700 }}>{WF_STATUS[w.status] || w.status}</span>
                      </div>
                    );
                  })}
                </div>
              ) : null}

              <div className="card">
                <div className="card-title">
                  <Icon name="zap" /> 上下文用量
                </div>
                <div className="meter-wrap">
                  <div className="meter-row">
                    <span className="big">{fmtTokens(tokens)}</span>
                    <span className="of">/ {fmtTokens(limit)} tokens</span>
                  </div>
                  <div className="meter-track">
                    <div className="meter-fill" style={{ width: `${pct}%` }} />
                  </div>
                  <div className="meter-hint">
                    {tokens === 0
                      ? "新 session · 上下文从零开始"
                      : `占上限 ${((tokens / limit) * 100).toFixed(1)}% · 可压缩 / 归档 / 重置`}
                  </div>
                </div>
              </div>

              {archives.length > 0 ? (
                <div className="card">
                  <div className="card-title">
                    <Icon name="archive" /> 归档 · 资产
                  </div>
                  {archives.map((a) => (
                    <div key={a.id} className="doc-item" style={{ marginTop: 6, cursor: "default" }}>
                      <span className="d-ico">
                        <Icon name="archive" />
                      </span>
                      <span className="d-name" title={a.name}>
                        {a.name}
                      </span>
                      <button className="ctx-btn" title="预览" onClick={() => onPreviewArchive(a)}>
                        <Icon name="eye" />
                      </button>
                      <button className="ctx-btn" title="下载 markdown" onClick={() => void downloadArchive(a)}>
                        <Icon name="download" />
                      </button>
                    </div>
                  ))}
                </div>
              ) : null}

              {owner ? (
                <div className="card">
                  <div className="card-title">
                    <Icon name="star" /> 群主 · 主 R
                  </div>
                  <div
                    className="member-item"
                    style={{ cursor: "pointer" }}
                    onClick={() => onOpenProfile(owner.id)}
                  >
                    <div className="mi-avatar" style={{ background: avatarGrad(owner) }}>
                      {avatarEmoji(owner)}
                    </div>
                    <div className="mi-body">
                      <div className="mi-name">{owner.name}</div>
                      <div className="mi-role">{owner.role}</div>
                    </div>
                    <div className="mi-status">
                      {STATUS_LABELS[agentActivity[owner.id]?.state || (owner.status || "idle").toLowerCase()] || "空闲"}
                    </div>
                  </div>
                  <div className="meter-hint">接收未 @ 的消息并兜底；可 @ 任何员工；督促巡检只唤醒群主。</div>
                </div>
              ) : (
                <div className="card">
                  <div className="card-title">
                    <Icon name="star" /> 群主 · 主 R
                  </div>
                  <div className="meter-hint">这个项目组还没有群主：未 @ 的消息不会自动有人响应。</div>
                </div>
              )}
            </>
          ) : null}

          {activeTab === "members" ? (
            <>
              <div className="card">
                <div className="card-title">
                  <Icon name="users" /> 项目组成员 · {memberCards.length}
                </div>
                {memberCards.length === 0 ? (
                  <div className="meter-hint">还没有员工成员。</div>
                ) : (
                  memberCards.map((emp) => {
                    const st = agentActivity[emp.id]?.state || (emp.status || "idle").toLowerCase();
                    return (
                      <div
                        key={emp.id}
                        className="member-item"
                        style={{ cursor: "pointer" }}
                        onClick={() => onOpenProfile(emp.id)}
                      >
                        <div className="mi-avatar" style={{ background: avatarGrad(emp) }}>
                          {avatarEmoji(emp)}
                        </div>
                        <div className="mi-body">
                          <div className="mi-name">
                            {emp.name}
                            {settings?.owner_id === emp.id ? <span className="owner-badge">★ 群主</span> : null}
                          </div>
                          <div className="mi-role">
                            {emp.role}
                            {emp.model ? ` · ${emp.model}` : ""}
                          </div>
                        </div>
                        <div className="mi-status">
                          <span className={`status-dot ${st === "thinking" || st === "working" ? "thinking" : "idle"}`} />
                          {STATUS_LABELS[st] || "空闲"}
                        </div>
                      </div>
                    );
                  })
                )}
                <div style={{ marginTop: 8 }}>
                  {memberCards.map((emp) => (
                    <span key={emp.id} style={{ display: "inline-block", marginRight: 6 }}>
                      <PlatformBadge platform={emp.platform} />
                    </span>
                  ))}
                </div>
              </div>
              <div className="side-panel-tip">点击成员查看身份名片 · @ 谁触发谁，未 @ 由群主兜底。</div>
            </>
          ) : null}

          {activeTab === "work" ? <WorkspacePanel /> : null}

          {activeTab === "feed" ? (
            <div className="card">
              <div className="card-title">
                <Icon name="zap" /> 实时动态
              </div>
              {feed.length === 0 ? (
                <div className="meter-hint">暂无动态。员工开始思考 / 调用工具 / 完成时会出现在这里。</div>
              ) : (
                feed.map((f) => (
                  <div key={f.id} className="feed-item">
                    <span className="ft">{fmtTime(new Date(f.ts).toISOString())}</span>
                    <span className={`fdot ${f.tone || ""}`} />
                    <span>{f.text}</span>
                  </div>
                ))
              )}
            </div>
          ) : null}
        </div>
      </div>
    </aside>
  );
}
