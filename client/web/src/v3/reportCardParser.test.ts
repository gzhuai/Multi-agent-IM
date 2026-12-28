import { describe, expect, it } from "vitest";
import { parseReportCard, parseStageReport } from "./reportCardParser";

const SAMPLE = `@郜老师 本轮收尾如下：

【结项汇报】
完成：2026 年会汇报架构 v0.4 已完成并通过口径终审，可冻结出稿。
做了什么：
- 索菲娅整合 GAxiom 认知、资料检索与数据核对，产出 v0.1→v0.4
- GAxiom 对 6 个口径红灯终审，知识库检索员完成 19 页数字对账
- 雅典娜区域合计算错两次，已停用其该项结果
产出位置：
- /Users/gzhuai/Multi-agent-IM/server/agent-runtime/data/adapters/openclaw/.../work/v0.4.md（19 页讲稿）
- ~/WorkBuddy/spaces/2026_11_24_15-39-43/思客2026_年度分享_三板块_v4.pptx（主稿 27 页）
待你确认的口径/事项：
- 「写作平台」指哪个：① 写作业务线 ② P25 数字 AI 团队工作台 ③ 写作 AI 评语/面试系统
- 2026 年度总目标有没有书面数
待排版内容：
- P13 删除 +23.8% / +83.6% / 359.8
- 首屏速查把「6,000 惊喜」改为历史口径`;

describe("parseReportCard", () => {
  it("parses the standard 【结项汇报】 format into card sections", () => {
    const card = parseReportCard(SAMPLE);
    expect(card).not.toBeNull();
    expect(card!.done).toContain("v0.4 已完成");
    expect(card!.did).toHaveLength(3);
    expect(card!.did[0]).toContain("索菲娅整合");
    expect(card!.outputs).toHaveLength(2);
    expect(card!.outputs[0]).toContain("v0.4.md");
    expect(card!.confirmations).toHaveLength(2);
    expect(card!.confirmations[0]).toContain("写作平台");
    expect(card!.layout).toEqual(["P13 删除 +23.8% / +83.6% / 359.8", "首屏速查把「6,000 惊喜」改为历史口径"]);
  });

  it("tolerates bold labels, numbering, inline values and fenced blocks", () => {
    const text = `\`\`\`
【结项汇报】
**完成**：做完了
2. 做了什么：
- 一条步骤
产出位置：/tmp/out.md
**待你确认的口径/事项**：无
待排版内容：
无
\`\`\``;
    const card = parseReportCard(text);
    expect(card).not.toBeNull();
    expect(card!.done).toBe("做完了");
    expect(card!.did).toEqual(["一条步骤"]);
    expect(card!.outputs).toEqual(["/tmp/out.md"]);
    expect(card!.confirmations).toEqual(["无"]);
    expect(card!.layout).toEqual(["无"]);
  });

  it("joins continuation lines of a bullet", () => {
    const text = `【结项汇报】
完成：好了
做了什么：
- 第一行
  续行说明
产出位置：
- a.md
待你确认的口径/事项：
- 无
待排版内容：
- 无`;
    const card = parseReportCard(text);
    expect(card!.did).toEqual(["第一行 续行说明"]);
  });

  it("returns null for ordinary agent messages", () => {
    expect(parseReportCard("@GAxiom 请复核一下 4,386.65")).toBeNull();
    expect(parseReportCard("")).toBeNull();
    expect(parseReportCard("【结项汇报】")).toBeNull();
  });
});

const STAGE_SAMPLE = `郜老师，本轮阶段汇报如下：

【阶段汇报】
状态：待你确认 —— kb-deposit 技能 v1.0.0 已装好，还差三条口径确认
本轮进展：核对完 better-notes 原文与 kb-deposit 三份文件，拟写入清单已整理。
关键结论/证据：
- better-notes SKILL.md（v1.0.1，MIT）含「同号并列三层策略」
- 现行铁律 4 与「95+ 废弃留痕」冲突
下一步：
- 确认后一轮内改完 SKILL.md §2、§4 并记 CHANGELOG
需要你决定：
- ① 9x 废弃留痕是否替换现行「移 _archive」？建议：不替换，作为可选
- ② V 后缀写成 43-对比-V1 还是 43-对比 V1？`;

describe("parseStageReport", () => {
  it("parses the standard 【阶段汇报】 format into a card", () => {
    const card = parseStageReport(STAGE_SAMPLE);
    expect(card).not.toBeNull();
    expect(card!.status).toContain("待你确认");
    expect(card!.progress).toContain("核对完 better-notes");
    expect(card!.findings).toHaveLength(2);
    expect(card!.next).toEqual(["确认后一轮内改完 SKILL.md §2、§4 并记 CHANGELOG"]);
    expect(card!.decisions).toHaveLength(2);
    expect(card!.decisions[0]).toContain("9x 废弃留痕");
  });

  it("returns null for messages that are not stage reports", () => {
    expect(parseStageReport("普通回复")).toBeNull();
    expect(parseStageReport("【结项汇报】\n完成：xxx")).toBeNull();
    expect(parseStageReport("【阶段汇报】")).toBeNull();
  });
});
