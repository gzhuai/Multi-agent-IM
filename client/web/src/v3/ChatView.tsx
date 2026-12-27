// v3 消息页：项目组 / 群主 / @路由 / 接力 chips / 督促 / 上下文三档 / 斜杠命令 / @提及

import { useEffect, useMemo, useRef, useState } from "react";
import type { KeyboardEvent } from "react";
import { Icon } from "./icons";
import { avatarEmoji, avatarGrad, fmtTime, fmtTokens } from "./ui";
import { useV3Store } from "./store";
import { ApprovalCard } from "./ApprovalCard";
import { Markdown } from "./Markdown";
import { api } from "./api";
import { copyText, docNameFromMessage, messagesToMarkdown } from "./format";
import type { ChatMessage, Employee, MessageChip, RouteInfo, ToolBlock } from "./types";

interface Props {
  onOpenProfile: (empId: string) => void;
  onOpenModels: () => void;
}

const SLASH_COMMANDS = [
  { cmd: "/帮助", desc: "查看可用命令" },
  { cmd: "/压缩上下文", desc: "压缩上下文，省 token 不丢消息" },
  { cmd: "/归档", desc: "归档为 markdown 并开启新 session" },
  { cmd: "/重置", desc: "清空当前 session" },
  { cmd: "/切换模型", desc: "查看模型配置模板库" },
  { cmd: "/切换技能", desc: "查看员工挂载的技能" },
  { cmd: "/统计用量", desc: "查看本会话 token 用量" },
];

const NUDGE_INTERVALS = [30, 180, 300, 600, 1800];

function intervalLabel(s: number): string {
  return s < 60 ? `${s} 秒` : `${s / 60} 分钟`;
}

function Chips({ chips }: { chips?: MessageChip[] }) {
  if (!chips || !chips.length) return null;
  return (
    <>
      {chips.map((c, i) => {
        if (c.type === "route") {
          return (
            <div key={i} className="route-chip">
              <b>路由</b> · {c.text}
            </div>
          );
        }
        if (c.type === "blocked") {
          return (
            <div key={i} className="relay-chip blocked">
              <b>⛔ 防环保护</b> · {c.text}
            </div>
          );
        }
        if (c.type === "nudge" || c.type === "workflow") {
          return (
            <div key={i} className="relay-chip">
              <b>{c.type === "nudge" ? "督促" : "评审工作流"}</b> · {c.text}
            </div>
          );
        }
        if (c.type === "relay") {
          return (
            <div key={i} className="relay-chip">
              <b>Agent 互 @</b> · {c.text}
            </div>
          );
        }
        return null;
      })}
    </>
  );
}

function ToolBlocks({ blocks }: { blocks?: ToolBlock[] }) {
  if (!blocks || !blocks.length) return null;
  return (
    <>
      {blocks.map((b, i) => (
        <div key={i} className="tool-card">
          <span className="t-ico">
            <Icon name={(b.name || "").includes("claude") ? "cpu" : "file"} />
          </span>
          <span className="t-name">{b.name || "tool"}</span>
          <span className="t-target">{b.target || ""}</span>
          <span className="t-status">{b.status || ""}</span>
        </div>
      ))}
    </>
  );
}

function MessageActions({ msg, employees, canSaveDoc }: { msg: ChatMessage; employees: Employee[]; canSaveDoc?: boolean }) {
  const onCopy = async (e: React.MouseEvent) => {
    e.stopPropagation();
    const ok = await copyText(msg.content);
    useV3Store.getState().showToast(ok ? "已复制消息内容" : "复制失败");
  };
  const onSaveDoc = async (e: React.MouseEvent) => {
    e.stopPropagation();
    const st = useV3Store.getState();
    try {
      const name = docNameFromMessage(msg, employees);
      await api.docs.create({ channel_id: msg.channel_id, name, content: msg.content });
      await st.refreshChannelData(msg.channel_id);
      st.showToast(`已存为文档：${name}`);
    } catch (err) {
      st.showToast(`存为文档失败：${err instanceof Error ? err.message : String(err)}`);
    }
  };
  return (
    <span className="msg-acts">
      <button className="msg-act" onClick={onCopy} title="复制这条消息">复制</button>
      {canSaveDoc ? (
        <button className="msg-act" onClick={onSaveDoc} title="把这条回复存为项目文档">存为文档</button>
      ) : null}
    </span>
  );
}

