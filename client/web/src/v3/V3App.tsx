// v3 应用外壳：Rail + Sidebar + 主视图（消息 / 通讯录 / 办公室）+ 右侧面板 + 弹窗 + Toast

import { useEffect, useState } from "react";
import { Icon } from "./icons";
import { useV3Store } from "./store";
import { useV3Socket } from "./useV3Socket";
import { channelPreview } from "./preview";
import type { ChannelDocument } from "./types";
import { ChatView } from "./ChatView";
import { RightPanel } from "./RightPanel";
import { DirectoryView } from "./DirectoryView";
import { OfficeView } from "./OfficeView";
import {
  ArchivePreviewModal,
  ChannelConfigModal,
  CoreConfigModal,
  DirectCreateModal,
  DocModal,
  GroupCreateModal,
  ModelsModal,
  ProfileModal,
  ReviewStartModal,
  WizardModal,
} from "./modals";
import type { Archive } from "./types";
import "./v3.css";

type ModalState =
  | { kind: "profile"; empId: string }
  | { kind: "wizard" }
  | { kind: "group" }
  | { kind: "dm" }
  | { kind: "config" }
  | { kind: "models" }
  | { kind: "channels" }
  | { kind: "doc"; channelId: string; doc: ChannelDocument | null }
  | { kind: "review"; channelId: string }
  | { kind: "archive"; archive: Archive }
  | null;

