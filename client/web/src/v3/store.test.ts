import { describe, it, expect, beforeEach, vi } from "vitest";
import { useV3Store } from "./store";

describe("v3 store approvals", () => {
  beforeEach(() => {
    useV3Store.setState({
      approvalsByChannel: {},
      feed: [],
      agentActivity: {},
      thinking: {},
    });
  });

  it("adds pending approval from approval_needed agent_event", () => {
    useV3Store.getState().handleWsEvent({
      type: "agent_event",
      agent_id: "emp_cc",
      agent_name: "Claude Code",
      event: "approval_needed",
      payload: {
        channel_id: "ch1",
        approval_id: "ap-1",
        tool_name: "claude -p",
        action_description: "改 README",
        risk_level: "high",
        tool_params: { prompt: "hi" },
        timeout_seconds: 120,
      },
    });
    const pending = useV3Store.getState().approvalsByChannel["ch1"] ?? [];
    expect(pending).toHaveLength(1);
    expect(pending[0].approval_id).toBe("ap-1");
    expect(pending[0].agent_name).toBe("Claude Code");
    expect(pending[0].tool_name).toBe("claude -p");
    expect(pending[0].timeout_seconds).toBe(120);
  });

  it("removes pending approval on approval_granted / denied / timeout", () => {
    const store = useV3Store.getState();
    for (const id of ["ap-1", "ap-2", "ap-3"]) {
      store.handleWsEvent({
        type: "agent_event",
        agent_id: "emp_cc",
        agent_name: "Claude Code",
        event: "approval_needed",
        payload: { channel_id: "ch1", approval_id: id, tool_name: "claude -p" },
      });
    }
    expect(useV3Store.getState().approvalsByChannel["ch1"]).toHaveLength(3);

    store.handleWsEvent({
      type: "agent_event",
      agent_id: "emp_cc",
      agent_name: "Claude Code",
      event: "approval_granted",
      payload: { channel_id: "ch1", approval_id: "ap-1", approved: true },
    });
    store.handleWsEvent({
      type: "agent_event",
      agent_id: "emp_cc",
      agent_name: "Claude Code",
      event: "approval_denied",
      payload: { channel_id: "ch1", approval_id: "ap-2", approved: false },
    });
    store.handleWsEvent({
      type: "agent_event",
      agent_id: "emp_cc",
      agent_name: "Claude Code",
      event: "approval_timeout",
      payload: { channel_id: "ch1", approval_id: "ap-3", approved: false },
    });
    expect(useV3Store.getState().approvalsByChannel["ch1"]).toHaveLength(0);
  });

  it("tracks multiple thinking agents concurrently in one channel", () => {
    const store = useV3Store.getState();
    store.handleWsEvent({
      type: "agent_event",
      agent_id: "emp_a",
      agent_name: "雅典娜",
      event: "thinking",
      payload: { channel_id: "ch1" },
    });
    store.handleWsEvent({
      type: "agent_event",
      agent_id: "emp_b",
      agent_name: "问渠",
      event: "thinking",
      payload: { channel_id: "ch1" },
    });
    expect(Object.keys(useV3Store.getState().thinking["ch1"] ?? {}).sort()).toEqual(["emp_a", "emp_b"]);

    store.handleWsEvent({
      type: "agent_event",
      agent_id: "emp_b",
      agent_name: "问渠",
      event: "progress",
      payload: { channel_id: "ch1", stage: "正在检索资料" },
    });
    expect(useV3Store.getState().thinking["ch1"]["emp_b"].detail).toBe("正在检索资料");
    expect(useV3Store.getState().thinking["ch1"]["emp_a"].detail).toBe("正在理解与规划");

    store.handleWsEvent({
      type: "agent_event",
      agent_id: "emp_a",
      agent_name: "雅典娜",
      event: "agent_done",
      payload: { channel_id: "ch1" },
    });
    expect(Object.keys(useV3Store.getState().thinking["ch1"] ?? {})).toEqual(["emp_b"]);

    store.handleWsEvent({
      type: "agent_event",
      agent_id: "emp_b",
      agent_name: "问渠",
      event: "agent_done",
      payload: { channel_id: "ch1" },
    });
    expect(useV3Store.getState().thinking["ch1"]).toBeUndefined();
  });

  it("removes thinking agent when its message arrives", () => {
    const store = useV3Store.getState();
    store.handleWsEvent({
      type: "agent_event",
      agent_id: "emp_a",
      agent_name: "雅典娜",
      event: "thinking",
      payload: { channel_id: "ch1" },
    });
    store.handleWsEvent({
      type: "agent_event",
      agent_id: "emp_b",
      agent_name: "问渠",
      event: "thinking",
      payload: { channel_id: "ch1" },
    });
    store.handleWsEvent({
      type: "message",
      message: {
        id: "m1",
        channel_id: "ch1",
        sender_id: "emp_a",
        sender_type: "agent",
        sender_name: "雅典娜",
        content: "完成了",
        created_at: new Date().toISOString(),
      },
    });
    expect(Object.keys(useV3Store.getState().thinking["ch1"] ?? {})).toEqual(["emp_b"]);
  });

  it("restores pending approvals from GET /api/approvals on channel refresh", async () => {
    const originalFetch = globalThis.fetch;
    globalThis.fetch = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      const json = (body: unknown) =>
        new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } });
      if (url.startsWith("/api/approvals")) {
        return json({
          approvals: [
            {
              approval_id: "ap-restored",
              agent_id: "e1",
              agent_name: "赫尔墨斯",
              channel_id: "ch1",
              tool_name: "hermes chat",
              action_description: "执行任务",
              risk_level: "high",
              timeout_seconds: 120,
              created_at: Date.now() - 5000,
            },
          ],
        });
      }
      if (url.startsWith("/api/messages")) return json({ messages: [] });
      if (url.includes("/archives")) return json({ archives: [] });
      if (url.includes("/members")) return json({ members: [] });
      return json({ context_tokens: 0, context_limit: 100, nudge_enabled: false, nudge_interval: 300 });
    }) as unknown as typeof fetch;
    try {
      await useV3Store.getState().refreshChannelData("ch1");
      const pending = useV3Store.getState().approvalsByChannel["ch1"] ?? [];
      expect(pending).toHaveLength(1);
      expect(pending[0].approval_id).toBe("ap-restored");
      expect(pending[0].received_at).toBeGreaterThan(0);
    } finally {
      globalThis.fetch = originalFetch;
    }
  });
});
