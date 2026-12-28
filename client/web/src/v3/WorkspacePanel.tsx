// 工作区文件面板：浏览员工 workspace（work/ 产出目录）、预览 Markdown/图片、用本机应用打开/下载。
// 文件列表做了「智能展示」：拆出日期 / 版本 / 扩展名，显示内容摘要，并把同一文档的旧版本折叠起来。

import { useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Icon } from "./icons";
import { Markdown } from "./Markdown";
import { api, errText } from "./api";
import { useV3Store } from "./store";
import type { Employee, WorkspaceEntry, WorkspaceListing } from "./types";

function fmtSize(n: number): string {
  if (n >= 1024 * 1024) return `${(n / 1024 / 1024).toFixed(1)} MB`;
  if (n >= 1024) return `${(n / 1024).toFixed(1)} KB`;
  return `${n} B`;
}

function fmtDate(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const pad = (x: number) => String(x).padStart(2, "0");
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function kindEmoji(e: WorkspaceEntry): string {
  if (e.is_dir) return "📁";
  switch (e.kind) {
    case "markdown":
      return "📝";
    case "image":
      return "🖼️";
    case "document":
      return "📊";
    case "text":
      return "📄";
    default:
      return "📎";
  }
}

function kindLabel(e: WorkspaceEntry, ext: string): string {
  if (e.is_dir) return "目录";
  if (ext === "pptx" || ext === "ppt") return "PPT";
  if (ext === "pdf") return "PDF";
  if (ext === "docx" || ext === "doc") return "Word";
  if (ext === "xlsx" || ext === "xls") return "Excel";
  switch (e.kind) {
    case "markdown":
      return "Markdown";
    case "image":
      return "图片";
    case "text":
      return "文本";
    default:
      return ext ? ext.toUpperCase() : "文件";
  }
}

interface DisplayName {
  date?: string; // MM-DD
  title: string;
  ext: string; // 小写、不带点
  version?: string; // v0.4
  groupKey?: string; // 同一文档的不同版本共用
}

// 把 "2026-12-27_2026年度总结_汇报架构_v0.4.md" 拆成 日期=12-27 / 标题="2026年度总结 汇报架构" / 版本=v0.4 / 后缀=md
function parseDisplayName(entry: WorkspaceEntry): DisplayName {
  if (entry.is_dir) return { title: entry.name, ext: "" };
  const dot = entry.name.lastIndexOf(".");
  const ext = dot > 0 ? entry.name.slice(dot + 1).toLowerCase() : "";
  let base = dot > 0 ? entry.name.slice(0, dot) : entry.name;
  let date: string | undefined;
  const dm = base.match(/^(\d{4})-(\d{2})-(\d{2})[_\- ]+(.+)$/);
  if (dm) {
    date = `${dm[2]}-${dm[3]}`;
    base = dm[4];
  }
  let version: string | undefined;
  const vm = base.match(/^(.*?)[_\-\s]+(v\d+(?:\.\d+)?)$/i);
  if (vm) {
    version = vm[2].toLowerCase();
    base = vm[1];
  }
  const title = base.replace(/_+/g, " ").replace(/\s+/g, " ").trim() || entry.name;
  return {
    date,
    title,
    ext,
    version,
    groupKey: version ? `${base.toLowerCase()}|${ext}` : undefined,
  };
}

function versionParts(v: string): number[] {
  return v.replace(/^v/i, "").split(".").map((x) => Number(x) || 0);
}

function cmpVersionDesc(a: string, b: string): number {
  const av = versionParts(a);
  const bv = versionParts(b);
  for (let i = 0; i < Math.max(av.length, bv.length); i++) {
    const d = (bv[i] ?? 0) - (av[i] ?? 0);
    if (d !== 0) return d;
  }
  return 0;
}

interface DisplayRow {
  head: WorkspaceEntry;
  d: DisplayName;
  older: { e: WorkspaceEntry; d: DisplayName }[];
  groupKey?: string;
}

// 把条目整理成展示行：同一文档的多版本合并成一组（最高版本作为主行，旧版本折叠）。
function buildRows(entries: WorkspaceEntry[]): DisplayRow[] {
  const rows: DisplayRow[] = [];
  const groups = new Map<string, DisplayRow & { all?: { e: WorkspaceEntry; d: DisplayName }[] }>();
  for (const e of entries) {
    const d = parseDisplayName(e);
    if (!e.is_dir && d.groupKey && d.version) {
      let g = groups.get(d.groupKey);
      if (!g) {
        g = { head: e, d, older: [], groupKey: d.groupKey, all: [] };
        groups.set(d.groupKey, g);
        rows.push(g);
      }
      g.all!.push({ e, d });
    } else {
      rows.push({ head: e, d, older: [] });
    }
  }
  groups.forEach((g) => {
    if (g.all && g.all.length > 1) {
      g.all.sort((a, b) => cmpVersionDesc(a.d.version ?? "", b.d.version ?? ""));
      g.head = g.all[0].e;
      g.d = g.all[0].d;
      g.older = g.all.slice(1);
    }
    delete g.all;
  });
  return rows;
}

interface PreviewState {
  entry: WorkspaceEntry;
  mode: "text" | "image" | "other";
  text?: string;
  url?: string;
}

export function WorkspacePanel() {
  const store = useV3Store();
  const { activeChannelId, employees, membersByChannel, settingsByChannel } = store;
  const [empId, setEmpId] = useState("");
  const [path, setPath] = useState("");
  const [listing, setListing] = useState<WorkspaceListing | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [preview, setPreview] = useState<PreviewState | null>(null);
  const [fullscreen, setFullscreen] = useState(false);
  const [expandedGroups, setExpandedGroups] = useState<Record<string, boolean>>({});
  const previewUrlRef = useRef<string | null>(null);

  const ownerId = activeChannelId ? settingsByChannel[activeChannelId]?.owner_id : undefined;
  const memberIds = useMemo(() => {
    const ms = activeChannelId ? membersByChannel[activeChannelId] ?? [] : [];
    return new Set(ms.map((m) => m.member_id));
  }, [activeChannelId, membersByChannel]);

  const candidates = useMemo(() => {
    const ws = employees.filter((e) => !!e.placement?.workspace);
    return [...ws].sort((a, b) => {
      const pa = a.id === ownerId ? 2 : memberIds.has(a.id) ? 1 : 0;
      const pb = b.id === ownerId ? 2 : memberIds.has(b.id) ? 1 : 0;
      return pb - pa;
    });
  }, [employees, memberIds, ownerId]);

  // 当前选中的员工：群主 → 频道成员 → 第一个有工作区的员工
  const activeEmpId = useMemo(() => {
    if (empId && candidates.some((e) => e.id === empId)) return empId;
    if (ownerId && candidates.some((e) => e.id === ownerId)) return ownerId;
    const firstMember = candidates.find((e) => memberIds.has(e.id));
    return firstMember?.id ?? candidates[0]?.id ?? "";
  }, [empId, candidates, ownerId, memberIds]);

  // 切换员工 / 频道：默认进入 work/（有的话），否则停在根目录
  useEffect(() => {
    if (!activeEmpId) {
      setListing(null);
      setPath("");
      return;
    }
    let cancelled = false;
    setLoading(true);
    setError(null);
    setPreview(null);
    setExpandedGroups({});
    (async () => {
      try {
        const root = await api.workspaces.list(activeEmpId, "");
        if (cancelled) return;
        if (root.has_work_dir) {
          const work = await api.workspaces.list(activeEmpId, "work");
          if (!cancelled) {
            setListing(work);
            setPath("work");
          }
        } else {
          setListing(root);
          setPath("");
        }
      } catch (e) {
        if (!cancelled) {
          setError(errText(e));
          setListing(null);
        }
      } finally {
        if (!cancelled) setLoading(false);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [activeEmpId, activeChannelId]);

  const loadPath = async (p: string) => {
    if (!activeEmpId) return;
    setLoading(true);
    setError(null);
    setExpandedGroups({});
    try {
      const res = await api.workspaces.list(activeEmpId, p);
      setListing(res);
      setPath(res.path);
    } catch (e) {
      setError(errText(e));
    } finally {
      setLoading(false);
    }
  };

  const closePreview = () => {
    if (previewUrlRef.current) {
      URL.revokeObjectURL(previewUrlRef.current);
      previewUrlRef.current = null;
    }
    setPreview(null);
  };

  useEffect(
    () => () => {
      if (previewUrlRef.current) URL.revokeObjectURL(previewUrlRef.current);
    },
    [],
  );

  // 全屏浏览：按 Esc 退出（预览弹窗打开时不抢 Esc）
  useEffect(() => {
    if (!fullscreen) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !preview) setFullscreen(false);
    };
    document.addEventListener("keydown", onKeyDown);
    return () => document.removeEventListener("keydown", onKeyDown);
  }, [fullscreen, preview]);

  const openEntry = async (entry: WorkspaceEntry) => {
    if (!activeEmpId) return;
    if (entry.is_dir) {
      void loadPath(entry.path);
      return;
    }
    if (entry.kind === "markdown" || entry.kind === "text") {
      try {
        const resp = await api.workspaces.file(activeEmpId, entry.path);
        const text = await resp.text();
        closePreview();
        setPreview({ entry, mode: "text", text });
      } catch (e) {
        store.showToast(`打开失败：${errText(e)}`);
      }
      return;
    }
    if (entry.kind === "image") {
      try {
        const resp = await api.workspaces.file(activeEmpId, entry.path);
        const blob = await resp.blob();
        const url = URL.createObjectURL(blob);
        closePreview();
        previewUrlRef.current = url;
        setPreview({ entry, mode: "image", url });
      } catch (e) {
        store.showToast(`打开失败：${errText(e)}`);
      }
      return;
    }
    closePreview();
    setPreview({ entry, mode: "other" });
  };

  const openNative = async (entry: WorkspaceEntry, reveal = false) => {
    if (!activeEmpId) return;
    try {
      const res = await api.workspaces.openNative(activeEmpId, entry.path, reveal);
      store.showToast(res.message || "已用本机应用打开");
    } catch (e) {
      store.showToast(`打开失败：${errText(e)}`);
    }
  };

  const download = async (entry: WorkspaceEntry) => {
    if (!activeEmpId) return;
    try {
      const resp = await api.workspaces.file(activeEmpId, entry.path);
      const blob = await resp.blob();
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = entry.name;
      document.body.appendChild(a);
      a.click();
      a.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 1500);
      store.showToast(`已下载 ${entry.name}`);
    } catch (e) {
      store.showToast(`下载失败：${errText(e)}`);
    }
  };

  const rows = useMemo(() => buildRows(listing?.entries ?? []), [listing]);

  if (!candidates.length) {
    return (
      <div className="card">
        <div className="card-title">
          <Icon name="file" /> 工作区文件
        </div>
        <div className="meter-hint">
          还没有带真实工作区的员工。local_dev 演示员工没有工作目录；OpenClaw / Hermes 员工才有。
        </div>
      </div>
    );
  }

  const activeEmp: Employee | undefined = candidates.find((e) => e.id === activeEmpId);

  const renderItem = (entry: WorkspaceEntry, dn: DisplayName, dim = false) => (
    <div
      key={entry.path}
      className={`ws-item ${dim ? "ws-item-old" : ""}`}
      onClick={() => void openEntry(entry)}
      title={entry.name}
    >
      <span className="ws-ico">{kindEmoji(entry)}</span>
      <div className="ws-main">
        <div className="ws-title-row">
          {dn.date ? <span className="ws-date">{dn.date}</span> : null}
          <span className="ws-name">{dn.title}</span>
          {dn.version ? <span className="ws-ver">{dn.version}</span> : null}
          {dn.ext ? <span className="ws-ext">{dn.ext.toUpperCase()}</span> : null}
        </div>
        {entry.summary ? <div className="ws-summary">{entry.summary}</div> : null}
        <div className="ws-meta-line">
          {entry.is_dir
            ? `目录 · ${fmtDate(entry.mod_time)}`
            : `${kindLabel(entry, dn.ext)} · ${fmtSize(entry.size)} · ${fmtDate(entry.mod_time)}`}
        </div>
      </div>
      <button
        className="ws-open"
        title="用本机应用打开"
        onClick={(ev) => {
          ev.stopPropagation();
          void openNative(entry);
        }}
      >
        ↗
      </button>
    </div>
  );

  const renderCard = (inFullscreen: boolean) => (
      <div className="card ws-card">
        {!inFullscreen ? (
          <div className="card-title">
            <Icon name="file" /> 工作区文件
            <span style={{ marginLeft: "auto", display: "flex", gap: 4 }}>
              <button className="ctx-btn" onClick={() => void loadPath(path)} title="刷新当前目录">
                刷新
              </button>
              <button className="ctx-btn" onClick={() => setFullscreen(true)} title="放大到整屏查看工作区文件">
                <Icon name="eye" />
                全屏
              </button>
            </span>
          </div>
        ) : null}
        <select
          className="input ws-emp-select"
          value={activeEmpId}
          onChange={(e) => setEmpId(e.target.value)}
          title="选择员工"
        >
          {candidates.map((e) => (
            <option key={e.id} value={e.id}>
              {e.name}
              {e.id === ownerId ? "（群主）" : memberIds.has(e.id) ? "" : "（非本群成员）"}
            </option>
          ))}
        </select>
        <div className="ws-pathbar">
          <button
            className="ws-nav"
            disabled={!listing || !listing.path}
            onClick={() => listing && void loadPath(listing.parent)}
            title="上一级"
          >
            ↑ 上级
          </button>
          <span className="ws-crumb" title={activeEmp ? `${activeEmp.name} / ${path || "根目录"}` : path}>
            /{path || " 根目录"}
          </span>
        </div>
        {loading ? (
          <div className="meter-hint">加载中…</div>
        ) : error ? (
          <div className="meter-hint ws-err">{error}</div>
        ) : rows.length > 0 ? (
          <div className="ws-list">
            {rows.map((row) => {
              const groupKey = row.groupKey ?? "";
              const isOpen = !!expandedGroups[groupKey];
              return (
                <div key={groupKey || row.head.path} className="ws-group">
                  {renderItem(row.head, row.d)}
                  {row.older.length > 0 ? (
                    <>
                      <button
                        className="ws-more"
                        onClick={() => setExpandedGroups((m) => ({ ...m, [groupKey]: !isOpen }))}
                      >
                        <span>
                          {isOpen ? "收起旧版本" : `还有 ${row.older.length} 个旧版本：`}
                          {!isOpen ? row.older.map((o) => o.d.version).join(" · ") : ""}
                        </span>
                        <span className="ws-more-count">{isOpen ? "收起" : "展开"}</span>
                      </button>
                      {isOpen ? row.older.map((o) => renderItem(o.e, o.d, true)) : null}
                    </>
                  ) : null}
                </div>
              );
            })}
          </div>
        ) : (
          <div className="meter-hint">这个目录是空的。</div>
        )}
        <div className="meter-hint" style={{ marginTop: 6 }}>
          员工产出的作品（报告 / PPT / 截图）都在各自工作区的 work/ 里。Markdown 和图片可直接预览；PPT
          可点「用本机打开」或下载。
        </div>
      </div>
  );

  return (
    <>
      {!fullscreen ? renderCard(false) : null}

      {fullscreen
        ? createPortal(
            <div className="ws-fullscreen" role="dialog" aria-modal="true">
          <div className="ws-fs-head">
            <div className="ws-fs-title">
              <Icon name="file" /> 工作区文件
            </div>
            <div className="ws-fs-sub">
              {activeEmp?.name ?? ""} · /{path || "根目录"}
            </div>
            <div className="ws-fs-actions">
              <button className="ctx-btn" onClick={() => void loadPath(path)} title="刷新当前目录">
                刷新
              </button>
              <button
                className="btn btn-soft"
                onClick={() => setFullscreen(false)}
                title="退出全屏（Esc）"
              >
                退出全屏
              </button>
            </div>
          </div>
          <div className="ws-fs-body">{renderCard(true)}</div>
        </div>,
            document.body,
          )
        : null}

      {preview
        ? createPortal(
            <div
              className="overlay"
              onClick={(ev) => {
                if (ev.target === ev.currentTarget) closePreview();
              }}
            >
          <div className="modal ws-preview-modal" role="dialog" aria-modal="true">
            <div className="modal-head">
              <div className="mh-icon">
                <Icon name="file" />
              </div>
              <div style={{ minWidth: 0 }}>
                <div className="modal-title ws-pv-title">{preview.entry.name}</div>
                <div className="modal-sub">
                  {preview.entry.path} · {fmtSize(preview.entry.size)}
                </div>
              </div>
              <span className="ws-pv-actions">
                <button
                  className="ctx-btn"
                  onClick={() => void openNative(preview.entry)}
                  title="在这台 Mac 上用默认应用打开"
                >
                  用本机打开
                </button>
                <button className="ctx-btn" onClick={() => void download(preview.entry)}>
                  下载
                </button>
              </span>
              <button className="modal-close" onClick={closePreview} aria-label="关闭">
                <Icon name="x" />
              </button>
            </div>
            <div className="modal-body ws-pv-body">
              {preview.mode === "text" ? (
                preview.entry.kind === "markdown" ? (
                  <div className="ws-pv-markdown">
                    <Markdown>{preview.text ?? ""}</Markdown>
                  </div>
                ) : (
                  <pre className="ws-pv-pre">{preview.text}</pre>
                )
              ) : null}
              {preview.mode === "image" ? (
                <img className="ws-pv-img" src={preview.url} alt={preview.entry.name} />
              ) : null}
              {preview.mode === "other" ? (
                <div className="ws-pv-other">
                  <div className="ws-pv-other-ico">{kindEmoji(preview.entry)}</div>
                  <div className="ws-pv-other-title">{preview.entry.name}</div>
                  <div className="meter-hint">
                    这种文件浏览器里不能直接显示。点「用本机打开」会在这台 Mac 上用默认应用打开；或者点「下载」。
                  </div>
                  <div className="ws-pv-other-actions">
                    <button className="btn btn-primary" onClick={() => void openNative(preview.entry)}>
                      用本机打开
                    </button>
                    <button className="btn btn-soft" onClick={() => void download(preview.entry)}>
                      下载
                    </button>
                  </div>
                </div>
              ) : null}
            </div>
          </div>
        </div>,
            document.body,
          )
        : null}
    </>
  );
}
