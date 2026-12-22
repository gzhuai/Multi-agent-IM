"""适配器工作区文档工具：写入 SOUL.md 与角色配置文档（provision 用）。"""

from __future__ import annotations

import os
import re
from typing import Any

_UNSAFE = re.compile(r'[\\/:*?"<>|\x00-\x1f]')


def safe_doc_name(name: str, default: str = "role-doc.md") -> str:
    """把角色文档名清洗为安全的 .md 文件名（防路径穿越）。"""
    base = os.path.basename(str(name or "").strip()) or default
    base = _UNSAFE.sub("_", base)
    if not base.lower().endswith(".md"):
        base += ".md"
    return base


def build_soul_md(spec: dict[str, Any]) -> str:
    """由安置规格生成 SOUL.md 文本。"""
    name = spec.get("name") or spec.get("agent_name") or spec.get("agent_id") or "未命名员工"
    role = spec.get("role") or ""
    team = spec.get("team") or ""
    platform = spec.get("platform") or "local_dev"
    soul = spec.get("soul") or spec.get("persona") or ""
    lines = [f"# {name}", ""]
    if role:
        lines.append(f"- 岗位：{role}")
    if team:
        lines.append(f"- 团队：{team}")
    lines.append(f"- 平台：{platform}")
    lines += ["", "## 灵魂设定", "", str(soul) or "（未设置）", ""]
    return "\n".join(lines)


def write_role_docs(workspace: str, spec: dict[str, Any]) -> list[str]:
    """在 workspace 写入 SOUL.md 与角色配置文档，返回写入的文件名列表。

    role_docs 支持两种形态：字符串列表（文件名）或 {"name","content"} 字典列表。
    同名文件会被内容覆盖；默认生成一份「角色设定.md」兜底不写入（只有提供 role_docs 时才写）。
    """
    os.makedirs(workspace, exist_ok=True)
    written: list[str] = []

    with open(os.path.join(workspace, "SOUL.md"), "w", encoding="utf-8") as f:
        f.write(build_soul_md(spec))
    written.append("SOUL.md")

    default_role = (
        f"# 角色设定\n\n"
        f"- 姓名：{spec.get('name') or ''}\n"
        f"- 岗位：{spec.get('role') or ''}\n"
        f"- 团队：{spec.get('team') or ''}\n\n"
        "## 工作方式\n"
        "- 先给结论，再给计划\n"
        "- 接到 @ 指令后在频道里直接汇报结果\n"
    )

    docs = spec.get("role_docs") or []
    for doc in docs:
        if isinstance(doc, dict):
            raw_name = doc.get("name") or "role-doc.md"
            content = str(doc.get("content") or "")
        else:
            raw_name = str(doc)
            content = ""
        fname = safe_doc_name(raw_name)
        if fname.lower() == "soul.md":
            continue
        if not content:
            content = default_role if fname == "角色设定.md" else (
                f"# {fname[:-3] if fname.lower().endswith('.md') else fname}\n\n（由 IM 安置流程生成）\n"
            )
        with open(os.path.join(workspace, fname), "w", encoding="utf-8") as f:
            f.write(content)
        written.append(fname)
    return written
