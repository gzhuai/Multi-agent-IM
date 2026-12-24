// v3 龙虾办公室：上帝视角（三区状态 + 底部休闲队列 + 实时动态 + 运维入口）

import { Icon } from "./icons";
import { PlatformBadge, avatarEmoji, avatarGrad, fmtTime } from "./ui";
import { useV3Store } from "./store";
import type { Employee } from "./types";

interface Props {
  onOpenConfig: () => void;
  onOpenModels: () => void;
  onOpenChannels: () => void;
  onOpenProfile: (empId: string) => void;
}

interface ZoneProps {
  title: string;
  icon: string;
  desc: string;
  list: Employee[];
  cls: "working" | "chatting";
  activityOf: (emp: Employee) => string;
  onOpenProfile: (empId: string) => void;
}

function Zone({ title, icon, desc, list, cls, activityOf, onOpenProfile }: ZoneProps) {
  return (
    <div className={`zone ${cls}`}>
      <div className="zone-head">
        <div className="zone-title">
          <span className="zi">
            <Icon name={icon} />
          </span>
          {title} <span style={{ color: "var(--muted)", fontWeight: 600, fontSize: 11.5 }}>{list.length}</span>
        </div>
        <div className="zone-desc">{desc}</div>
      </div>
      {list.length === 0 ? (
        <div className="empty-hint">暂时没有人在这个区域</div>
      ) : (
        <div className={`zone-cards ${cls === "working" ? "big" : ""}`}>
          {list.map((emp, idx) => {
            const top = cls === "working" && idx === 0;
            return (
              <div
                key={emp.id}
                className={`emp-mini ${cls} ${top ? "top-busy" : ""}`}
                onClick={() => onOpenProfile(emp.id)}
                style={{ cursor: "pointer" }}
              >
                <div className="emp-avatar-wrap">
                  <span className="em-ring" />
                  <span className="em-avatar" style={{ background: avatarGrad(emp) }}>
                    {avatarEmoji(emp)}
                  </span>
                </div>
                <div className="em-body">
                  <div className="em-name">
                    {emp.name}
                    {top ? <span className="busy-flag">🔥 最忙</span> : null}
                    <span className="em-role">{emp.role}</span>
                  </div>
                  <div className="em-act">{activityOf(emp)}</div>
                </div>
                <span className="em-wave">
                  <i />
                  <i />
                  <i />
                </span>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}

export function OfficeView({ onOpenConfig, onOpenModels, onOpenChannels, onOpenProfile }: Props) {
  const { employees, agentActivity, feed, channels, settingsByChannel, restartGateway } = useV3Store();

  const backendState = (status?: string): string => {
    const v = (status || "").toLowerCase();
    if (v === "thinking" || v === "waiting") return "thinking";
    if (v === "working") return "working";
    if (v === "offline") return "offline";
    return "idle";
  };
  const stateOf = (emp: Employee): string => agentActivity[emp.id]?.state || backendState(emp.status);
  const working = employees
    .filter((e) => ["thinking", "working"].includes(stateOf(e)))
    .sort((a, b) => (agentActivity[b.id]?.at || 0) - (agentActivity[a.id]?.at || 0));
  const chatting = employees.filter((e) => stateOf(e) === "conversation");
  const idle = employees.filter((e) => !working.includes(e) && !chatting.includes(e));
  const online = employees.filter((e) => !!e.placement && e.placement.status !== "offline").length;

  const stats = [
    { cls: "working", label: "在线员工", value: online, sub: "已安置就绪", icon: "users" },
    { cls: "thinking", label: "工作中", value: working.length, sub: "后台执行 / 思考", icon: "cpu" },
    { cls: "chatting", label: "对话中", value: chatting.length, sub: "正在频道里回复", icon: "message" },
    { cls: "idle", label: "休息中", value: idle.length, sub: "底部排队待命", icon: "coffee" },
  ];

  const activityOf = (emp: Employee): string => {
    const st = stateOf(emp);
    if (st === "thinking") return "思考中…";
    if (st === "working") return "调用工具 / 执行中…";
    if (st === "conversation") return "正在回复消息";
    return "空闲待命";
  };

  return (
    <section className="main panel office-main" id="main-panel">
      <div id="office-content">
        <div className="view office-view">
          <div className="view-head">
            <div>
              <div className="view-kicker">龙虾办公室 · Office</div>
              <h1 className="view-title">上帝视角</h1>
              <div className="view-sub">
                谁在思考、谁在调工具、谁在休息 —— 一眼看清。刚从 Adapter Host 收到 thinking / tool / done 事件的员工会出现在对应区域。
              </div>
            </div>
            <div className="view-actions">
              <button className="btn btn-soft" onClick={onOpenConfig}>
                <Icon name="edit" /> 编辑核心配置
              </button>
              <button className="btn btn-primary" onClick={() => void restartGateway()}>
                <Icon name="reset" /> 重启网关
              </button>
            </div>
          </div>

          <div className="office-stats">
            {stats.map((s) => (
              <div key={s.label} className={`stat-tile ${s.cls}`}>
                <div className="st-glow" />
                <div className="st-label">{s.label}</div>
                <div className="st-value">{s.value}</div>
                <div className="st-sub">{s.sub}</div>
              </div>
            ))}
          </div>

          <div className="office-layout">
            <div className="office-zones">
              <Zone
                title="办公区"
                icon="office"
                desc="在后台干活：刚开始忙的排在最前"
                list={working}
                cls="working"
                activityOf={activityOf}
                onOpenProfile={onOpenProfile}
              />
              <Zone
                title="对话区"
                icon="message"
                desc="刚回复完消息，正在频道里和你对话"
                list={chatting}
                cls="chatting"
                activityOf={activityOf}
                onOpenProfile={onOpenProfile}
              />
            </div>

            <div className="office-side">
              <div className="card feed-card" style={{ marginTop: 0 }}>
                <div className="card-title">
                  <Icon name="zap" /> 实时动态
                </div>
                <div className="feed-list">
                  {feed.length === 0 ? (
                    <div className="meter-hint">暂无动态。接入 Adapter Host 事件（Redis → WS）后会实时出现。</div>
                  ) : (
                    feed.map((f) => (
                      <div key={f.id} className="feed-item">
                        <span className="ft">{fmtTime(new Date(f.ts).toISOString())}</span>
                        <span className={`fdot ${f.tone || ""}`} />
                        <span>{f.text}</span>
                      </div>
                    ))
                  )}
                </div>
              </div>
              <div className="card">
                <div className="card-title">
                  <Icon name="cpu" /> 运维控制
                </div>
                <div className="ops-grid">
                  <button className="ops-btn" onClick={() => void restartGateway()}>
                    <Icon name="reset" /> 重启网关
                  </button>
                  <button className="ops-btn" onClick={onOpenConfig}>
                    <Icon name="edit" /> 核心配置
                  </button>
                  <button className="ops-btn" onClick={onOpenModels}>
                    <Icon name="layers" /> 模型配置
                  </button>
                  <button className="ops-btn" onClick={onOpenChannels}>
                    <Icon name="share" /> 渠道配置
                  </button>
                </div>
                <div className="meter-hint" style={{ marginTop: 9 }}>
                  配置版本自动保存 + 格式校验；改错可回溯。
                </div>
              </div>
              <div className="card">
                <div className="card-title">
                  <Icon name="clock" /> 定时任务 · 督促巡检
                </div>
                {channels.filter((c) => settingsByChannel[c.id]?.nudge_enabled).length === 0 ? (
                  <div className="meter-hint">暂无项目组开启督促巡检（在频道右上角开启督促开关）。</div>
                ) : (
                  channels
                    .filter((c) => settingsByChannel[c.id]?.nudge_enabled)
                    .map((c) => {
                      const st = settingsByChannel[c.id];
                      const iv = st?.nudge_interval ?? 30;
                      return (
                        <div key={c.id} className="cron-item">
                          <span className="cron-time">每 {iv < 60 ? `${iv}秒` : `${iv / 60}分钟`}</span>
                          {c.name} · 只唤醒群主（已巡检 {st?.nudge_checks ?? 0} 次
                          {st?.nudge_last_run ? ` · 上次 ${fmtTime(st.nudge_last_run)}` : ""}）
                        </div>
                      );
                    })
                )}
                <div className="cron-item">
                  <span className="cron-time">每 1s</span>im-core 督促定时器 tick
                </div>
              </div>
            </div>
          </div>
        </div>

        <div className="idle-dock">
          <div className="idle-head">
            <div className="zone-title">
              <span className="zi">
                <Icon name="coffee" />
              </span>
              休闲区 <span className="idle-count">{idle.length} 位排队休息中</span>
            </div>
            <div className="idle-tip">有人开始工作就会自动「升上去」置顶 · 越忙越靠前</div>
          </div>
          <div className="idle-queue">
            {idle.length === 0 ? (
              <span className="empty-hint">大家都在忙 ✨</span>
            ) : (
              idle.map((emp) => (
                <div key={emp.id} className="idle-chip">
                  <span className="ic-avatar" style={{ background: avatarGrad(emp) }}>
                    {avatarEmoji(emp)}
                  </span>
                  <span className="ic-name">{emp.name}</span>
                  <span className="ic-role">
                    {emp.role} · <PlatformBadge platform={emp.platform} />
                  </span>
                </div>
              ))
            )}
          </div>
        </div>
      </div>
    </section>
  );
}
