// v3 前端类型：与 im-core v3 API（docs/V3-WORK-ORDER.md §4）对齐

export interface Placement {
  id?: string;
  agent_id?: string;
  platform: string;
  endpoint: string;
  workspace?: string;
  channels?: string[];
  model_template_id?: string;
  credential_ref?: string;
  status?: string;
  config?: Record<string, unknown>;
  provisioned_at?: string;
}

export interface Employee {
  id: string;
  name: string;
  en_name?: string;
  handle?: string;
  aliases?: string[];
  role: string;
  team?: string;
  platform: string;
  model?: string;
  soul?: string;
  avatar_emoji?: string;
  avatar_grad?: string;
  tags?: string[];
  role_docs?: string[];
  is_real_worker?: boolean;
  status?: string;
  active_since?: number;
  placement?: Placement | null;
}

export interface Channel {
  id: string;
  organization_id?: string;
  name: string;
  type: string; // group | project | department | direct
  is_agent_channel?: boolean;
  created_by?: string;
  created_at?: string;
  unread_count?: number;
  last_message?: string;
  last_message_sender_type?: string;
  last_message_sender_id?: string;
  last_message_at?: string;
}

export interface ChannelMember {
  member_id: string;
  member_type: string; // user | agent
  role?: string;
  display_name?: string;
}

export interface WorkspaceEntry {
  name: string;
  path: string; // 相对 workspace 的路径
  is_dir: boolean;
  size: number;
  mod_time: string;
  kind: string; // dir | markdown | text | image | document | file
  summary?: string;
}

export interface WorkspaceListing {
  employee_id: string;
  employee_name: string;
  path: string;
  parent: string;
  has_work_dir: boolean;
  entries: WorkspaceEntry[];
}

export interface AnnouncementDoc {
  name: string;
  size?: string;
  content?: string;
}

export interface Announcement {
  title?: string;
  path?: string;
  docs?: AnnouncementDoc[];
}

export interface ConversationSettings {
  owner_id?: string;
  announcement?: Announcement;
  context_tokens: number;
  context_limit: number;
  nudge_enabled: boolean;
  nudge_interval: number;
  nudge_checks: number;
  nudge_last_run?: string | null;
  approval_mode?: string; // always | off
}

export interface MessageChip {
  type: string; // route | relay | blocked | nudge | alert
  text: string;
}

export interface ToolBlock {
  type?: string;
  name?: string;
  target?: string;
  status?: string;
}

export interface MessageMeta {
  chips?: MessageChip[];
  chain_id?: string;
  depth?: number;
  from_employee_id?: string;
  tool_blocks?: ToolBlock[];
  real?: boolean;
}

export interface ChatMessage {
  id: string;
  channel_id: string;
  sender_id: string;
  sender_type: string; // human | agent | system
  sender_name?: string;
  content: string;
  mentions?: string[];
  reply_to?: string | null;
  meta?: MessageMeta | null;
  created_at?: string;
}

export interface QuickPrompt {
  id: string;
  title: string;
  content: string;
  sort?: number;
}

export interface ChannelDocument {
  id: string;
  channel_id: string;
  name: string;
  content?: string;
  size_bytes: number;
  created_by?: string;
  created_at?: string;
  updated_at?: string;
}

export interface DocumentReview {
  id: string;
  workflow_id: string;
  document_id: string;
  version: number;
  reviewer_id: string;
  verdict: string; // pass | revise | unknown
  must_fix: string[];
  body: string;
  created_at?: string;
}

export interface ReviewWorkflow {
  id: string;
  channel_id: string;
  document_id: string;
  document_name: string;
  author_id: string;
  reviewer_id: string;
  status: string; // reviewing | revising | passed | escalated | cancelled
  round: number;
  max_rounds: number;
  current_version: number;
  created_by?: string;
  created_at?: string;
  updated_at?: string;
  reviews?: DocumentReview[];
}

export interface Archive {
  id: string;
  channel_id: string;
  name: string;
  markdown?: string;
  tokens: number;
  created_at?: string;
}

export interface ConfigTemplate {
  id: string;
  kind: string; // model | channel
  name: string;
  provider?: string;
  model?: string;
  note?: string;
}

export interface CoreConfig {
  body: Record<string, unknown>;
  version: number;
  updated_at?: string;
}

export interface CoreConfigVersion {
  version: number;
  body: Record<string, unknown>;
  note?: string;
  created_at?: string;
}

export interface AgentEvent {
  type: "agent_event";
  agent_id: string;
  agent_name?: string;
  event: string;
  task_id?: string;
  payload?: { channel_id?: string; [k: string]: unknown };
  ts?: number;
}

export interface ApprovalRequest {
  approval_id: string;
  agent_id: string;
  agent_name: string;
  channel_id: string;
  tool_name: string;
  action_description?: string;
  risk_level?: string;
  tool_params?: Record<string, unknown>;
  timeout_seconds?: number;
  created_at?: number;
  expires_at?: number;
  received_at?: number;
}

export interface RouteInfo {
  type: "route_info";
  message_id: string;
  channel_id: string;
  reason: string;
  route: string;
  targets: string[];
}

export interface ContextOpResult {
  op: string;
  channel_id: string;
  tokens_before: number;
  tokens_after: number;
  archive?: Archive;
  message: string;
}

export interface NudgeNowResult {
  channel_id: string;
  owner_id: string;
  checks: number;
  dispatched: boolean;
}

export interface FeedItem {
  id: string;
  ts: number;
  text: string;
  tone?: string;
}

export interface CreateEmployeeRequest {
  name: string;
  en_name?: string;
  handle?: string;
  role?: string;
  team?: string;
  platform?: string;
  model?: string;
  soul?: string;
  avatar_emoji?: string;
  avatar_grad?: string;
  tags?: string[];
  role_docs?: string[];
  placement?: {
    endpoint?: string;
    workspace?: string;
    channels?: string[];
    model_template_id?: string;
    config?: Record<string, unknown>;
  };
  channel_id?: string;
}

export interface CreateChannelRequest {
  name: string;
  organization_id?: string;
  members?: Array<{ id: string; type: string; role?: string }>;
}

export const PLATFORMS: Record<string, { name: string; emoji: string; color: string }> = {
  openclaw: { name: "OpenClaw", emoji: "🦞", color: "#FF7A4A" },
  hermes: { name: "Hermes", emoji: "🔮", color: "#8B5CF6" },
  claude_code: { name: "Claude Code", emoji: "⚡", color: "#00C2A8" },
  codex: { name: "Codex", emoji: "🧠", color: "#10A37F" },
  deepseek_harness: { name: "DeepSeek Harness", emoji: "🛰️", color: "#4D6BFE" },
  local_dev: { name: "local_dev", emoji: "🧪", color: "#0EA5E9" },
};

export function platformInfo(platform?: string): { name: string; emoji: string; color: string } {
  const p = (platform || "").trim();
  return PLATFORMS[p] ?? { name: p || "未知平台", emoji: "🤖", color: "#6D5CFF" };
}
