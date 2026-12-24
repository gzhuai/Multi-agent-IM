import { describe, it, expect } from "vitest";
import { channelPreview } from "./preview";
import type { Channel, Employee } from "./types";

const emps: Employee[] = [
  { id: "e1", name: "辛西亚", role: "项目经理", platform: "local_dev" },
];

describe("channelPreview", () => {
  it("uses loaded messages first", () => {
    const ch: Channel = { id: "c1", name: "g", type: "group", last_message: "旧消息", last_message_sender_type: "agent", last_message_sender_id: "e1" };
    expect(channelPreview(ch, emps, [{ id: "m1", channel_id: "c1", sender_id: "e1", sender_type: "agent", sender_name: "辛西亚", content: "新消息" }])).toBe("辛西亚：新消息");
  });
  it("falls back to last_message from channel list (agent name resolved)", () => {
    const ch: Channel = { id: "c1", name: "g", type: "direct", last_message: "收到", last_message_sender_type: "agent", last_message_sender_id: "e1" };
    expect(channelPreview(ch, emps, [])).toBe("辛西亚：收到");
  });
  it("shows 你 for human last message and placeholder when empty", () => {
    const ch: Channel = { id: "c1", name: "g", type: "group", last_message: "大家好", last_message_sender_type: "human" };
    expect(channelPreview(ch, emps, [])).toBe("你：大家好");
    expect(channelPreview({ id: "c2", name: "d", type: "direct" }, emps, [])).toBe("私聊 · 直接对话");
    expect(channelPreview({ id: "c3", name: "g", type: "group" }, emps, [])).toBe("暂无消息");
  });
});
