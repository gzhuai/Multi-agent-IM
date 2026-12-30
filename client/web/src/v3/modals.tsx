// v3 弹窗集合：身份名片 / 新建员工三步向导 / 新建项目组 / 核心配置 / 模型模板 / 归档预览

import { useEffect, useState } from "react";
import type { CSSProperties, ReactNode } from "react";
import { Icon } from "./icons";
import { PlatformBadge, avatarEmoji, avatarGrad, errMsg } from "./ui";
import { Markdown } from "./Markdown";
import { useV3Store } from "./store";
import { api, errText } from "./api";
import { platformInfo } from "./types";
import type { Archive, ChannelDocument, CoreConfigVersion, Employee } from "./types";

// ── 通用外壳 ─────────────────────────────────────────────────────────────────

function Overlay({ children, onClose, narrow = true }: { children: ReactNode; onClose: () => void; narrow?: boolean }) {
  return (
    <div
      className="overlay"
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div className={`modal ${narrow ? "narrow" : ""}`} role="dialog" aria-modal="true">
        {children}
      </div>
    </div>
  );
}

function ModalHead({
  icon,
  title,
  sub,
  onClose,
}: {
  icon: string;
  title: string;
  sub?: string;
  onClose: () => void;
}) {
  return (
    <div className="modal-head">
      <div className="mh-icon">
        <Icon name={icon} />
      </div>
      <div>
        <div className="modal-title">{title}</div>
        {sub ? <div className="modal-sub">{sub}</div> : null}
      </div>
      <button className="modal-close" onClick={onClose} aria-label="关闭">
        <Icon name="x" />
      </button>
    </div>
  );
}

// ── 身份名片 ─────────────────────────────────────────────────────────────────

export function ProfileModal({
  empId,
  onClose,
}: {
  empId: string;
  onClose: () => void;
}) {
  const store = useV3Store();
  const emp = store.employees.find((e) => e.id === empId) || null;
  const [busy, setBusy] = useState(false);
  if (!emp) return null;

  const p = emp.placement;
  const pl = platformInfo(emp.platform);

  const onRedeploy = async () => {
    setBusy(true);
    try {
      await api.employees.redeploy(emp.id);
      await store.refreshEmployees();
      store.showToast(`${emp.name} 已重新安置`);
      store.pushFeed(`${emp.name} 已重新安置到 ${pl.name}`, "warn");
    } catch (e) {
      store.showToast(`重新安置失败：${errText(e)}`);
    } finally {
      setBusy(false);
    }
  };

  const onOffline = async () => {
    if (!window.confirm(`下线 ${emp.name}？外部平台上的数据不会删除。`)) return;
    setBusy(true);
    try {
      await api.employees.offline(emp.id);
      await store.refreshEmployees();
      store.showToast(`${emp.name} 已下线`);
      onClose();
    } catch (e) {
      store.showToast(`下线失败：${errText(e)}`);
    } finally {
      setBusy(false);
    }
  };

  return (
    <Overlay onClose={onClose}>
      <ModalHead icon="users" title="身份名片" sub="身份在平台，大脑与记忆住在外部" onClose={onClose} />
      <div className="modal-body">
        <div className="profile-cover" style={{ background: avatarGrad(emp) }} />
        <div className="profile-head">
          <div className="profile-avatar" style={{ background: avatarGrad(emp) }}>
            {avatarEmoji(emp)}
          </div>
          <div className="profile-name-wrap">
            <div className="profile-name">
              {emp.name} <PlatformBadge platform={emp.platform} />
              {emp.is_real_worker ? <span className="real-badge">真实 CLI</span> : null}
            </div>
            <div className="profile-role">
              {emp.role}
              {emp.team ? ` · ${emp.team}` : ""}
            </div>
          </div>
        </div>

        <div className="emp-tags" style={{ marginTop: 10 }}>
          {(emp.tags || []).map((t, i) => (
            <span key={i} className="tag">
              {t}
            </span>
          ))}
        </div>

        <div className="info-grid">
          <div className="info-cell">
            <div className="k">安置平台</div>
            <div className="v">
              {pl.emoji} {pl.name}
            </div>
          </div>
          <div className="info-cell">
            <div className="k">模型</div>
            <div className="v">{emp.model || "—"}</div>
          </div>
          <div className="info-cell">
            <div className="k">安置端点</div>
            <div className="v mono">{p?.endpoint || "（未安置）"}</div>
          </div>
          <div className="info-cell">
            <div className="k">工作目录</div>
            <div className="v mono">{p?.workspace || "—"}</div>
          </div>
          <div className="info-cell">
            <div className="k">已挂渠道</div>
            <div className="v">{(p?.channels || ["内部 IM"]).join(" · ")}</div>
          </div>
          <div className="info-cell">
            <div className="k">安置状态</div>
            <div className="v">{p?.status || "—"}</div>
          </div>
        </div>

        {emp.soul ? (
          <div className="field">
            <label>灵魂设定</label>
            <div className="card" style={{ marginTop: 0 }}>
              <div className="ann-card-body">{emp.soul}</div>
            </div>
          </div>
        ) : null}

        <div className="field">
          <label>
            角色配置文档 <span className="hint">安置时写入外部平台</span>
          </label>
          <div className="doc-checks">
            {emp.role_docs && emp.role_docs.length > 0 ? (
              emp.role_docs.map((d) => (
                <div key={d} className="doc-check">
                  <span className="dc-ico">
                    <Icon name="file" />
                  </span>
                  <span className="dc-name">{d}</span>
                  <span className="dc-desc">已注入</span>
                </div>
              ))
            ) : (
              <div className="side-panel-tip">暂无角色文档</div>
            )}
          </div>
        </div>
      </div>
      <div className="modal-foot">
        <div className="grow">{p ? "已安置 · 可重新安置或下线" : "尚未安置"}</div>
        <button className="btn btn-danger-soft" disabled={busy} onClick={() => void onOffline()}>
          下线
        </button>
        <button className="btn btn-soft" disabled={busy} onClick={() => void onRedeploy()}>
          重新安置
        </button>
        <button className="btn btn-primary" onClick={onClose}>
          关闭
        </button>
      </div>
    </Overlay>
  );
}