export function V3App() {
  const store = useV3Store();
  const [modal, setModal] = useState<ModalState>(null);
  useV3Socket();

  useEffect(() => {
    void useV3Store.getState().bootstrap();
  }, []);

  const {
    view,
    rightOpen,
    rightTab,
    booting,
    bootError,
    toast,
    wsConnected,
    activeChannelId,
    channels,
    employees,
    settingsByChannel,
    messagesByChannel,
  } = store;

  const noRight = !(view === "chat" && rightOpen);
  const activeChannel = channels.find((c) => c.id === activeChannelId);
  const groupChannels = channels.filter((c) => c.type !== "direct");
  const directChannels = channels.filter((c) => c.type === "direct");

  const renderChannelItem = (c: (typeof channels)[number]) => {
    const st = settingsByChannel[c.id];
    const owner = employees.find((e) => e.id === st?.owner_id);
    const preview = channelPreview(c, employees, messagesByChannel[c.id] || []);
    const unread = c.unread_count ?? 0;
    return (
      <div
        key={c.id}
        className={`chat-item ${view === "chat" && activeChannelId === c.id ? "active" : ""}`}
        onClick={() => void store.selectChannel(c.id)}
      >
        <div
          className="ci-avatar"
          style={{ background: c.type === "direct" ? "var(--grad-teal)" : "var(--grad-brand)" }}
        >
          {c.type === "direct" ? "💬" : "🎨"}
        </div>
        <div className="ci-body">
          <div className="ci-name">
            {c.name}
            {owner ? (
              <span className="ci-owner-star" title={`群主 ${owner.name}`}>
                ★
              </span>
            ) : null}
            {unread > 0 ? <span className="ci-unread">{unread > 99 ? "99+" : unread}</span> : null}
          </div>
          <div className="ci-preview">{preview.slice(0, 90)}</div>
        </div>
      </div>
    );
  };

  return (
    <>
      <div className={`app ${noRight ? "no-right" : ""} ${!noRight && rightTab === "work" ? "work-wide" : ""}`}>
        <nav className="rail panel">
          <div className="brand-mark" title="Deep Thinker · AI 原生 IM">
            <Icon name="sparkles" />
          </div>
          <div className="rail-nav">
            {(
              [
                { v: "chat", icon: "chat", label: "消息" },
                { v: "directory", icon: "users", label: "通讯录" },
                { v: "office", icon: "office", label: "龙虾办公室" },
              ] as const
            ).map((it) => (
              <button
                key={it.v}
                className={`rail-btn ${view === it.v ? "active" : ""}`}
                onClick={() => store.setView(it.v)}
              >
                <Icon name={it.icon} />
                <span className="tip">{it.label}</span>
              </button>
            ))}
          </div>
          <div className="rail-spacer" />
          <div className="rail-avatar" title={wsConnected ? "WebSocket 已连接" : "WebSocket 未连接"}>
            你
          </div>
        </nav>

        <aside className="sidebar panel">
          <div className="side-head">
            <div className="brand-kicker">
              <span className="dot" />
              AI 原生 IM · v3
            </div>
            <div className="brand-title">Deep Thinker</div>
            <div className="brand-sub">你的 AI 团队通讯录与总台</div>
          </div>
          <div className="side-actions">
            <button className="btn-create-group" onClick={() => setModal({ kind: "group" })}>
              <Icon name="plus" /> 新建项目组
            </button>
            <button className="btn-create-group" onClick={() => setModal({ kind: "dm" })}>
              <Icon name="chat" /> 发起私聊
            </button>
          </div>
          <div className="side-scroll">
            <div className="side-section-title">
              <span>项目组</span>
              <span>{groupChannels.length}</span>
            </div>
            {groupChannels.map(renderChannelItem)}
            {groupChannels.length === 0 && !booting ? (
              <div className="side-panel-tip" style={{ padding: "8px 10px" }}>
                还没有项目组。点上面「新建项目组」。
              </div>
            ) : null}
            <div className="side-section-title" style={{ marginTop: 10 }}>
              <span>私聊</span>
              <span>{directChannels.length}</span>
            </div>
            {directChannels.map(renderChannelItem)}
            {directChannels.length === 0 ? (
              <div className="side-panel-tip" style={{ padding: "8px 10px" }}>
                还没有私聊。点上面「发起私聊」和某位员工一对一聊。
              </div>
            ) : null}
          </div>
          <div className="side-user">
            <div className="su-avatar">你</div>
            <div className="su-body">
              <div className="su-name">你 · CEO</div>
              <div className="su-sub">{wsConnected ? "实时连接中" : "连接中…"} · 人在环路中</div>
            </div>
          </div>
        </aside>

        {view === "chat" ? (
          <ChatView
            onOpenProfile={(empId) => setModal({ kind: "profile", empId })}
            onOpenModels={() => setModal({ kind: "models" })}
          />
        ) : view === "directory" ? (
          <DirectoryView
            onOpenProfile={(empId) => setModal({ kind: "profile", empId })}
            onNewEmployee={() => setModal({ kind: "wizard" })}
          />
        ) : (
          <OfficeView
            onOpenProfile={(empId) => setModal({ kind: "profile", empId })}
            onOpenConfig={() => setModal({ kind: "config" })}
            onOpenModels={() => setModal({ kind: "models" })}
            onOpenChannels={() => setModal({ kind: "channels" })}
          />
        )}

        {view === "chat" && rightOpen && activeChannel ? (
          <RightPanel
            onOpenProfile={(empId) => setModal({ kind: "profile", empId })}
            onPreviewArchive={(archive) => setModal({ kind: "archive", archive })}
            onOpenDoc={(doc) => {
              if (activeChannelId) setModal({ kind: "doc", channelId: activeChannelId, doc });
            }}
            onStartReview={() => {
              if (activeChannelId) setModal({ kind: "review", channelId: activeChannelId });
            }}
          />
        ) : null}
      </div>

      {modal?.kind === "profile" ? <ProfileModal empId={modal.empId} onClose={() => setModal(null)} /> : null}
      {modal?.kind === "wizard" ? (
        <WizardModal
          onClose={() => setModal(null)}
          channelId={activeChannelId}
          onCreatedProfile={(empId) => setModal({ kind: "profile", empId })}
        />
      ) : null}
      {modal?.kind === "group" ? <GroupCreateModal onClose={() => setModal(null)} /> : null}
      {modal?.kind === "dm" ? <DirectCreateModal onClose={() => setModal(null)} /> : null}
      {modal?.kind === "config" ? <CoreConfigModal onClose={() => setModal(null)} /> : null}
      {modal?.kind === "models" ? <ModelsModal onClose={() => setModal(null)} /> : null}
      {modal?.kind === "channels" ? <ChannelConfigModal onClose={() => setModal(null)} /> : null}
      {modal?.kind === "doc" ? (
        <DocModal channelId={modal.channelId} doc={modal.doc} onClose={() => setModal(null)} />
      ) : null}
      {modal?.kind === "review" ? (
        <ReviewStartModal channelId={modal.channelId} onClose={() => setModal(null)} />
      ) : null}
      {modal?.kind === "archive" ? <ArchivePreviewModal archive={modal.archive} onClose={() => setModal(null)} /> : null}

      {bootError ? (
        <div className="toast" style={{ position: "fixed", right: 22, bottom: 70, zIndex: 300 }}>
          ⚠️ {bootError}
        </div>
      ) : null}
      <div id="toast-root">
        {toast ? (
          <div className="toast">
            <span className="t-ico">
              <Icon name="check" />
            </span>
            <span>{toast}</span>
          </div>
        ) : null}
      </div>
    </>
  );
}