interface RowProps {
  msg: ChatMessage;
  employees: Employee[];
  ownerId?: string;
  routeInfo?: RouteInfo;
  onOpenProfile: (empId: string) => void;
}

function MessageRow({ msg, employees, ownerId, routeInfo, onOpenProfile }: RowProps) {
  if (msg.sender_type === "system") {
    const blocked = !!msg.meta?.chips?.some((c) => c.type === "blocked");
    return <div className={`sys-chip ${blocked ? "alert" : ""}`}>{msg.content}</div>;
  }

  if (msg.sender_type === "human") {
    const chips: MessageChip[] = msg.meta?.chips ?? (routeInfo ? [{ type: "route", text: routeInfo.route }] : []);
    return (
      <div className="msg-row human">
        <div className="msg-avatar" style={{ background: "var(--grad-royal)" }}>
          你
        </div>
        <div className="msg-body">
          <div className="msg-meta">
            <span>{fmtTime(msg.created_at)}</span>
            <span className="m-name">{msg.sender_name || "你"}</span>
            <MessageActions msg={msg} employees={employees} />
          </div>
          <div className="bubble">{msg.content}</div>
          <Chips chips={chips} />
        </div>
      </div>
    );
  }

  // agent 消息
  const emp = employees.find((e) => e.id === msg.sender_id);
  const name = msg.sender_name || emp?.name || msg.sender_id;
  const role = emp?.role || "";
  const platform = emp?.platform;
  const isOwner = !!ownerId && ownerId === msg.sender_id;
  return (
    <div className="msg-row agent">
      <div
        className="msg-avatar"
        style={{ background: avatarGrad(emp) }}
        data-action="open-profile"
        title={`查看 ${name} 的身份名片`}
        onClick={() => emp && onOpenProfile(emp.id)}
      >
        {avatarEmoji(emp)}
      </div>
      <div className="msg-body">
        <div className="msg-meta">
          <span className="m-name">{name}</span>
          <span className="m-sub" title={`${role || ""}${platform ? ` · ${platform}` : ""}`}>
            {role}
          </span>
          {isOwner ? <span className="owner-badge" title="群主 · 主 R">★</span> : null}
          <span className="msg-time">{fmtTime(msg.created_at)}</span>
          <MessageActions msg={msg} employees={employees} canSaveDoc />
        </div>
        <div className="bubble">
          <Markdown>{msg.content}</Markdown>
          <ToolBlocks blocks={msg.meta?.tool_blocks} />
        </div>
        <Chips chips={msg.meta?.chips} />
      </div>
    </div>
  );
}