// ── 新建员工（三步向导） ──────────────────────────────────────────────────────

const AVATARS: Array<{ emoji: string; bg: string }> = [
  { emoji: "🦞", bg: "linear-gradient(135deg,#FF7A4A,#FFB03A)" },
  { emoji: "🔮", bg: "linear-gradient(135deg,#7C3AED,#E040FB)" },
  { emoji: "🧠", bg: "linear-gradient(135deg,#4F46E5,#7C3AED)" },
  { emoji: "🎨", bg: "linear-gradient(135deg,#FF5F9E,#FF9A3D)" },
  { emoji: "📣", bg: "linear-gradient(135deg,#FF9A3D,#FFC24B)" },
  { emoji: "🛠", bg: "linear-gradient(135deg,#00C2A8,#0EA5E9)" },
  { emoji: "🧭", bg: "linear-gradient(135deg,#0EA5E9,#6366F1)" },
  { emoji: "⚡", bg: "linear-gradient(135deg,#00C896,#0EA5E9)" },
  { emoji: "🚀", bg: "linear-gradient(135deg,#FF5F7E,#A855F7)" },
  { emoji: "💡", bg: "linear-gradient(135deg,#FFC24B,#FF7A4A)" },
  { emoji: "🗂", bg: "linear-gradient(135deg,#6366F1,#0EA5E9)" },
  { emoji: "🪄", bg: "linear-gradient(135deg,#A855F7,#FF5F9E)" },
];

const PLATFORM_CARDS: Array<{ key: string; color: string; grad: string; desc: string }> = [
  { key: "openclaw", color: "#FF7A4A", grad: "linear-gradient(135deg,#FF7A4A,#FFB03A)", desc: "管理型 / 通用型 AI 员工 · 本机 openclaw CLI（真实执行，需审批）" },
  { key: "hermes", color: "#8B5CF6", grad: "linear-gradient(135deg,#7C3AED,#E040FB)", desc: "专家型 AI 员工 · 本机 hermes CLI（真实执行，需审批）" },
  { key: "local_dev", color: "#2E6BFF", grad: "linear-gradient(135deg,#2E6BFF,#6D5CFF)", desc: "本地调试实例 · DeepSeek 驱动，OpenClaw 未装时先用它" },
  { key: "claude_code", color: "#00C2A8", grad: "linear-gradient(135deg,#00C896,#0EA5E9)", desc: "真实执行工人 · 本机 claude CLI" },
  { key: "codex", color: "#10A37F", grad: "linear-gradient(135deg,#10A37F,#0EA5E9)", desc: "代码执行工人 · 本机 codex CLI（需审批）" },
  { key: "deepseek_harness", color: "#4D6BFE", grad: "linear-gradient(135deg,#4D6BFE,#0EA5E9)", desc: "调研/分析工人 · 本机 DeepSeek Harness CLI（headless，需审批）" },
];

const TEAMS = ["设计团队", "产品", "技术", "市场", "项目管理", "总经办"];

