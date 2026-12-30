// v3 API 客户端：统一 fetch 封装（带 X-User-ID / Authorization），路径走 /api（vite 代理到 im-core）。

import { useAuthStore } from "../stores/authStore";
import type {
  Announcement,
  ApprovalRequest,
  ChannelDocument,
  Archive,
  Channel,
  ChannelMember,
  ChatMessage,
  ConfigTemplate,
  ContextOpResult,
  ConversationSettings,
  CoreConfig,
  CoreConfigVersion,
  CreateChannelRequest,
  CreateEmployeeRequest,
  Employee,
  NudgeNowResult,
  QuickPrompt,
  ReviewWorkflow,
  WorkspaceListing,
} from "./types";

// v3 dev 默认用户（与 scripts/seed-v3-demo.sql 中的 users.id 一致；未登录时使用）
export const DEV_USER_ID = "11111111-1111-1111-1111-111111111111";

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
  }
}

function authHeaders(extra?: Record<string, string>): Record<string, string> {
  const { token, userId, username } = useAuthStore.getState();
  const headers: Record<string, string> = { ...(extra ?? {}) };
  const uid = userId || DEV_USER_ID;
  if (uid) headers["X-User-ID"] = uid;
  if (username) headers["X-Username"] = username;
  if (token) headers["Authorization"] = `Bearer ${token}`;
  return headers;
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers = authHeaders({ "Content-Type": "application/json" });

  let resp: Response;
  try {
    resp = await fetch(path, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch (e) {
    throw new ApiError(0, `无法连接服务：${e instanceof Error ? e.message : String(e)}`);
  }

  const text = await resp.text();
  let data: unknown = null;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = text;
    }
  }
  if (resp.status === 401 && useAuthStore.getState().token) {
    useAuthStore.getState().logout();
  }
  if (!resp.ok) {
    let msg = `HTTP ${resp.status}`;
    if (data && typeof data === "object" && data !== null) {
      const obj = data as Record<string, unknown>;
      if (typeof obj.error === "string") msg = obj.error;
      else if (typeof obj.message === "string") msg = obj.message;
    }
    throw new ApiError(resp.status, msg);
  }
  return data as T;
}

const get = <T>(path: string) => request<T>("GET", path);
const post = <T>(path: string, body: unknown) => request<T>("POST", path, body);
const patch = <T>(path: string, body: unknown) => request<T>("PATCH", path, body);
const put = <T>(path: string, body: unknown) => request<T>("PUT", path, body);
const del = <T>(path: string) => request<T>("DELETE", path);

const enc = encodeURIComponent;

export interface UpdateEmployeePatch {
  name?: string;
  role?: string;
  team?: string;
  soul?: string;
  model?: string;
  tags?: string[];
  role_docs?: string[];
}

