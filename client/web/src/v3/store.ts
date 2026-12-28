// v3 前端状态（Zustand）：员工 / 频道 / 消息 / 设置 / 归档 / 事件流 / WS。

import { create } from "zustand";
import { ApiError, DEV_USER_ID, api, errText } from "./api";
import { useAuthStore } from "../stores/authStore";
import type {
  AgentEvent,
  ApprovalRequest,
  Archive,
  ChannelDocument,
  Channel,
  ChannelMember,
  ChatMessage,
  ConfigTemplate,
  ConversationSettings,
  Employee,
  FeedItem,
  QuickPrompt,
  ReviewWorkflow,
  RouteInfo,
} from "./types";

export type V3View = "chat" | "directory" | "office";
export type RightTab = "announce" | "members" | "feed" | "work";

interface ActivityState {
  state: string; // thinking | working | conversation | idle
  at: number;
}

export interface ThinkingAgent {
  agentId: string;
  agentName: string;
  startedAt?: number;
  detail?: string;
}

// thinking：channelId → agentId → 正在思考/执行的员工（同一频道可多人并行工作）
type ThinkingByChannel = Record<string, Record<string, ThinkingAgent>>;

interface V3Store {
  view: V3View;
  rightTab: RightTab;
  rightOpen: boolean;
  booting: boolean;
  bootError: string | null;
  employees: Employee[];
  templates: ConfigTemplate[];
  channels: Channel[];
  membersByChannel: Record<string, ChannelMember[]>;
  settingsByChannel: Record<string, ConversationSettings | undefined>;
  archivesByChannel: Record<string, Archive[]>;
  documentsByChannel: Record<string, ChannelDocument[]>;
  reviewsByChannel: Record<string, ReviewWorkflow[]>;
  messagesByChannel: Record<string, ChatMessage[]>;
  activeChannelId: string | null;
  routeByMessage: Record<string, RouteInfo>;
  approvalsByChannel: Record<string, ApprovalRequest[]>;
  feed: FeedItem[];
  agentActivity: Record<string, ActivityState>;
  thinking: ThinkingByChannel;
  wsConnected: boolean;
  quickPrompts: QuickPrompt[];
  toast: string | null;
  wsSend: ((payload: unknown) => void) | null;

  setView: (v: V3View) => void;
  setRightTab: (t: RightTab) => void;
  toggleRight: () => void;
  setWsConnected: (b: boolean) => void;
  setWsSend: (fn: ((payload: unknown) => void) | null) => void;
  showToast: (text: string) => void;
  pushFeed: (text: string, tone?: string) => void;
  pushSystemMessage: (channelId: string, text: string) => void;

  bootstrap: () => Promise<void>;
  loadQuickPrompts: () => Promise<void>;
  addQuickPrompt: (title: string, content: string) => Promise<boolean>;
  removeQuickPrompt: (id: string) => Promise<void>;
  refreshEmployees: () => Promise<void>;
  refreshChannels: () => Promise<void>;
  selectChannel: (id: string) => Promise<void>;
  refreshChannelData: (id: string) => Promise<void>;
  sendChat: (text: string) => void;
  handleWsEvent: (raw: unknown) => void;

  setNudge: (channelId: string, patch: { enabled?: boolean; interval?: number }) => Promise<void>;
  setApprovalMode: (channelId: string, mode: "always" | "off") => Promise<void>;
  nudgeNow: (channelId: string) => Promise<void>;
  requestWrapUp: (channelId: string) => Promise<void>;
  contextOp: (channelId: string, op: "compress" | "archive" | "reset") => Promise<void>;
  resolveApproval: (channelId: string, approvalId: string, approved: boolean, comment?: string) => Promise<void>;
  restartGateway: () => Promise<void>;
}

let localIdSeq = 0;
const localId = (prefix: string) => `${prefix}-${Date.now()}-${++localIdSeq}`;