export function WizardModal({
  onClose,
  channelId,
  onCreatedProfile,
}: {
  onClose: () => void;
  channelId: string | null;
  onCreatedProfile: (empId: string) => void;
}) {
  const store = useV3Store();
  const modelTemplates = store.templates.filter((t) => t.kind === "model");

  const [step, setStep] = useState(1);
  const [avatarIdx, setAvatarIdx] = useState(3);
  const [name, setName] = useState("");
  const [role, setRole] = useState("");
  const [team, setTeam] = useState(TEAMS[0]);
  const [persona, setPersona] = useState("");
  const [platform, setPlatform] = useState("local_dev");
  const [modelTpl, setModelTpl] = useState(modelTemplates[0]?.id ?? "");
  const [feishu, setFeishu] = useState(false);
  const [dingtalk, setDingtalk] = useState(false);
  const [workspace, setWorkspace] = useState("");
  const [docRole, setDocRole] = useState(true);
  const [docSop, setDocSop] = useState(true);
  const [docKnowledge, setDocKnowledge] = useState(false);
  const [soul, setSoul] = useState("");
  const [busy, setBusy] = useState(false);
  const [created, setCreated] = useState<Employee | null>(null);

  const plInfo = platformInfo(platform);

  const submit = async () => {
    if (!name.trim()) {
      store.showToast("请填写昵称");
      setStep(1);
      return;
    }
    setBusy(true);
    try {
      const docs: string[] = [];
      if (docRole) docs.push("角色设定.md");
      if (docSop) docs.push("工作方式与SOP.md");
      if (docKnowledge) docs.push("领域知识库.md");
      const channelList = ["内部 IM", ...(feishu ? ["飞书"] : []), ...(dingtalk ? ["钉钉"] : [])];
      const emp = await api.employees.create({
        name: name.trim(),
        role: role.trim() || "专员",
        team,
        platform,
        soul: soul.trim() || persona.trim(),
        avatar_emoji: AVATARS[avatarIdx].emoji,
        tags: [team, role.trim()].filter(Boolean),
        role_docs: docs,
        placement: {
          channels: channelList,
          model_template_id: modelTpl || undefined,
          workspace: ["claude_code", "hermes", "openclaw", "codex", "deepseek_harness"].includes(platform) ? workspace.trim() || undefined : undefined,
        },
        channel_id: channelId || undefined,
      });
      setCreated(emp);
      await store.refreshEmployees();
      if (channelId) await store.refreshChannelData(channelId);
      store.showToast(`${emp.name} 已创建并安置到 ${plInfo.name}`);
      store.pushFeed(`新员工 ${emp.name} 已安置 → ${plInfo.name}`, "ok");
    } catch (e) {
      const msg = errText(e);
      if (msg.includes("unavailable") || msg.includes("未安装")) {
        store.showToast(`安置平台不可用：${msg}（可改选 local_dev）`);
      } else {
        store.showToast(`创建失败：${msg}`);
      }
    } finally {
      setBusy(false);
    }
  };

  // 成功页
  if (created) {
    return (
      <Overlay onClose={onClose} narrow={false}>
        <ModalHead icon="sparkles" title="安置完成" sub="从身份到安置记录，一条线打通" onClose={onClose} />
        <div className="modal-body">
          <div className="success-screen">
            <div className="success-orb" style={{ background: avatarGrad(created) }}>
              {avatarEmoji(created)}
            </div>
            <div className="success-title">{created.name} 已入职 🎉</div>
            <div className="success-sub">
              已安置到 {plInfo.name} · {created.role}
              {channelId ? "，并已加入当前项目组" : ""}
            </div>
            <div className="info-grid">
              <div className="info-cell">
                <div className="k">安置端点</div>
                <div className="v mono">{created.placement?.endpoint || "—"}</div>
              </div>
              <div className="info-cell">
                <div className="k">模型</div>
                <div className="v">{created.model || "—"}</div>
              </div>
              <div className="info-cell">
                <div className="k">角色文档</div>
                <div className="v">{(created.role_docs || []).join(" / ") || "—"}</div>
              </div>
              <div className="info-cell">
                <div className="k">渠道</div>
                <div className="v">{(created.placement?.channels || ["内部 IM"]).join(" · ")}</div>
              </div>
            </div>
          </div>
        </div>
        <div className="modal-foot">
          <div className="grow">下一步：去项目组里 @{created.name} 派个活。</div>
          <button className="btn btn-soft" onClick={() => onCreatedProfile(created.id)}>
            <Icon name="users" /> 查看名片
          </button>
          <button className="btn btn-primary" onClick={onClose}>
            <Icon name="check" /> 完成
          </button>
        </div>
      </Overlay>
    );
  }

  return (
    <Overlay onClose={onClose} narrow={false}>
      <ModalHead
        icon="plus"
        title="新建数字员工"
        sub="创建身份 → 安置到 OpenClaw / Hermes / local_dev / Claude Code"
        onClose={onClose}
      />
      <div className="wizard-steps">
        {(
          [
            ["填身份", 1],
            ["选安置", 2],
            ["角色配置", 3],
          ] as Array<[string, number]>
        ).map(([label, n], i) => (
          <span key={n} style={{ display: "contents" }}>
            {i > 0 ? <div className={`w-line ${step > i ? "done" : ""}`} /> : null}
            <div className={`w-step ${step === n ? "active" : step > n ? "done" : ""}`}>
              <span className="w-dot">{step > n ? "✓" : n}</span>
              {label}
            </div>
          </span>
        ))}
      </div>
      <div className="modal-body">
        {step === 1 ? (
          <>
            <div className="field">
              <label>
                头像 <span className="hint">挑一个你心目中的员工形象</span>
              </label>
              <div className="avatar-picker">
                {AVATARS.map((a, i) => (
                  <div
                    key={i}
                    className={`avatar-opt ${avatarIdx === i ? "sel" : ""}`}
                    style={{ background: a.bg }}
                    onClick={() => setAvatarIdx(i)}
                  >
                    {a.emoji}
                  </div>
                ))}
              </div>
            </div>
            <div className="row2">
              <div className="field">
                <label>昵称</label>
                <input className="input" placeholder="例如：莉莉" value={name} onChange={(e) => setName(e.target.value)} />
              </div>
              <div className="field">
                <label>岗位</label>
                <input className="input" placeholder="例如：视觉设计师" value={role} onChange={(e) => setRole(e.target.value)} />
              </div>
            </div>
            <div className="row2">
              <div className="field">
                <label>职能 / 团队</label>
                <select className="select" value={team} onChange={(e) => setTeam(e.target.value)}>
                  {TEAMS.map((t) => (
                    <option key={t}>{t}</option>
                  ))}
                </select>
              </div>
              <div className="field">
                <label>
                  人格一句话 <span className="hint">会写进角色设定</span>
                </label>
                <input
                  className="input"
                  placeholder="严谨、直接、先给结论"
                  value={persona}
                  onChange={(e) => setPersona(e.target.value)}
                />
              </div>
            </div>
            <div className="side-panel-tip" style={{ marginTop: 10 }}>
              把 AI 真正当人：名字、头像、岗位、职能、临时项目组 —— 仪式感和责任感一下就上来了。
            </div>
          </>
        ) : null}

        {step === 2 ? (
          <>
            <div className="field">
              <label>
                安置到哪个平台？ <span className="hint">身份在平台，大脑住在外部</span>
              </label>
              <div className="platform-cards">
                {PLATFORM_CARDS.map((pc) => (
                  <div
                    key={pc.key}
                    className={`platform-card ${platform === pc.key ? "sel" : ""}`}
                    style={{ "--pc": pc.color } as CSSProperties}
                    onClick={() => setPlatform(pc.key)}
                  >
                    <span className="pc-check">✓</span>
                    <div className="pc-ico" style={{ background: pc.grad }}>
                      {platformInfo(pc.key).emoji}
                    </div>
                    <div className="pc-name">{platformInfo(pc.key).name}</div>
                    <div className="pc-desc">{pc.desc}</div>
                  </div>
                ))}
              </div>
            </div>
            <div className="field">
              <label>
                模型模板 <span className="hint">从配置模板库选一个（平台不下场推理）</span>
              </label>
              <select className="select" value={modelTpl} onChange={(e) => setModelTpl(e.target.value)}>
                {modelTemplates.length === 0 ? <option value="">（模板库为空）</option> : null}
                {modelTemplates.map((t) => (
                  <option key={t.id} value={t.id}>
                    {t.name}
                    {t.provider ? ` · ${t.provider}` : ""}
                    {t.note ? ` — ${t.note}` : ""}
                  </option>
                ))}
              </select>
            </div>
            {["claude_code", "hermes", "openclaw", "codex", "deepseek_harness"].includes(platform) ? (
              <div className="field">
                <label>
                  工作目录 <span className="hint">{platform === "hermes" ? "Hermes" : platform === "openclaw" ? "OpenClaw" : platform === "codex" ? "Codex" : platform === "deepseek_harness" ? "DeepSeek Harness" : "Claude Code"} 将在这里真实执行（可留空用默认）</span>
                </label>
                <input
                  className="input"
                  placeholder="例如：D:/projects/demo-workspace"
                  value={workspace}
                  onChange={(e) => setWorkspace(e.target.value)}
                />
              </div>
            ) : null}
            <div className="field">
              <label>
                同时挂接的渠道 <span className="hint">一个员工可同时挂多个渠道</span>
              </label>
              <div className="doc-checks">
                <label className="doc-check">
                  <input type="checkbox" checked disabled />
                  <span className="dc-name">内部 IM</span>
                  <span className="dc-desc">本平台 · 自动关联</span>
                </label>
                <label className="doc-check">
                  <input type="checkbox" checked={feishu} onChange={(e) => setFeishu(e.target.checked)} />
                  <span className="dc-name">飞书</span>
                  <span className="dc-desc">可选 · 外部渠道共存</span>
                </label>
                <label className="doc-check">
                  <input type="checkbox" checked={dingtalk} onChange={(e) => setDingtalk(e.target.checked)} />
                  <span className="dc-name">钉钉</span>
                  <span className="dc-desc">可选 · 外部渠道共存</span>
                </label>
              </div>
            </div>
          </>
        ) : null}

        {step === 3 ? (
          <>
            <div className="field">
              <label>
                安装角色配置文档 <span className="hint">初始设定决定员工水平</span>
              </label>
              <div className="doc-checks">
                <label className="doc-check">
                  <input type="checkbox" checked={docRole} onChange={(e) => setDocRole(e.target.checked)} />
                  <span className="dc-ico">
                    <Icon name="file" />
                  </span>
                  <span className="dc-name">角色设定.md</span>
                  <span className="dc-desc">身份 / 职责 / 工作方式</span>
                </label>
                <label className="doc-check">
                  <input type="checkbox" checked={docSop} onChange={(e) => setDocSop(e.target.checked)} />
                  <span className="dc-ico">
                    <Icon name="file" />
                  </span>
                  <span className="dc-name">工作方式与 SOP.md</span>
                  <span className="dc-desc">业内最佳实践 / 流程</span>
                </label>
                <label className="doc-check">
                  <input type="checkbox" checked={docKnowledge} onChange={(e) => setDocKnowledge(e.target.checked)} />
                  <span className="dc-ico">
                    <Icon name="file" />
                  </span>
                  <span className="dc-name">领域知识库.md</span>
                  <span className="dc-desc">可选 · 领域知识</span>
                </label>
              </div>
            </div>
            <div className="field">
              <label>
                灵魂设定 <span className="hint">选填；不填用上面的「人格一句话」</span>
              </label>
              <textarea
                className="textarea"
                placeholder="例如：极度关注细节的视觉设计师，喜欢先看参考再动手，输出必带规范与理由。"
                value={soul}
                onChange={(e) => setSoul(e.target.value)}
              />
            </div>
            <div className="card" style={{ marginTop: 12 }}>
              <div className="card-title">
                <Icon name="layers" /> 安置摘要
              </div>
              <div className="info-grid" style={{ marginTop: 0 }}>
                <div className="info-cell">
                  <div className="k">员工</div>
                  <div className="v">
                    {name.trim() || "新员工"} · {role.trim() || "专员"}
                  </div>
                </div>
                <div className="info-cell">
                  <div className="k">安置平台</div>
                  <div className="v">
                    {plInfo.emoji} {plInfo.name}
                  </div>
                </div>
                <div className="info-cell">
                  <div className="k">模型</div>
                  <div className="v">{modelTemplates.find((t) => t.id === modelTpl)?.name || "—"}</div>
                </div>
                <div className="info-cell">
                  <div className="k">加入项目组</div>
                  <div className="v">{channelId ? "当前项目组" : "—"}</div>
                </div>
              </div>
            </div>
          </>
        ) : null}
      </div>
      <div className="modal-foot">
        <div className="grow">第 {step} 步 / 共 3 步</div>
        {step > 1 ? (
          <button className="btn btn-soft" onClick={() => setStep(step - 1)}>
            上一步
          </button>
        ) : null}
        {step < 3 ? (
          <button className="btn btn-primary" onClick={() => setStep(step + 1)}>
            下一步 →
          </button>
        ) : (
          <button className="btn btn-primary" disabled={busy} onClick={() => void submit()}>
            <Icon name="sparkles" /> {busy ? "正在安置…" : "创建并安置"}
          </button>
        )}
      </div>
    </Overlay>
  );
}

