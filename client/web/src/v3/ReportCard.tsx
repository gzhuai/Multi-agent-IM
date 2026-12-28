// 结项汇报卡片：员工回复里出现【结项汇报】格式时，在消息气泡里渲染成结构化汇报卡片。

import { copyText } from "./format";
import { useV3Store } from "./store";
import type { ReportCardData, StageReportData } from "./reportCardParser";

function ListSection({
  title,
  items,
  tone,
  copyable,
}: {
  title: string;
  items: string[];
  tone?: "warn" | "ok";
  copyable?: boolean;
}) {
  if (!items.length) return null;
  const onlyNone = items.every((t) => /^(无|暂无|没有|（无）|无。|none|-)$/i.test(t.trim()));
  return (
    <div className={`rc-sec ${tone ?? ""}`}>
      <div className="rc-sec-title">{title}</div>
      {onlyNone ? (
        <div className="rc-none">{items[0]}</div>
      ) : (
        <ul className="rc-list">
          {items.map((t, i) => (
            <li key={i}>
              <span className="rc-item-text">{t}</span>
              {copyable ? (
                <button
                  className="rc-copy"
                  title="复制这一项"
                  onClick={(e) => {
                    e.stopPropagation();
                    void copyText(t).then((ok) => {
                      useV3Store.getState().showToast(ok ? "已复制" : "复制失败");
                    });
                  }}
                >
                  复制
                </button>
              ) : null}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

export function ReportCard({ data }: { data: ReportCardData }) {
  return (
    <div className="report-card">
      <div className="rc-head">
        <span className="rc-badge">🧾 结项汇报</span>
      </div>
      {data.done ? (
        <div className="rc-done">
          <span className="rc-done-label">完成</span>
          <span className="rc-done-text">{data.done}</span>
        </div>
      ) : null}
      <ListSection title="做了什么" items={data.did} />
      <ListSection title="产出位置" items={data.outputs} copyable />
      <ListSection title="待你确认的口径 / 事项" items={data.confirmations} tone="warn" />
      <ListSection title="待排版内容" items={data.layout} tone="ok" />
    </div>
  );
}

function stageTone(status: string): string {
  const s = status || "";
  if (/已完成|完成|通过|已交付/.test(s)) return "ok";
  if (/卡住|失败|阻塞|受阻/.test(s)) return "bad";
  if (/待你确认|待确认|待你决定|需要你|需要您/.test(s)) return "warn";
  return "info";
}

export function StageReportCard({ data }: { data: StageReportData }) {
  const tone = stageTone(data.status);
  return (
    <div className="report-card stage-card">
      <div className="rc-head">
        <span className="rc-badge stage-badge">📋 阶段汇报</span>
        {data.status ? <span className={`stage-status ${tone}`}>{data.status}</span> : null}
      </div>
      {data.progress ? (
        <div className="rc-done">
          <span className="rc-done-label">进展</span>
          <span className="rc-done-text">{data.progress}</span>
        </div>
      ) : null}
      <ListSection title="关键结论 / 证据" items={data.findings} />
      <ListSection title="下一步" items={data.next} />
      <ListSection title="需要你决定" items={data.decisions} tone="warn" />
    </div>
  );
}