function appendMessage(list: ChatMessage[] | undefined, msg: ChatMessage): ChatMessage[] {
  const cur = list ?? [];
  if (cur.some((m) => m.id === msg.id)) return cur;
  return [...cur, msg];
}

function feedFromEvent(ev: AgentEvent): { text: string; tone: string } {
  const name = ev.agent_name || ev.agent_id || "员工";
  switch (ev.event) {
    case "thinking":
      return { text: `${name} 开始思考`, tone: "" };
    case "tool_executing":
      return { text: `${name} 正在调用工具`, tone: "ok" };
    case "tool_result":
      return { text: `${name} 工具调用完成`, tone: "ok" };
    case "agent_done":
      return { text: `${name} 完成回复`, tone: "ok" };
    case "agent_error":
      return { text: `${name} 执行出错`, tone: "hot" };
    case "agent_started":
      return { text: `${name} 开始执行`, tone: "" };
    case "working":
    case "progress": {
      const elapsed = typeof ev.payload?.elapsed_s === "number" ? Math.round(ev.payload.elapsed_s as number) : 0;
      const stage = typeof ev.payload?.stage === "string" ? (ev.payload.stage as string) : "执行中";
      return { text: `${name} · ${stage}${elapsed > 0 ? `（已等待 ${elapsed}s）` : ""}`, tone: "ok" };
    }
    default:
      return { text: `${name} · ${ev.event}`, tone: "" };
  }
}