// ── 新建项目组 ───────────────────────────────────────────────────────────────

export function GroupCreateModal({ onClose }: { onClose: () => void }) {
  const store = useV3Store();
  const preferred = store.employees.find((e) => !e.is_real_worker) || store.employees[0];
  const [name, setName] = useState("");
  const [ownerId, setOwnerId] = useState(preferred?.id || "");
  const [members, setMembers] = useState<string[]>(preferred ? [preferred.id] : []);
  const [announcement, setAnnouncement] = useState("");
  const [busy, setBusy] = useState(false);

  const toggleMember = (id: string) => {
    setMembers((cur) => (cur.includes(id) ? cur.filter((x) => x !== id) : [...cur, id]));
  };

  const submit = async () => {
    if (!name.trim()) {
      store.showToast("请填写项目组名称");
      return;
    }
    if (!ownerId) {
      store.showToast("请选择群主");
      return;
    }
    setBusy(true);
    try {
      const memberIds = Array.from(new Set([ownerId, ...members]));
      const created = await api.channels.create({
        name: name.trim(),
        members: memberIds.map((id) => ({ id, type: "agent", role: id === ownerId ? "owner" : "member" })),
      });
      try {
        await api.conversation.update(created.id, {
          owner_id: ownerId,
          announcement: {
            title: `${name.trim()} · 统一工作区`,
            path: announcement.trim() || `docs/${created.id}/README.md`,
          },
        });
      } catch {
        // 频道创建成功但设置失败：仍继续刷新
      }
      await store.refreshChannels();
      await store.selectChannel(created.id);
      store.showToast(`项目组「${created.name || name}」已创建`);
      onClose();
    } catch (e) {
      store.showToast(`创建失败：${errText(e)}`);
    } finally {
      setBusy(false);
    }
  };

  return (
    <Overlay onClose={onClose}>
      <ModalHead icon="plus" title="新建项目组" sub="临时项目组 = AI 的会议室 · 必须有且只有一个群主" onClose={onClose} />
      <div className="modal-body">
        <div className="field">
          <label>项目组名称</label>
          <input className="input" placeholder="例如：年度报告讨论组" value={name} onChange={(e) => setName(e.target.value)} />
        </div>
        <div className="field">
          <label>
            群主 / 主 R <span className="hint">唯一负责人：接收未 @ 消息、协调、督促</span>
          </label>
          <select className="select" value={ownerId} onChange={(e) => setOwnerId(e.target.value)}>
            {store.employees
              .filter((e) => !e.is_real_worker)
              .map((e) => (
                <option key={e.id} value={e.id}>
                  {e.name} · {e.role}
                </option>
              ))}
          </select>
        </div>
        <div className="field">
          <label>成员</label>
          <div className="doc-checks">
            {store.employees.map((e) => (
              <label key={e.id} className="doc-check">
                <input type="checkbox" checked={members.includes(e.id)} onChange={() => toggleMember(e.id)} />
                <span className="dc-name">
                  {avatarEmoji(e)} {e.name}
                </span>
                <span className="dc-desc">{e.role}</span>
              </label>
            ))}
          </div>
        </div>
        <div className="field">
          <label>群公告（共享工作区）</label>
          <input
            className="input"
            placeholder="docs/<项目>/README.md"
            value={announcement}
            onChange={(e) => setAnnouncement(e.target.value)}
          />
        </div>
      </div>
      <div className="modal-foot">
        <div className="grow" />
        <button className="btn btn-soft" onClick={onClose}>
          取消
        </button>
        <button className="btn btn-primary" disabled={busy} onClick={() => void submit()}>
          <Icon name="plus" /> 创建项目组
        </button>
      </div>
    </Overlay>
  );
}

