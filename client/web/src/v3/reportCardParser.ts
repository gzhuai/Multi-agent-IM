// 结项汇报卡片解析：从员工回复的正文里识别【结项汇报】固定格式，拆成结构化字段。
// 约定格式（见 adapters/base.py wrapup_report_hint 与 im-core wrapUpPromptText）：
//
//   【结项汇报】
//   完成：<一句话>
//   做了什么：
//   - <步骤/分工/修订>
//   产出位置：
//   - <文件路径或链接>（说明）
//   待你确认的口径/事项：
//   - <需要人类拍板的问题；没有写「无」>
//   待排版内容：
//   - <需要人类排版/上屏的内容；没有写「无」>

export interface ReportCardData {
  done: string;
  did: string[];
  outputs: string[];
  confirmations: string[];
  layout: string[];
}

export type ReportSectionKey = "done" | "did" | "outputs" | "confirmations" | "layout";

const SECTION_RULES: { key: ReportSectionKey; keywords: string[] }[] = [
  { key: "done", keywords: ["完成了什么", "完成情况", "完成"] },
  { key: "did", keywords: ["做了什么", "做了哪些", "做了哪些事", "关键动作", "过程"] },
  { key: "outputs", keywords: ["产出位置", "交付位置", "出品位置", "交付物", "产出"] },
  {
    key: "confirmations",
    keywords: [
      "待你确认的口径/事项",
      "待确认的口径/事项",
      "待你确认的口径或事项",
      "待确认的口径或事项",
      "待确认口径/事项",
      "待确认口径或事项",
      "待你确认",
      "待确认",
    ],
  },
  { key: "layout", keywords: ["待排版内容", "需要排版的内容", "排版内容", "待排版"] },
];

function stripLine(raw: string): string {
  let s = raw.trim();
  s = s.replace(/^>\s*/, "");
  s = s.replace(/^#{1,6}\s*/, "");
  s = s.replace(/^(?:[-*•·]\s+)/, "");
  s = s.replace(/^\d+[.、)）]\s*/, "");
  // 去掉整行包裹的 ** / __（如 **完成**：xxx）
  s = s.replace(/^\*\*(.+?)\*\*\s*(?=[：:]|$)/, "$1");
  s = s.replace(/^__(.+?)__\s*(?=[：:]|$)/, "$1");
  return s.trim();
}

function matchSection(stripped: string): { key: ReportSectionKey; rest: string } | null {
  let label = stripped;
  let rest = "";
  const idx = stripped.search(/[：:]/);
  if (idx >= 0) {
    label = stripped.slice(0, idx);
    rest = stripped.slice(idx + 1).trim();
  }
  label = label.replace(/\s+/g, "").replace(/[（(][^）)]*[）)]\s*$/, "");
  for (const rule of SECTION_RULES) {
    for (const kw of rule.keywords) {
      if (label === kw) {
        return { key: rule.key, rest };
      }
    }
  }
  return null;
}

function hasMarker(content: string): boolean {
  return /【\s*结项汇报\s*】/.test(content);
}

// ── 阶段汇报（任务未完成 / 待确认 / 被打断时的固定格式）────────────────────────

export interface StageReportData {
  status: string;
  progress: string;
  findings: string[];
  next: string[];
  decisions: string[];
}

type StageSectionKey = "status" | "progress" | "findings" | "next" | "decisions";

const STAGE_SECTION_RULES: { key: StageSectionKey; keywords: string[] }[] = [
  { key: "status", keywords: ["状态"] },
  { key: "progress", keywords: ["本轮进展", "进展", "本轮产出", "本轮结果"] },
  {
    key: "findings",
    keywords: ["关键结论/证据", "关键结论/发现", "关键结论", "结论/证据", "关键发现", "结论", "证据"],
  },
  { key: "next", keywords: ["下一步计划", "下一步行动", "下一步", "接下来"] },
  {
    key: "decisions",
    keywords: ["需要你决定", "需要您决定", "需要你拍板", "需要您拍板", "待你确认", "待你决定", "待确认"],
  },
];