export const api = {
  employees: {
    list: () => get<{ employees: Employee[] }>("/api/employees").then((r) => r.employees ?? []),
    get: (id: string) => get<Employee>(`/api/employees/${enc(id)}`),
    create: (req: CreateEmployeeRequest) => post<Employee>("/api/employees", req),
    update: (id: string, body: UpdateEmployeePatch) => patch<Employee>(`/api/employees/${enc(id)}`, body),
    offline: (id: string) => del<{ ok: boolean }>(`/api/employees/${enc(id)}`),
    redeploy: (id: string) => post<Employee>(`/api/employees/${enc(id)}/redeploy`, {}),
  },
  channels: {
    list: (userId: string) =>
      get<{ channels: Channel[] }>(`/api/channels?user_id=${enc(userId)}`).then((r) => r.channels ?? []),
    members: (id: string) =>
      get<{ members: ChannelMember[] }>(`/api/channels/${enc(id)}/members`).then((r) => r.members ?? []),
    create: (req: CreateChannelRequest) => post<{ id: string; name: string; type?: string }>("/api/channels", req),
    createDirect: (agentId: string) =>
      post<{ id: string; type: string }>("/api/channels/direct", { agent_id: agentId }),
    markRead: (id: string) => post<{ ok: boolean }>(`/api/channels/${enc(id)}/read`, {}),
  },
  messages: {
    history: (channelId: string) =>
      get<{ messages: ChatMessage[] }>(`/api/messages?channel_id=${enc(channelId)}`).then((r) => r.messages ?? []),
  },
  conversation: {
    settings: (id: string) => get<ConversationSettings>(`/api/conversations/${enc(id)}/nudge`),
    setNudge: (id: string, body: { enabled?: boolean; interval?: number }) =>
      patch<ConversationSettings>(`/api/conversations/${enc(id)}/nudge`, body),
    nudgeNow: (id: string) => post<NudgeNowResult>(`/api/conversations/${enc(id)}/nudge`, {}),
    wrapUp: (id: string) =>
      post<{ ok: boolean; message: string }>(`/api/conversations/${enc(id)}/wrapup`, {}),
    contextOp: (id: string, op: "compress" | "archive" | "reset") =>
      post<ContextOpResult>(`/api/conversations/${enc(id)}/context/${op}`, {}),
    archives: (id: string) =>
      get<{ archives: Archive[] }>(`/api/conversations/${enc(id)}/archives`).then((r) => r.archives ?? []),
    archive: (archiveId: string) => get<Archive>(`/api/archives/${enc(archiveId)}`),
    update: (id: string, body: { owner_id?: string; announcement?: Announcement }) =>
      patch<ConversationSettings>(`/api/conversations/${enc(id)}`, body),
    setApprovalMode: (id: string, mode: "always" | "off") =>
      patch<ConversationSettings>(`/api/conversations/${enc(id)}/approval`, { mode }),
  },
  docs: {
    list: (channelId: string) =>
      get<{ documents: ChannelDocument[] }>(`/api/documents?channel_id=${enc(channelId)}`).then(
        (r) => r.documents ?? [],
      ),
    get: (id: string) => get<ChannelDocument>(`/api/documents/${enc(id)}`),
    create: (body: { channel_id: string; name: string; content: string }) =>
      post<ChannelDocument>("/api/documents", body),
    update: (id: string, body: { name?: string; content?: string }) =>
      put<ChannelDocument>(`/api/documents/${enc(id)}`, body),
    remove: (id: string) => del<{ ok: boolean }>(`/api/documents/${enc(id)}`),
  },
  quickPrompts: {
    list: () => get<{ prompts: QuickPrompt[] }>("/api/quick-prompts").then((r) => r.prompts ?? []),
    create: (body: { title: string; content: string; sort?: number }) =>
      post<QuickPrompt>("/api/quick-prompts", body),
    remove: (id: string) => del<{ ok: boolean }>(`/api/quick-prompts/${enc(id)}`),
  },
  reviews: {
    list: (channelId: string) =>
      get<{ workflows: ReviewWorkflow[] }>(`/api/reviews?channel_id=${enc(channelId)}`).then(
        (r) => r.workflows ?? [],
      ),
    start: (body: {
      channel_id: string;
      document_id: string;
      author_id: string;
      reviewer_id: string;
      max_rounds?: number;
    }) => post<ReviewWorkflow>("/api/reviews", body),
    get: (id: string) => get<ReviewWorkflow>(`/api/reviews/${enc(id)}`),
  },
  templates: (kind?: string) =>
    get<{ templates: ConfigTemplate[] }>(`/api/templates${kind ? `?kind=${enc(kind)}` : ""}`).then(
      (r) => r.templates ?? [],
    ),
  coreConfig: {
    get: () => get<CoreConfig>("/api/core-config"),
    save: (body: Record<string, unknown>, note: string) => put<CoreConfig>("/api/core-config", { body, note }),
    versions: () =>
      get<{ versions: CoreConfigVersion[] }>("/api/core-config/versions").then((r) => r.versions ?? []),
  },
  ops: {
    restartGateway: () =>
      post<{ ok: boolean; message?: string }>("/api/ops/restart-gateway", {}),
  },
  workspaces: {
    list: (empId: string, path = "") =>
      get<WorkspaceListing>(`/api/workspaces/${enc(empId)}/files?path=${enc(path)}`),
    file: async (empId: string, path: string, download = false): Promise<Response> => {
      let resp: Response;
      try {
        resp = await fetch(
          `/api/workspaces/${enc(empId)}/file?path=${enc(path)}${download ? "&download=1" : ""}`,
          { headers: authHeaders() },
        );
      } catch (e) {
        throw new ApiError(0, `无法连接服务：${e instanceof Error ? e.message : String(e)}`);
      }
      if (resp.status === 401 && useAuthStore.getState().token) {
        useAuthStore.getState().logout();
      }
      if (!resp.ok) throw new ApiError(resp.status, `HTTP ${resp.status}`);
      return resp;
    },
    openNative: (empId: string, path: string, reveal = false) =>
      post<{ ok: boolean; message: string }>(`/api/workspaces/${enc(empId)}/open`, { path, reveal }),
  },
  approvals: {
    list: (channelId?: string) =>
      get<{ approvals: ApprovalRequest[] }>(
        `/api/approvals${channelId ? `?channel_id=${enc(channelId)}` : ""}`,
      ).then((r) => r.approvals ?? []),
    resolve: (approvalId: string, body: { approved: boolean; comment?: string }) =>
      post<{ ok: boolean; approval_id: string; approved: boolean }>(
        `/api/approvals/${enc(approvalId)}`,
        body,
      ),
  },
};

export function errText(e: unknown): string {
  if (e instanceof Error) return e.message;
  return String(e);
}