// ── 核心配置 ─────────────────────────────────────────────────────────────────

export function CoreConfigModal({ onClose }: { onClose: () => void }) {
  const store = useV3Store();
  const [text, setText] = useState("");
  const [note, setNote] = useState("");
  const [version, setVersion] = useState(0);
  const [versions, setVersions] = useState<CoreConfigVersion[]>([]);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    let alive = true;
    (async () => {
      try {
        const [cfg, vers] = await Promise.all([
          api.coreConfig.get(),
          api.coreConfig.versions().catch(() => [] as CoreConfigVersion[]),
        ]);
        if (!alive) return;
        setVersion(cfg.version);
        setText(JSON.stringify(cfg.body && Object.keys(cfg.body).length ? cfg.body : {}, null, 2));
        setVersions(vers);
      } catch (e) {
        if (alive) setError(errMsg(e));
      } finally {
        if (alive) setLoading(false);
      }
    })();
    return () => {
      alive = false;
    };
  }, []);

  const formatCheck = () => {
    try {
      const obj = JSON.parse(text) as unknown;
      if (!obj || typeof obj !== "object" || Array.isArray(obj)) {
        setError("必须是 JSON 对象（{...}）");
        return;
      }
      setText(JSON.stringify(obj, null, 2));
      setError("");
      store.showToast("格式校验通过 · 已格式化");
    } catch (e) {
      setError(`格式错误：${errMsg(e)}`);
    }
  };

  const save = async () => {
    let obj: Record<string, unknown>;
    try {
      const parsed = JSON.parse(text) as unknown;
      if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
        setError("必须是 JSON 对象（{...}）");
        return;
      }
      obj = parsed as Record<string, unknown>;
    } catch (e) {
      setError(`格式错误：${errMsg(e)}`);
      return;
    }
    setSaving(true);
    try {
      const cfg = await api.coreConfig.save(obj, note.trim() || "手动保存");
      setVersion(cfg.version);
      setNote("");
      setError("");
      store.showToast(`配置已保存 · v${cfg.version}`);
      store.pushFeed(`核心配置已保存 → v${cfg.version}`, "ok");
      const vers = await api.coreConfig.versions().catch(() => [] as CoreConfigVersion[]);
      setVersions(vers);
    } catch (e) {
      setError(errText(e));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Overlay onClose={onClose}>
      <ModalHead
        icon="edit"
        title="核心配置"
        sub={`自动版本 + 格式校验 · 当前 v${version} · 改错可回溯`}
        onClose={onClose}
      />
      <div className="modal-body">
        {loading ? (
          <div className="side-panel-tip">正在加载…</div>
        ) : (
          <>
            <textarea
              className="textarea"
              style={{ minHeight: 220, fontFamily: "var(--font-mono)", fontSize: 12, lineHeight: 1.6 }}
              spellCheck={false}
              value={text}
              onChange={(e) => setText(e.target.value)}
            />
            {error ? (
              <div className="config-error show">
                ✗ {error}
              </div>
            ) : null}
            <div className="field" style={{ marginTop: 10 }}>
              <label>版本备注</label>
              <input
                className="input"
                placeholder="例如：开启督促默认间隔"
                value={note}
                onChange={(e) => setNote(e.target.value)}
              />
            </div>
            <div className="row2" style={{ marginTop: 10 }}>
              <button className="btn btn-soft" onClick={formatCheck}>
                <Icon name="sparkles" /> 格式化校验
              </button>
              <button className="btn btn-primary" disabled={saving} onClick={() => void save()}>
                <Icon name="check" /> {saving ? "保存中…" : "保存新版本"}
              </button>
            </div>
            <div className="card-title" style={{ marginTop: 14 }}>
              <Icon name="clock" /> 版本历史
            </div>
            <div className="version-list">
              {versions.length === 0 ? (
                <div className="side-panel-tip">还没有版本记录。</div>
              ) : (
                versions.map((v) => (
                  <div key={v.version} className="version-item">
                    <span className="v-tag">v{v.version}</span>
                    <span>{v.note || "—"}</span>
                    <span className="v-time">{v.created_at ? new Date(v.created_at).toLocaleString() : ""}</span>
                  </div>
                ))
              )}
            </div>
          </>
        )}
      </div>
    </Overlay>
  );
}