export function ChatView({ onOpenProfile, onOpenModels }: Props) {
  const store = useV3Store();
  const { activeChannelId, channels, employees, settingsByChannel, messagesByChannel, thinking, routeByMessage, approvalsByChannel, documentsByChannel, quickPrompts } = store;
  const channel = channels.find((c) => c.id === activeChannelId) || null;
  const settings = activeChannelId ? settingsByChannel[activeChannelId] : undefined;
  const messages = activeChannelId ? messagesByChannel[activeChannelId] ?? [] : [];
  const thinkingNow = activeChannelId ? thinking[activeChannelId] : undefined;
  const approvals = activeChannelId ? approvalsByChannel[activeChannelId] ?? [] : [];

  const [draft, setDraft] = useState("");
  const [pop, setPop] = useState<null | { kind: "mention" | "slash" | "quick"; query: string }>(null);
  const [qpTitle, setQpTitle] = useState("");
  const [qpContent, setQpContent] = useState("");
  const [nowTick, setNowTick] = useState(() => Date.now());
  const listRef = useRef<HTMLDivElement | null>(null);
  const inputRef = useRef<HTMLTextAreaElement | null>(null);

  // 输入框随内容自动增高（最高 220px，超出内部滚动）
  useEffect(() => {
    const el = inputRef.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = `${Math.min(el.scrollHeight, 220)}px`;
  }, [draft]);

  // 思考中每秒刷新已等待时长
  useEffect(() => {
    if (!thinkingNow) return;
    setNowTick(Date.now());
    const timer = window.setInterval(() => setNowTick(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [thinkingNow?.agentId, thinkingNow?.startedAt]);

  const owner = useMemo(
    () => employees.find((e) => e.id === settings?.owner_id),
    [employees, settings?.owner_id],
  );

  useEffect(() => {
    const el = listRef.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [messages.length, thinkingNow?.agentId, activeChannelId]);

  // 切换频道时清空输入与浮层
  useEffect(() => {
    setDraft("");
    setPop(null);
  }, [activeChannelId]);

  const mentionItems = useMemo(() => {
    if (!pop || pop.kind !== "mention") return [];
    const q = pop.query;
    return employees.filter(
      (e) =>
        !q ||
        e.name.toLowerCase().includes(q) ||
        (e.en_name || "").toLowerCase().includes(q) ||
        (e.handle || "").toLowerCase().includes(q),
    );
  }, [pop, employees]);

  const slashItems = useMemo(() => {
    if (!pop || pop.kind !== "slash") return [];
    return SLASH_COMMANDS.filter((c) => c.cmd.slice(1).toLowerCase().includes(pop.query));
  }, [pop]);

  if (!channel) {
    return (
      <section className="main panel" id="main-panel">
        <div className="empty-state" style={{ marginTop: 90 }}>
          {store.booting ? "正在加载…" : "还没有可用的项目组。点击左侧「新建项目组」创建一个。"}
        </div>
      </section>
    );
  }

  const updatePopover = (val: string, caret: number) => {
    const before = val.slice(0, caret);
    const slashM = before.match(/^\/(\S*)$/);
    const mentionM = before.match(/(?:^|\s)@([^\s@]{0,14})$/);
    if (slashM) setPop({ kind: "slash", query: slashM[1].toLowerCase() });
    else if (mentionM) setPop({ kind: "mention", query: mentionM[1].toLowerCase() });
    else setPop(null);
  };

  const pickMention = (emp: Employee) => {
    const input = inputRef.current;
    const caret = input?.selectionStart ?? draft.length;
    const before = draft.slice(0, caret);
    const at = before.lastIndexOf("@");
    const next = (at >= 0 ? before.slice(0, at) : before) + "@" + emp.name + " " + draft.slice(caret);
    setDraft(next);
    setPop(null);
    requestAnimationFrame(() => {
      const el = inputRef.current;
      if (el) {
        el.focus();
        el.setSelectionRange(next.length, next.length);
      }
    });
  };

  const handleSlash = async (text: string) => {
    if (!activeChannelId) return;
    const st = useV3Store.getState();
    const cmd = text.trim();
    if (cmd.startsWith("/帮助")) {
      st.pushSystemMessage(activeChannelId, "可用命令：/压缩上下文 · /归档 · /重置 · /切换模型 · /切换技能 · /统计用量 · /帮助");
    } else if (cmd.startsWith("/压缩")) {
      await st.contextOp(activeChannelId, "compress");
    } else if (cmd.startsWith("/归档")) {
      await st.contextOp(activeChannelId, "archive");
    } else if (cmd.startsWith("/重置")) {
      if (window.confirm("确认重置当前 Session？消息将被清空（外部平台上的员工不受影响）")) {
        await st.contextOp(activeChannelId, "reset");
      }
    } else if (cmd.startsWith("/切换模型")) {
      onOpenModels();
    } else if (cmd.startsWith("/切换技能")) {
      st.pushSystemMessage(activeChannelId, "技能由员工所属平台提供；可在员工名片中查看角色配置文档。");
    } else if (cmd.startsWith("/统计用量")) {
      const cur = st.settingsByChannel[activeChannelId];
      st.pushSystemMessage(
        activeChannelId,
        `上下文用量约 ${fmtTokens(cur?.context_tokens ?? 0)} / ${fmtTokens(cur?.context_limit ?? 200000)} tokens；督促巡检已执行 ${cur?.nudge_checks ?? 0} 次。`,
      );
    } else {
      st.pushSystemMessage(activeChannelId, "未知命令，输入 / 查看可用命令。");
    }
  };

  const send = async () => {
    const text = draft.trim();
    if (!text) return;
    setDraft("");
    setPop(null);
    if (text.startsWith("/")) {
      await handleSlash(text);
      return;
    }
    useV3Store.getState().sendChat(text);
  };

  const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      void send();
    }
    if (e.key === "Escape") setPop(null);
  };

  const insertTool = (ch: string) => {
    const input = inputRef.current;
    const caret = input?.selectionStart ?? draft.length;
    const next = draft.slice(0, caret) + ch + draft.slice(caret);
    setDraft(next);
    updatePopover(next, caret + ch.length);
    requestAnimationFrame(() => inputRef.current?.focus());
  };

  const onToggleNudge = () => {
    void store.setNudge(channel.id, { enabled: !settings?.nudge_enabled });
  };

  const onNudgeNow = () => {
    void store.nudgeNow(channel.id);
  };

  const onInterval = (value: number) => {
    void store.setNudge(channel.id, { interval: value });
  };

  const onCtx = (op: "compress" | "archive" | "reset") => {
    if (op === "reset") {
      if (!window.confirm("确认重置当前 Session？消息将被清空（外部平台上的员工不受影响）")) return;
    }
    void store.contextOp(channel.id, op);
  };

  const ann = settings?.announcement;
  const annDocs = documentsByChannel[channel.id]?.length ?? ann?.docs?.length ?? 0;
  const approvalOff = settings?.approval_mode === "off";
  const applyQuickPrompt = (content: string) => {
    const cur = draft.trim();
    let filled = content;
    if (filled.includes("{{输入}}")) {
      filled = filled.split("{{输入}}").join(cur);
    } else if (cur) {
      filled = filled + "\n\n" + cur;
    }
    setDraft(filled);
    setPop(null);
    requestAnimationFrame(() => {
      const el = inputRef.current;
      if (el) {
        el.focus();
        el.setSelectionRange(filled.length, filled.length);
      }
    });
  };
  const saveQuickPrompt = async () => {
    if (!qpTitle.trim() || !qpContent.trim()) {
      useV3Store.getState().showToast("请填写指令名称和内容");
      return;
    }
    const ok = await useV3Store.getState().addQuickPrompt(qpTitle.trim(), qpContent);
    if (ok) {
      setQpTitle("");
      setQpContent("");
    }
  };
  const onToggleApproval = () => {
    void store.setApprovalMode(channel.id, approvalOff ? "always" : "off");
  };
  const copyConversation = async () => {
    const ok = await copyText(messagesToMarkdown(messages, employees));
    useV3Store.getState().showToast(ok ? `已复制对话（${messages.length} 条，Markdown）` : "复制失败");
  };

  return (
    <section className="main panel" id="main-panel">
      <div id="chat-top">
        <header className="chat-header">
          <div className="ch-left">
            <div className="g-avatar" style={{ background: "var(--grad-brand)" }}>
              {channel.type === "direct" ? "💬" : "🎨"}
            </div>
            <div className="g-title-wrap">
              <div className="g-name-row">
                <span className="g-name">{channel.name}</span>
                {owner ? <span className="owner-chip">★ 群主 · {owner.name}</span> : null}
              </div>
              <div className="g-meta">
                <span>{channel.type === "direct" ? "私聊" : "项目组"}</span>
                <span className="sep">·</span>
                <span>
                  {settings?.nudge_enabled
                    ? `督促巡检已开启（每 ${intervalLabel(settings.nudge_interval)}）`
                    : "督促巡检未开启"}
                </span>
              </div>
            </div>
          </div>
          <div className="ch-right" id="ch-right">
            <div className="nudge-wrap" title="执行前审批：每条任务执行前弹审批卡；对话免审批：仅聊天，不弹审批（真实执行任务前请切回）">
              <span className="label">
                <Icon name="zap" />
                审批
              </span>
              <button
                className={`switch ${!approvalOff ? "on" : ""}`}
                onClick={onToggleApproval}
                aria-label="切换审批模式"
              />
              <span className="approval-mode-label">{approvalOff ? "对话免审批" : "执行前审批"}</span>
            </div>
            <div className="nudge-wrap" title="IM 侧定时器只唤醒群主检查进度">
              <span className="label">
                <Icon name="bell" />
                督促
              </span>
              <button
                className={`switch ${settings?.nudge_enabled ? "on" : ""}`}
                onClick={onToggleNudge}
                aria-label="切换督促巡检"
              />
              <select
                className="nudge-interval"
                value={settings?.nudge_interval ?? 30}
                onChange={(e) => onInterval(Number(e.target.value))}
                title="巡检间隔"
              >
                {NUDGE_INTERVALS.map((s) => (
                  <option key={s} value={s}>
                    {intervalLabel(s)}
                  </option>
                ))}
              </select>
              <button className="ctx-btn" onClick={onNudgeNow} title="立即让群主巡检一次">
                <Icon name="zap" />
                立即督促
              </button>
            </div>
            <div className="ctx-bar">
              <button className="ctx-btn" onClick={() => void copyConversation()} title="复制整段对话（Markdown 格式）">
                复制对话
              </button>
              <button className="ctx-btn" onClick={() => onCtx("compress")}>
                <Icon name="compress" />
                压缩
              </button>
              <button className="ctx-btn" onClick={() => onCtx("archive")}>
                <Icon name="archive" />
                归档
              </button>
              <button className="ctx-btn danger" onClick={() => onCtx("reset")}>
                <Icon name="reset" />
                重置
              </button>
            </div>
            <button className="icon-btn" onClick={store.toggleRight} title="收起 / 展开右侧面板">
              <Icon name="panel" />
            </button>
          </div>
        </header>

        {ann && (ann.title || ann.path) ? (
          <div className="announcement-bar" onClick={() => store.setRightTab("announce")}>
            <span className="pin">
              <Icon name="pin" />
            </span>
            <span className="ann-label">群公告</span>
            <span className="ann-text">
              {ann.title || "项目公告"}
              {ann.path ? (
                <>
                  {" — "}
                  <code>{ann.path}</code>
                </>
              ) : null}
            </span>
            <span className="ann-more">{annDocs} 份文档</span>
            <span className="chev">
              <Icon name="chevron" />
            </span>
          </div>
        ) : null}
      </div>

      <div className="messages" id="messages" ref={listRef}>
        {messages.length === 0 ? (
          <div className="empty-state">还没有消息。发一条 @某个员工 试试。</div>
        ) : (
          messages.map((m) => (
            <MessageRow
              key={m.id}
              msg={m}
              employees={employees}
              ownerId={settings?.owner_id}
              routeInfo={routeByMessage[m.id]}
              onOpenProfile={onOpenProfile}
            />
          ))
        )}
        {thinkingNow ? (
          <div className="msg-row agent">
            <div className="msg-avatar" style={{ background: avatarGrad(employees.find((e) => e.id === thinkingNow.agentId)) }}>
              {avatarEmoji(employees.find((e) => e.id === thinkingNow.agentId))}
            </div>
            <div className="msg-body">
              <div className="msg-meta">
                <span className="m-name">{thinkingNow.agentName}</span>
              </div>
              <div className="typing-bubble">
                <span className="typing-dots">
                  <i />
                  <i />
                  <i />
                </span>
                {thinkingNow.detail || "正在思考…"}
                {thinkingNow.startedAt ? (
                  <span className="typing-elapsed">
                    {" "}
                    · 已等待 {Math.max(0, Math.round((nowTick - thinkingNow.startedAt) / 1000))}s
                  </span>
                ) : null}
              </div>
            </div>
          </div>
        ) : null}
        {approvals.map((a) => (
          <ApprovalCard key={a.approval_id} approval={a} channelId={channel.id} />
        ))}
      </div>

      <div className="composer-wrap" id="composer-wrap">
        <div className="composer">
          <textarea
            id="composer-input"
            ref={inputRef}
            className="composer-input"
            rows={1}
            placeholder="输入消息，@ 提及员工（@谁谁响应），/ 使用命令…"
            value={draft}
            onChange={(e) => {
              const val = e.target.value;
              setDraft(val);
              updatePopover(val, e.target.selectionStart ?? val.length);
            }}
            onKeyDown={onKeyDown}
          />
          <div className="composer-tools">
            <button className="tool-btn" onClick={() => insertTool("@")} title="@ 提及员工">
              <Icon name="at" />
            </button>
            <button className="tool-btn" onClick={() => insertTool("/")} title="/ 命令">
              <Icon name="slash" />
            </button>
            <button
              className="tool-btn-text"
              onClick={() => setPop(pop?.kind === "quick" ? null : { kind: "quick", query: "" })}
              title="常见指令（可保存/复用 prompt）"
            >
              常见
            </button>
          </div>
          <button className="send-btn" onClick={() => void send()} title="发送（Enter）">
            <Icon name="send" />
          </button>
        </div>
        <div id="popover-slot">
          {pop && pop.kind === "mention" && mentionItems.length > 0 ? (
            <div className="popover">
              <div className="pop-head">@ 提及员工 · 只唤醒被 @ 的人</div>
              {mentionItems.map((emp) => (
                <div key={emp.id} className="pop-item" onClick={() => pickMention(emp)}>
                  <span className="pa" style={{ background: avatarGrad(emp) }}>
                    {avatarEmoji(emp)}
                  </span>
                  <span className="pn">{emp.name}</span>
                  <span className="pr">{emp.role}</span>
                </div>
              ))}
            </div>
          ) : null}
          {pop && pop.kind === "quick" ? (
            <div className="popover quick-pop">
              <div className="pop-head">常见指令 · 点击填入输入框（{"{{输入}}"} 会代入当前已输入内容）</div>
              <div className="quick-list">
                {quickPrompts.length === 0 ? (
                  <div className="side-panel-tip">暂无常见指令，在下方新增。</div>
                ) : (
                  quickPrompts.map((qp) => (
                    <div key={qp.id} className="pop-item quick-item" onClick={() => applyQuickPrompt(qp.content)}>
                      <div className="qi-body">
                        <div className="qi-title">{qp.title}</div>
                        <div className="qi-preview">{qp.content.replace(/\n/g, " ").slice(0, 90)}</div>
                      </div>
                      <button
                        className="qi-del"
                        title="删除这条常见指令"
                        onClick={(e) => {
                          e.stopPropagation();
                          void useV3Store.getState().removeQuickPrompt(qp.id);
                        }}
                      >
                        删除
                      </button>
                    </div>
                  ))
                )}
              </div>
              <div className="quick-add">
                <input
                  className="input"
                  placeholder="指令名称，例如：给问渠装技能"
                  value={qpTitle}
                  onChange={(e) => setQpTitle(e.target.value)}
                />
                <textarea
                  className="input"
                  rows={2}
                  placeholder={'指令内容：可直接写 prompt；用 {{输入}} 占位你输入框里的链接/文档地址'}
                  value={qpContent}
                  onChange={(e) => setQpContent(e.target.value)}
                />
                <div className="quick-add-foot">
                  <span className="hint">用法：先在输入框粘贴链接/内容，再点「常见」选指令，或直接选指令后替换 {"{{输入}}"}</span>
                  <button className="btn btn-soft" onClick={() => void saveQuickPrompt()}>
                    保存为常见指令
                  </button>
                </div>
              </div>
            </div>
          ) : null}
          {pop && pop.kind === "slash" && slashItems.length > 0 ? (
            <div className="popover">
              <div className="pop-head">/ 命令 · 上下文与 session</div>
              {slashItems.map((c) => (
                <div
                  key={c.cmd}
                  className="pop-item"
                  onClick={() => {
                    setPop(null);
                    setDraft("");
                    void handleSlash(c.cmd);
                  }}
                >
                  <span className="cmd">{c.cmd}</span>
                  <span className="cmd-desc">{c.desc}</span>
                </div>
              ))}
            </div>
          ) : null}
        </div>
      </div>
    </section>
  );
}