function matchRule<K extends string>(
  stripped: string,
  rules: { key: K; keywords: string[] }[],
): { key: K; rest: string } | null {
  let label = stripped;
  let rest = "";
  const idx = stripped.search(/[：:]/);
  if (idx >= 0) {
    label = stripped.slice(0, idx);
    rest = stripped.slice(idx + 1).trim();
  }
  label = label.replace(/\s+/g, "").replace(/[（(][^）)]*[）)]\s*$/, "");
  for (const rule of rules) {
    for (const kw of rule.keywords) {
      if (label === kw) return { key: rule.key, rest };
    }
  }
  return null;
}

export function parseStageReport(content: string): StageReportData | null {
  if (!content || !/【\s*阶段汇报\s*】/.test(content)) return null;
  const start = content.search(/【\s*阶段汇报\s*】/);
  let body = content.slice(start).replace(/^\s*【\s*阶段汇报\s*】/, "");
  body = body.replace(/^```[a-zA-Z]*\s*/, "").replace(/\n?```\s*$/, "");

  const data: StageReportData = { status: "", progress: "", findings: [], next: [], decisions: [] };
  let cur: StageSectionKey | null = null;
  let sawSection = false;

  const push = (key: StageSectionKey, text: string) => {
    const t = text.replace(/^(?:[-*•·]\s+)/, "").trim();
    if (!t) return;
    if (key === "status") {
      data.status = data.status ? `${data.status} ${t}` : t;
    } else if (key === "progress") {
      data.progress = data.progress ? `${data.progress} ${t}` : t;
    } else {
      data[key].push(t);
    }
  };

  for (const raw of body.split(/\r?\n/)) {
    if (!raw.trim()) continue;
    if (/【\s*阶段汇报\s*】/.test(raw)) continue;
    const bullet = /^\s*(?:[-*•·]|\d+[.、)）])\s+/.test(raw);
    const stripped = stripLine(raw);
    if (!stripped) continue;
    const sec = matchRule(stripped, STAGE_SECTION_RULES);
    if (sec) {
      cur = sec.key;
      sawSection = true;
      if (sec.rest) push(cur, sec.rest);
      continue;
    }
    if (!cur) continue;
    if (!bullet && cur !== "status" && cur !== "progress" && data[cur].length > 0) {
      data[cur][data[cur].length - 1] += ` ${stripped}`;
      continue;
    }
    push(cur, stripped);
  }

  if (!sawSection) return null;
  if (!data.status && !data.progress && !data.findings.length && !data.next.length && !data.decisions.length) {
    return null;
  }
  return data;
}

export function parseReportCard(content: string): ReportCardData | null {
  if (!content || !hasMarker(content)) return null;
  const start = content.search(/【\s*结项汇报\s*】/);
  let body = content.slice(start).replace(/^\s*【\s*结项汇报\s*】/, "");
  // 若回复把报告包在代码块里，去掉围栏
  body = body.replace(/^```[a-zA-Z]*\s*/, "").replace(/\n?```\s*$/, "");

  const data: ReportCardData = { done: "", did: [], outputs: [], confirmations: [], layout: [] };
  let cur: ReportSectionKey | null = null;
  let sawSection = false;

  const push = (key: ReportSectionKey, text: string) => {
    const t = text.replace(/^(?:[-*•·]\s+)/, "").trim();
    if (!t) return;
    if (key === "done") {
      data.done = data.done ? `${data.done} ${t}` : t;
    } else {
      data[key].push(t);
    }
  };

  for (const raw of body.split(/\r?\n/)) {
    if (!raw.trim()) continue;
    if (hasMarker(raw)) continue;
    const bullet = /^\s*(?:[-*•·]|\d+[.、)）])\s+/.test(raw);
    const stripped = stripLine(raw);
    if (!stripped) continue;
    const sec = matchSection(stripped);
    if (sec) {
      cur = sec.key;
      sawSection = true;
      if (sec.rest) push(cur, sec.rest);
      continue;
    }
    if (!cur) continue;
    if (!bullet && cur !== "done" && data[cur].length > 0) {
      data[cur][data[cur].length - 1] += ` ${stripped}`;
      continue;
    }
    push(cur, stripped);
  }

  if (!sawSection) return null;
  if (!data.done && data.did.length === 0 && data.outputs.length === 0 && data.confirmations.length === 0 && data.layout.length === 0) {
    return null;
  }
  return data;
}