// ── 模型配置模板库 ───────────────────────────────────────────────────────────

export function ModelsModal({ onClose }: { onClose: () => void }) {
  const templates = useV3Store((s) => s.templates).filter((t) => t.kind === "model");
  return (
    <Overlay onClose={onClose}>
      <ModalHead icon="layers" title="模型配置模板库" sub="平台只存配置模板，不下场推理；安置时下发给外部平台" onClose={onClose} />
      <div className="modal-body">
        <div className="doc-list" style={{ marginTop: 0 }}>
          {templates.length === 0 ? (
            <div className="side-panel-tip">模板库为空（可执行 migrations 里的种子 SQL 初始化）。</div>
          ) : (
            templates.map((t) => (
              <div key={t.id} className="doc-item" style={{ cursor: "default" }}>
                <span className="d-ico">
                  <Icon name="cpu" />
                </span>
                <div style={{ flex: 1, minWidth: 0 }}>
                  <div style={{ fontWeight: 800, fontSize: 12.5 }}>
                    {t.name}{" "}
                    <span style={{ fontWeight: 500, color: "var(--muted)", fontSize: 11 }}>
                      · {t.provider || "—"} {t.model ? `(${t.model})` : ""}
                    </span>
                  </div>
                  <div style={{ fontSize: 11, color: "var(--muted)" }}>{t.note || ""}</div>
                </div>
              </div>
            ))
          )}
        </div>
        <div className="side-panel-tip" style={{ marginTop: 10 }}>
          「从我过去配过的模型里直接选一个」—— 新增员工向导的第 2 步就从这里取值。
        </div>
      </div>
      <div className="modal-foot">
        <div className="grow" />
        <button className="btn btn-primary" onClick={onClose}>
          关闭
        </button>
      </div>
    </Overlay>
  );
}

// ── 归档预览 ─────────────────────────────────────────────────────────────────

