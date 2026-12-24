import { describe, it, expect, beforeEach } from "vitest";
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
});