export const useV3Store = create<V3Store>((set, get) => ({
  view: "chat",
  rightTab: "announce",
  rightOpen: true,
  booting: false,
  bootError: null,
  employees: [],
  templates: [],
  channels: [],
  membersByChannel: {},
  settingsByChannel: {},
  archivesByChannel: {},
  documentsByChannel: {},
  reviewsByChannel: {},
  messagesByChannel: {},
  activeChannelId: null,
  routeByMessage: {},
  approvalsByChannel: {},
  feed: [],
  agentActivity: {},
  thinking: {},
  wsConnected: false,
  quickPrompts: [],
  toast: null,
  wsSend: null,

  setView: (view) => set({ view }),
  setRightTab: (rightTab) => set({ rightTab }),
  toggleRight: () => set((s) => ({ rightOpen: !s.rightOpen })),
  setWsConnected: (wsConnected) => set({ wsConnected }),
  setWsSend: (wsSend) => set({ wsSend }),

  showToast: (text) => {
    set({ toast: text });
    window.setTimeout(() => {
      if (get().toast === text) set({ toast: null });
    }, 2600);
  },

  pushFeed: (text, tone) =>
    set((s) => ({
      feed: [{ id: localId("feed"), ts: Date.now(), text, tone: tone || "" }, ...s.feed].slice(0, 60),
    })),

  pushSystemMessage: (channelId, text) =>
    set((s) => ({
      messagesByChannel: {
        ...s.messagesByChannel,
        [channelId]: appendMessage(s.messagesByChannel[channelId], {
          id: localId("sys"),
          channel_id: channelId,
          sender_id: "system",
          sender_type: "system",
          sender_name: "系统",
          content: text,
          created_at: new Date().toISOString(),
        }),
      },
    })),

  bootstrap: async () => {
    set({ booting: true, bootError: null });
    try {
      const userId = useAuthStore.getState().userId || DEV_USER_ID;
      const [employees, templates, channels, quickPrompts] = await Promise.all([
        api.employees.list(),
        api.templates().catch(() => [] as ConfigTemplate[]),
        api.channels.list(userId).catch(() => [] as Channel[]),
        api.quickPrompts.list().catch(() => [] as QuickPrompt[]),
      ]);
      set({ employees, templates, channels, quickPrompts });
      // 预取每个频道的设置（用于侧栏显示群主 / 选中时立即有标题）
      channels.forEach((c) => {
        api.conversation
          .settings(c.id)
          .then((st) => set((s) => ({ settingsByChannel: { ...s.settingsByChannel, [c.id]: st } })))
          .catch(() => {});
      });
      const current = get().activeChannelId;
      const nextActive = current && channels.some((c) => c.id === current) ? current : channels[0]?.id ?? null;
      if (nextActive) await get().selectChannel(nextActive);
    } catch (e) {
      set({ bootError: errText(e) });
      get().showToast(`加载失败：${errText(e)}`);
    } finally {
      set({ booting: false });
    }
  },

  loadQuickPrompts: async () => {
    try {
      const quickPrompts = await api.quickPrompts.list();
      set({ quickPrompts });
    } catch {
      // ignore
    }
  },

  addQuickPrompt: async (title, content) => {
    try {
      const qp = await api.quickPrompts.create({ title, content });
      set((s) => ({ quickPrompts: [...s.quickPrompts, qp] }));
      get().showToast("已保存常见指令");
      return true;
    } catch (e) {
      get().showToast(`保存失败：${errText(e)}`);
      return false;
    }
  },

  removeQuickPrompt: async (id) => {
    try {
      await api.quickPrompts.remove(id);
      set((s) => ({ quickPrompts: s.quickPrompts.filter((p) => p.id !== id) }));
      get().showToast("已删除常见指令");
    } catch (e) {
      get().showToast(`删除失败：${errText(e)}`);
    }
  },

  refreshEmployees: async () => {
    try {
      const employees = await api.employees.list();
      set({ employees });
    } catch (e) {
      get().showToast(`刷新员工失败：${errText(e)}`);
    }
  },

  refreshChannels: async () => {
    const userId = useAuthStore.getState().userId || DEV_USER_ID;
    try {
      const channels = await api.channels.list(userId);
      set({ channels });
    } catch (e) {
      get().showToast(`刷新频道失败：${errText(e)}`);
    }
  },

  selectChannel: async (id) => {
    set({ activeChannelId: id, view: "chat", rightTab: "announce", rightOpen: true });
    get().wsSend?.({ type: "subscribe", channel_id: id });
    await get().refreshChannelData(id);
    // 进入频道即标记已读
    try {
      await api.channels.markRead(id);
    } catch {
      // 标记已读失败不阻塞切换频道
    }
    set((s) => ({
      channels: s.channels.map((c) => (c.id === id ? { ...c, unread_count: 0 } : c)),
    }));
  },

  refreshChannelData: async (id) => {
    const results = await Promise.allSettled([
      api.messages.history(id),
      api.conversation.settings(id),
      api.conversation.archives(id),
      api.channels.members(id),
      api.approvals.list(id),
      api.docs.list(id),
      api.reviews.list(id),
    ]);
    const [history, settings, archives, members, approvals, docs, reviews] = results;
    set((s) => {
      const next: Partial<V3Store> = {};
      if (history.status === "fulfilled") {
        next.messagesByChannel = { ...s.messagesByChannel, [id]: history.value };
      }
      if (settings.status === "fulfilled") {
        next.settingsByChannel = { ...s.settingsByChannel, [id]: settings.value };
      }
      if (archives.status === "fulfilled") {
        next.archivesByChannel = { ...s.archivesByChannel, [id]: archives.value };
      }
      if (members.status === "fulfilled") {
        next.membersByChannel = { ...s.membersByChannel, [id]: members.value };
      }
      if (approvals.status === "fulfilled") {
        next.approvalsByChannel = {
          ...s.approvalsByChannel,
          [id]: approvals.value.map((a) => ({
            ...a,
            received_at: a.received_at ?? a.created_at ?? Date.now(),
          })),
        };
      }
      if (docs.status === "fulfilled") {
        next.documentsByChannel = { ...s.documentsByChannel, [id]: docs.value };
      }
      if (reviews.status === "fulfilled") {
        next.reviewsByChannel = { ...s.reviewsByChannel, [id]: reviews.value };
      }
      return next;
    });
  },

  sendChat: (text) => {
    const { activeChannelId, wsSend } = get();
    if (!activeChannelId) {
      get().showToast("请先选择一个频道");
      return;
    }
    if (!wsSend || !get().wsConnected) {
      get().showToast("WebSocket 未连接，无法发送");
      return;
    }
    wsSend({ type: "message", channel_id: activeChannelId, content: text });
  },

  handleWsEvent: (raw) => {
    if (!raw || typeof raw !== "object") return;
    const data = raw as Record<string, unknown>;
    const type = data.type;

    if (type === "message") {
      const msg = data.message as ChatMessage | undefined;
      if (!msg || !msg.channel_id) return;
      const activeNow = get().activeChannelId;
      const countsUnread = msg.sender_type !== "human" && msg.sender_type !== "system";
      const estTokens = Math.max(1, Array.from(msg.content || "").length) + 8;
      set((s) => {
        const thinking = { ...s.thinking };
        const chThinking = thinking[msg.channel_id];
        if (msg.sender_type === "agent" && chThinking?.[msg.sender_id]) {
          const nextMap = { ...chThinking };
          delete nextMap[msg.sender_id];
          if (Object.keys(nextMap).length > 0) thinking[msg.channel_id] = nextMap;
          else delete thinking[msg.channel_id];
        }
        const bump = countsUnread && activeNow !== msg.channel_id;
        const channels = bump
          ? s.channels.map((c) =>
              c.id === msg.channel_id ? { ...c, unread_count: (c.unread_count ?? 0) + 1 } : c,
            )
          : s.channels;
        const curSettings = s.settingsByChannel[msg.channel_id];
        const settingsByChannel = curSettings
          ? {
              ...s.settingsByChannel,
              [msg.channel_id]: {
                ...curSettings,
                context_tokens: Math.min(
                  curSettings.context_limit || 200000,
                  (curSettings.context_tokens || 0) + estTokens,
                ),
              },
            }
          : s.settingsByChannel;
        return {
          messagesByChannel: {
            ...s.messagesByChannel,
            [msg.channel_id]: appendMessage(s.messagesByChannel[msg.channel_id], msg),
          },
          thinking,
          channels,
          settingsByChannel,
        };
      });
      if (countsUnread && activeNow === msg.channel_id) {
        void api.channels.markRead(msg.channel_id).catch(() => {});
      }
      return;
    }

    if (type === "history") {
      const channelId = String(data.channel_id || "");
      const msgs = (data.messages as ChatMessage[] | undefined) ?? [];
      if (!channelId) return;
      set((s) => ({ messagesByChannel: { ...s.messagesByChannel, [channelId]: msgs } }));
      return;
    }

    if (type === "route_info") {
      const info = data as unknown as RouteInfo;
      if (!info.message_id) return;
      set((s) => ({
        routeByMessage: { ...s.routeByMessage, [info.message_id]: info },
        feed: [
          {
            id: localId("feed"),
            ts: Date.now(),
            text: `路由：${info.route || info.reason}`,
            tone: "warn",
          },
          ...s.feed,
        ].slice(0, 60),
      }));
      return;
    }

    if (type === "agent_event") {
      const ev = data as unknown as AgentEvent;
      const channelId = ev.payload?.channel_id || "";
      const payload = ev.payload || {};

      if (ev.event === "approval_needed") {
        const approval: ApprovalRequest = {
          approval_id: String(payload.approval_id || ""),
          agent_id: ev.agent_id,
          agent_name: ev.agent_name || ev.agent_id || "员工",
          channel_id: channelId,
          tool_name: String(payload.tool_name || "操作"),
          action_description: payload.action_description ? String(payload.action_description) : undefined,
          risk_level: payload.risk_level ? String(payload.risk_level) : undefined,
          tool_params:
            payload.tool_params && typeof payload.tool_params === "object"
              ? (payload.tool_params as Record<string, unknown>)
              : undefined,
          timeout_seconds: typeof payload.timeout_seconds === "number" ? payload.timeout_seconds : undefined,
          created_at: typeof payload.created_at === "number" ? payload.created_at : undefined,
          expires_at: typeof payload.expires_at === "number" ? payload.expires_at : undefined,
          received_at: typeof payload.created_at === "number" ? payload.created_at : Date.now(),
        };
        if (!approval.approval_id || !channelId) return;
        set((s) => {
          const cur = s.approvalsByChannel[channelId] ?? [];
          if (cur.some((a) => a.approval_id === approval.approval_id)) return {};
          return {
            approvalsByChannel: { ...s.approvalsByChannel, [channelId]: [...cur, approval] },
            feed: [
              {
                id: localId("feed"),
                ts: Date.now(),
                text: `${approval.agent_name} 请求审批：${approval.tool_name}`,
                tone: "warn",
              },
              ...s.feed,
            ].slice(0, 60),
          };
        });
        return;
      }

      if (
        ev.event === "approval_granted" ||
        ev.event === "approval_denied" ||
        ev.event === "approval_timeout"
      ) {
        const approvalId = String(payload.approval_id || "");
        const label =
          ev.event === "approval_granted"
            ? "已批准"
            : ev.event === "approval_denied"
              ? "已拒绝"
              : "审批超时（自动拒绝）";
        set((s) => {
          const next: Record<string, ApprovalRequest[]> = { ...s.approvalsByChannel };
          Object.keys(next).forEach((cid) => {
            const list = next[cid] ?? [];
            const filtered = list.filter((a) => a.approval_id !== approvalId);
            if (filtered.length !== list.length) next[cid] = filtered;
          });
          return {
            approvalsByChannel: next,
            feed: [
              {
                id: localId("feed"),
                ts: Date.now(),
                text: `${ev.agent_name || ev.agent_id || "员工"} · ${label}`,
                tone: ev.event === "approval_granted" ? "ok" : "hot",
              },
              ...s.feed,
            ].slice(0, 60),
          };
        });
        return;
      }

      const { text, tone } = feedFromEvent(ev);
      set((s) => {
        const thinking = { ...s.thinking };
        const agentName = ev.agent_name || ev.agent_id;
        if (ev.event === "thinking" && channelId) {
          thinking[channelId] = {
            ...(thinking[channelId] ?? {}),
            [ev.agent_id]: {
              agentId: ev.agent_id,
              agentName,
              startedAt: Date.now(),
              detail: "正在理解与规划",
            },
          };
        }
        if (ev.event === "working" && channelId) {
          const cur = thinking[channelId]?.[ev.agent_id];
          if (cur && (!cur.detail || cur.detail === "正在理解与规划")) {
            thinking[channelId] = { ...thinking[channelId], [ev.agent_id]: { ...cur, detail: "执行中" } };
          }
        }
        if (ev.event === "progress" && channelId) {
          const cur = thinking[channelId]?.[ev.agent_id];
          if (cur) {
            const stage = typeof payload.stage === "string" ? payload.stage : "执行中";
            thinking[channelId] = { ...thinking[channelId], [ev.agent_id]: { ...cur, detail: stage } };
          }
        }
        if ((ev.event === "agent_done" || ev.event === "agent_error") && channelId) {
          const chThinking = thinking[channelId];
          if (chThinking?.[ev.agent_id]) {
            const nextMap = { ...chThinking };
            delete nextMap[ev.agent_id];
            if (Object.keys(nextMap).length > 0) thinking[channelId] = nextMap;
            else delete thinking[channelId];
          }
        }
        const state =
          ev.event === "thinking"
            ? "thinking"
            : ev.event === "tool_executing" || ev.event === "working" || ev.event === "progress"
              ? "working"
              : ev.event === "agent_done" || ev.event === "agent_error"
                ? "conversation"
                : s.agentActivity[ev.agent_id]?.state || "idle";
        return {
          thinking,
          agentActivity: { ...s.agentActivity, [ev.agent_id]: { state, at: Date.now() } },
          feed: [{ id: localId("feed"), ts: Date.now(), text, tone }, ...s.feed].slice(0, 60),
        };
      });
      if (ev.event === "agent_done" || ev.event === "agent_error") {
        window.setTimeout(() => {
          const cur = get().agentActivity[ev.agent_id];
          if (cur && cur.state === "conversation" && Date.now() - cur.at >= 15000) {
            set((s) => ({
              agentActivity: { ...s.agentActivity, [ev.agent_id]: { state: "idle", at: Date.now() } },
            }));
          }
        }, 15000);
      }
      return;
    }

    if (type === "error") {
      get().showToast(String(data.message || "服务端错误"));
    }
  },

  setApprovalMode: async (channelId, mode) => {
    try {
      const st = await api.conversation.setApprovalMode(channelId, mode);
      set((s) => ({ settingsByChannel: { ...s.settingsByChannel, [channelId]: st } }));
      get().showToast(mode === "off" ? "已切到对话模式（免审批）" : "已切到执行模式（执行前需审批）");
      get().pushFeed(
        mode === "off" ? "频道审批模式：对话模式（免审批）" : "频道审批模式：执行前需审批",
        "warn",
      );
    } catch (e) {
      get().showToast(`切换审批模式失败：${errText(e)}`);
    }
  },

  setNudge: async (channelId, body) => {
    try {
      const st = await api.conversation.setNudge(channelId, body);
      set((s) => ({ settingsByChannel: { ...s.settingsByChannel, [channelId]: st } }));
      get().showToast(st.nudge_enabled ? "督促巡检已开启" : "督促巡检已关闭");
      get().pushFeed(
        st.nudge_enabled ? `督促巡检开启（每 ${st.nudge_interval}s）` : "督促巡检已关闭",
        "warn",
      );
    } catch (e) {
      get().showToast(`设置失败：${errText(e)}`);
    }
  },

  nudgeNow: async (channelId) => {
    try {
      const res = await api.conversation.nudgeNow(channelId);
      get().showToast(`督促巡检 #${res.checks} 已下发`);
      get().pushFeed(`群主督促巡检 #${res.checks}`, "warn");
    } catch (e) {
      get().showToast(`督促失败：${errText(e)}`);
    }
  },

  requestWrapUp: async (channelId) => {
    try {
      const res = await api.conversation.wrapUp(channelId);
      get().showToast(res.message || "已请求群主输出结项汇报");
      get().pushFeed("已请求群主输出结项汇报卡", "warn");
    } catch (e) {
      get().showToast(`结项汇报请求失败：${errText(e)}`);
    }
  },

  contextOp: async (channelId, op) => {
    try {
      const res = await api.conversation.contextOp(channelId, op);
      get().showToast(res.message);
      get().pushFeed(res.message, op === "compress" ? "ok" : "warn");
      await get().refreshChannelData(channelId);
    } catch (e) {
      get().showToast(`操作失败：${errText(e)}`);
    }
  },

  restartGateway: async () => {
    try {
      const res = await api.ops.restartGateway();
      get().showToast(res.message || "网关已重启");
      get().pushFeed("网关已重启（适配器已重载）", "ok");
    } catch (e) {
      get().showToast(`重启失败：${errText(e)}`);
    }
  },

  resolveApproval: async (channelId, approvalId, approved, comment) => {
    try {
      await api.approvals.resolve(approvalId, { approved, comment });
      set((s) => ({
        approvalsByChannel: {
          ...s.approvalsByChannel,
          [channelId]: (s.approvalsByChannel[channelId] ?? []).filter((a) => a.approval_id !== approvalId),
        },
      }));
    } catch (e) {
      if (e instanceof ApiError && e.status === 404) {
        // 已超时或被其他端处理：移除过期卡片
        set((s) => ({
          approvalsByChannel: {
            ...s.approvalsByChannel,
            [channelId]: (s.approvalsByChannel[channelId] ?? []).filter((a) => a.approval_id !== approvalId),
          },
        }));
        get().showToast("审批已过期或已处理");
        return;
      }
      get().showToast(`审批提交失败：${errText(e)}`);
    }
  },
}));