export function ArchivePreviewModal({ archive, onClose }: { archive: Archive; onClose: () => void }) {
  const store = useV3Store();
  const [md, setMd] = useState(archive.markdown || "");
  const [loading, setLoading] = useState(!archive.markdown);
  const [error, setError] = useState("");

  useEffect(() => {
    if (archive.markdown) return;
    let alive = true;
    api.conversation
      .archive(archive.id)
      .then((full) => {
        if (alive) setMd(full.markdown || "");
      })
      .catch((e) => {
        if (alive) setError(errText(e));
      })
      .finally(() => {
        if (alive) setLoading(false);
      });
    return () => {
      alive = false;
    };
  }, [archive]);

  const download = () => {
    const blob = new Blob([md], { type: "text/markdown;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = archive.name;
    document.body.appendChild(a);
    a.click();
    a.remove();
    window.setTimeout(() => URL.revokeObjectURL(url), 1500);
    store.showToast(`已下载 ${archive.name}`);
  };

  return (
    <Overlay onClose={onClose}>
      <ModalHead
        icon="archive"
        title={archive.name}
        sub={`归档 · ${archive.tokens} tokens`}
        onClose={onClose}
      />
      <div className="modal-body">
        {loading ? (
          <div className="side-panel-tip">正在加载归档内容…</div>
        ) : error ? (
          <div className="config-error show">✗ {error}</div>
        ) : (
          <div className="markdown-preview">{md}</div>
        )}
      </div>
      <div className="modal-foot">
        <div className="grow">归档 = 资产：可下载、可复盘、可二次对话。</div>
        <button className="btn btn-soft" onClick={download}>
          <Icon name="download" /> 下载 md
        </button>
        <button className="btn btn-primary" onClick={onClose}>
          关闭
        </button>
      </div>
    </Overlay>
  );
}

// ── 发起私聊 ─────────────────────────────────────────────────────────────────

export function DirectCreateModal({ onClose }: { onClose: () => void }) {
  const store = useV3Store();
  const [busyId, setBusyId] = useState("");

  const start = async (emp: Employee) => {
    if (busyId) return;
    setBusyId(emp.id);
    try {
      const res = await api.channels.createDirect(emp.id);
      await store.refreshChannels();
      await store.selectChannel(res.id);
      store.showToast(`已打开与 ${emp.name} 的私聊`);
      onClose();
    } catch (e) {
      store.showToast(`发起私聊失败：${errText(e)}`);
    } finally {
      setBusyId("");
    }
  };

  return (
    <Overlay onClose={onClose}>
      <ModalHead icon="chat" title="发起私聊" sub="选择一位 AI 员工，一对一直接对话（私聊无需 @ 即触发对方）" onClose={onClose} />
      <div className="modal-body">
        <div className="doc-checks">
          {store.employees.map((e) => (
            <div
              key={e.id}
              className="doc-check"
              style={{ cursor: "pointer", opacity: busyId && busyId !== e.id ? 0.5 : 1 }}
              onClick={() => void start(e)}
            >
              <span
                style={{
                  width: 24,
                  height: 24,
                  borderRadius: 8,
                  display: "grid",
                  placeItems: "center",
                  background: avatarGrad(e),
                  flex: "none",
                }}
              >
                {avatarEmoji(e)}
              </span>
              <span className="dc-name">{e.name}</span>
              <span className="dc-desc">{busyId === e.id ? "创建中…" : e.role || e.platform}</span>
            </div>
          ))}
          {store.employees.length === 0 ? (
            <div className="hint">还没有员工，请先到通讯录新建员工。</div>
          ) : null}
        </div>
      </div>
      <div className="modal-foot">
        <div className="grow" />
        <button className="btn btn-soft" onClick={onClose}>
          取消
        </button>
      </div>
    </Overlay>
  );
}

// ── 渠道配置 ─────────────────────────────────────────────────────────────────

export function ChannelConfigModal({ onClose }: { onClose: () => void }) {
  const store = useV3Store();
  const channels = store.templates.filter((t) => t.kind === "channel");
  const countFor = (name: string) =>
    store.employees.filter((e) => (e.placement?.channels || []).includes(name)).length;
  return (
    <Overlay onClose={onClose}>
      <ModalHead
        icon="share"
        title="渠道配置模板库"
        sub="平台统一管理渠道模板；员工可同时挂多个渠道（内部 IM / 飞书 / 钉钉…）"
        onClose={onClose}
      />
      <div className="modal-body">
        <div className="doc-list" style={{ marginTop: 0 }}>
          {channels.length === 0 ? (
            <div className="side-panel-tip">渠道模板库为空（可执行 migrations 里的种子 SQL 初始化）。</div>
          ) : (
            channels.map((t) => (
              <div key={t.id} className="doc-item" style={{ cursor: "default" }}>
                <span className="d-ico">
                  <Icon name="share" />
                </span>
                <div style={{ flex: 1, minWidth: 0 }}>
                  <div style={{ fontWeight: 800, fontSize: 12.5 }}>
                    {t.name}{" "}
                    <span style={{ fontWeight: 500, color: "var(--muted)", fontSize: 11 }}>
                      · {t.provider || "—"}
                    </span>
                  </div>
                  <div style={{ fontSize: 11, color: "var(--muted)" }}>{t.note || ""}</div>
                </div>
                <span className="d-size">{countFor(t.name)} 位员工</span>
              </div>
            ))
          )}
        </div>
        <div className="side-panel-tip" style={{ marginTop: 10 }}>
          员工安置时按所选渠道下发（当前内部 IM 已接通；飞书 / 钉钉为外部渠道共存配置）。
        </div>
      </div>
      <div className="modal-foot">
        <div className="grow" />
        <button className="btn btn-primary" onClick={onClose}>
          关闭
        </button>
      </div>
    </Overlay>
  );
}

// ── 文档库：新建 / 编辑 / 上传 ───────────────────────────────────────────────

export function DocModal({
  channelId,
  doc,
  onClose,
}: {
  channelId: string;
  doc: ChannelDocument | null;
  onClose: () => void;
}) {
  const store = useV3Store();
  const [name, setName] = useState(doc?.name || "新文档.md");
  const [content, setContent] = useState(doc?.content || "");
  const [loading, setLoading] = useState(!!doc?.id && doc?.content === undefined);
  const [busy, setBusy] = useState(false);
  const [preview, setPreview] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!doc?.id || doc.content !== undefined) return;
    let alive = true;
    api.docs
      .get(doc.id)
      .then((full) => {
        if (!alive) return;
        setName(full.name);
        setContent(full.content || "");
      })
      .catch((e) => alive && setError(errText(e)))
      .finally(() => alive && setLoading(false));
    return () => {
      alive = false;
    };
  }, [doc]);

  const onPickFile = (file: File | null) => {
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => {
      setContent(String(reader.result || ""));
      if (!doc && (name === "新文档.md" || !name.trim())) setName(file.name);
    };
    reader.readAsText(file);
  };

  const save = async () => {
    const n = name.trim();
    if (!n) {
      setError("请填写文档名称");
      return;
    }
    setBusy(true);
    setError("");
    try {
      if (doc?.id) {
        await api.docs.update(doc.id, { name: n, content });
        store.showToast(`已保存 ${n}`);
      } else {
        await api.docs.create({ channel_id: channelId, name: n, content });
        store.showToast(`已创建 ${n}`);
      }
      await store.refreshChannelData(channelId);
      onClose();
    } catch (e) {
      setError(errText(e));
    } finally {
      setBusy(false);
    }
  };

  const remove = async () => {
    if (!doc?.id) return;
    if (!window.confirm(`删除文档「${doc.name}」？`)) return;
    setBusy(true);
    try {
      await api.docs.remove(doc.id);
      await store.refreshChannelData(channelId);
      store.showToast("文档已删除");
      onClose();
    } catch (e) {
      setError(errText(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Overlay onClose={onClose} narrow={false}>
      <ModalHead
        icon="file"
        title={doc?.id ? "编辑文档" : "新建文档"}
        sub="项目文档会自动进入群公告上下文，所有员工都能看到"
        onClose={onClose}
      />
      <div className="modal-body">
        {loading ? (
          <div className="side-panel-tip">正在加载文档…</div>
        ) : (
          <>
            <div className="field">
              <label>文档名称</label>
              <input
                className="input"
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="例如：项目方案.md"
              />
            </div>
            {!doc?.id ? (
              <div className="field">
                <label>
                  从本地文件导入 <span className="hint">支持 .md / .txt / .json / .csv（读取为文本）</span>
                </label>
                <input
                  type="file"
                  accept=".md,.markdown,.txt,.json,.csv,text/plain,text/markdown"
                  onChange={(e) => onPickFile(e.target.files?.[0] || null)}
                />
              </div>
            ) : null}
            <div className="field">
              <label style={{ display: "flex", alignItems: "center" }}>
                内容（Markdown） <span className="hint">{content.length} 字符</span>
                <button
                  className="ctx-btn"
                  style={{ marginLeft: "auto" }}
                  type="button"
                  onClick={() => setPreview((p) => !p)}
                >
                  {preview ? "编辑" : "预览"}
                </button>
              </label>
              {preview ? (
                <div className="markdown-preview" style={{ maxHeight: 420 }}>
                  <Markdown>{content}</Markdown>
                </div>
              ) : (
                <textarea
                  className="input doc-editor"
                  value={content}
                  onChange={(e) => setContent(e.target.value)}
                  placeholder="# 标题&#10;&#10;写项目方案、PRD、技术设计…（支持 Markdown）"
                />
              )}
            </div>
            {error ? <div className="config-error show">✗ {error}</div> : null}
          </>
        )}
      </div>
      <div className="modal-foot">
        {doc?.id ? (
          <button className="btn btn-danger-soft" disabled={busy} onClick={() => void remove()}>
            删除文档
          </button>
        ) : (
          <div className="grow" />
        )}
        <div style={{ display: "flex", gap: 8 }}>
          <button className="btn btn-soft" onClick={onClose}>
            取消
          </button>
          <button className="btn btn-primary" disabled={busy || loading} onClick={() => void save()}>
            {busy ? "保存中…" : "保存"}
          </button>
        </div>
      </div>
    </Overlay>
  );
}

// ── 发起评审工作流 ───────────────────────────────────────────────────────────

export function ReviewStartModal({ channelId, onClose }: { channelId: string; onClose: () => void }) {
  const store = useV3Store();
  const docs = store.documentsByChannel[channelId] ?? [];
  const candidates = store.employees.filter((e) => !!e.placement && e.placement.status !== "offline");
  const [docId, setDocId] = useState(docs[0]?.id || "");
  const [authorId, setAuthorId] = useState(candidates[0]?.id || "");
  const [reviewerId, setReviewerId] = useState(
    candidates.find((e) => e.id !== (candidates[0]?.id || ""))?.id || "",
  );
  const [maxRounds, setMaxRounds] = useState(2);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const pickAuthor = (id: string) => {
    setAuthorId(id);
    if (reviewerId === id) {
      const alt = candidates.find((e) => e.id !== id);
      setReviewerId(alt?.id || "");
    }
  };

  const submit = async () => {
    if (!docId) return setError("请选择要评审的文档");
    if (!authorId || !reviewerId) return setError("请选择作者和评审官");
    if (authorId === reviewerId) return setError("作者和评审官不能是同一个员工");
    setBusy(true);
    setError("");
    try {
      await api.reviews.start({ channel_id: channelId, document_id: docId, author_id: authorId, reviewer_id: reviewerId, max_rounds: maxRounds });
      await store.refreshChannelData(channelId);
      store.showToast("评审工作流已启动，进度会显示在频道里");
      onClose();
    } catch (e) {
      setError(errText(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Overlay onClose={onClose}>
      <ModalHead
        icon="zap"
        title="发起方案评审"
        sub="固定工作流：评审官读冻结版本 → VERDICT → 必改则转作者修订 → 复审 → 通过 / 升级人类"
        onClose={onClose}
      />
      <div className="modal-body">
        <div className="field">
          <label>评审文档</label>
          <select className="select" value={docId} onChange={(e) => setDocId(e.target.value)}>
            {docs.length === 0 ? <option value="">（当前频道还没有文档）</option> : null}
            {docs.map((d) => (
              <option key={d.id} value={d.id}>
                {d.name} · {d.size_bytes} B
              </option>
            ))}
          </select>
        </div>
        <div className="field">
          <label>
            作者 <span className="hint">收到必改项后负责修订文档</span>
          </label>
          <select className="select" value={authorId} onChange={(e) => pickAuthor(e.target.value)}>
            {candidates.map((e) => (
              <option key={e.id} value={e.id}>
                {e.name} · {platformInfo(e.platform).name}
              </option>
            ))}
          </select>
        </div>
        <div className="field">
          <label>
            评审官 <span className="hint">建议与作者不同平台/模型族以保证独立性</span>
          </label>
          <select className="select" value={reviewerId} onChange={(e) => setReviewerId(e.target.value)}>
            {candidates.filter((e) => e.id !== authorId).map((e) => (
              <option key={e.id} value={e.id}>
                {e.name} · {platformInfo(e.platform).name}
              </option>
            ))}
          </select>
        </div>
        <div className="field">
          <label>最多评审轮次</label>
          <select className="select" value={maxRounds} onChange={(e) => setMaxRounds(Number(e.target.value))}>
            <option value={1}>1 轮（评审一次，未通过即升级人工）</option>
            <option value={2}>2 轮（评审 → 修订 → 复审）</option>
            <option value={3}>3 轮</option>
          </select>
        </div>
        {error ? <div className="config-error show">✗ {error}</div> : null}
      </div>
      <div className="modal-foot">
        <div className="grow">工作流进度与评审意见会实时显示在频道里。</div>
        <button className="btn btn-soft" onClick={onClose}>
          取消
        </button>
        <button className="btn btn-primary" disabled={busy} onClick={() => void submit()}>
          {busy ? "启动中…" : "启动评审"}
        </button>
      </div>
    </Overlay>
  );
}
