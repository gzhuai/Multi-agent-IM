# WorkBuddy 客户端桥接 Spike（No-Go）

> 日期：2026-12-28
> 任务：`docs/superpowers/plans/2026-12-28-workbuddy-bridge.md` Task 1（Go/No-Go 检查点）
> 结论：**No-Go** —— 计划中假设的「经 `~/.workbuddy/wbipc/endpoint.json` 的 unix socket + ticket 调 `wb:conversations:*`」在当前 WorkBuddy 桌面客户端（5.13.2）上不成立；`wbipc` 只对技能客户端开放 4 条管道，会话执行 RPC 只在 Electron 主进程 ↔ daemon 的 stdio 通道上。未改动任何 WorkBuddy 配置/数据库/凭证；临时脚本在 `/tmp/wb-spike/`，未入库。

## 环境事实

- WorkBuddy.app 5.13.2；主进程 Electron pid 60466；daemon：`Electron .../main/daemon-app-server-entry.js --stdio`（pid 60497）。
- `~/.workbuddy/wbipc/endpoint.json`（0600）确实存在：`{endpoint: <unix socket>, ticket}`，socket 由 daemon 的 WBIPC broker 监听（日志 `[WBIPC] listening on …/wbipc/b-*.sock`）。
- 内置 node：`~/.workbuddy/binaries/node/platforms/darwin-arm64/versions/22.23.4-6/bin/node`。
- 内置 Skill 自带 Python 版 WBIPC 客户端：`/Applications/WorkBuddy.app/Contents/Resources/app.asar.unpacked/resources/plugins/workbuddy-builtin/skills/library/workbuddy_ipc/`（`__init__.py`、`http.py`）。

## 已确认的 WBIPC 线协议（可复用，不依赖会话执行）

- 传输：AF_UNIX SOCK_STREAM，换行分隔 JSON。
- 握手：
  1. 客户端发 `{"type":"session_hello","protocol_min":1,"protocol_max":1,"client_nonce":<b64url 16B>,"ticket_id":sha256(ticket)[:16],"client":{"kind":...,"id":...}}`
  2. 服务端回 `{"type":"session_challenge","server_nonce":...,"server_proof":...}`；`server_proof = b64url(HMAC-SHA256(ticket, transcript("wbipc-s", 1, endpoint, client_nonce, server_nonce)))`，transcript 每段 `>I` 长度前缀拼接
  3. 客户端发 `{"type":"session_prove","client_proof":...}`（domain `wbipc-c`；客户端先用常量时间比对 server_proof，不通过即 EndpointUntrusted 硬失败）
  4. 服务端回 `{"type":"session_hello_ack","pipes":[...],"connection_epoch":...}`
- 调用帧：`{"jsonrpc":"2.0","id":N,"method":"<channel>/<method>","params":{...},"mode":"call"}`；先 `broker/ListPipes`（`{}`）与 `broker/GetPipe`（`{"pipe":"<name>"}`）取 `channel`。
- 已连真实客户端实测：pipes 恒为 `['wb.entitlement', 'wb.request', 'wb.slidep-telemetry', 'wb.wecom-a2a']`（更换 `client.kind` 为 skill/window/host/renderer/main/extension 等结果一致）：
  - `wb.entitlement` → `subscription.check`
  - `wb.request` → `http.fetch`（**云端 API 代理**，非本地会话）
  - `wb.slidep-telemetry` → `command.finished`
  - `wb.wecom-a2a` → `authorize`
- `wb.request/http.fetch` 实测可用：`GET /console/as/conversations/`、`GET /portal/msg-center/badge/get` 均 200（宿主带登录态转发到 `workbuddy.cn`）；它是云 API 代理，不能驱动本地 space 会话。

## 为什么 No-Go

1. **会话 RPC 不在 wbipc 上。** 日志里的 `[MethodCh] wb:conversations:listScope` 与 daemon 代码中的 `wb:conversations:sendPrompt`、`wb:conversations:markRead` 等是 daemon 的 MethodCh 方法，只经 Electron 主进程 ↔ daemon 的 **stdio 通道**（`daemon-app-server-entry.js --stdio`，StdioConn 帧）暴露；`wbipc` broker 的管道注册表只注册了上面 4 条，没有任何会话/任务管道（源码：daemon `createWbipcService` 的 `extraPipes` 仅 entitlement / wecom-a2a / slidep-telemetry）。
2. **没有本地 HTTP/WS 会话入口。** daemon 监听端口逐个核对：39099（EditorSdkMcpProxy，401）、39140（EditorSdkStaticCacheProxy，401）、62617（McpAppsHost）、62608/63072（内部 MCP/VLM 类，均 404/not_found）、主进程 18488（LocalProbe，仅 `GET /workbuddy/probe` 返回 `{ok:true,app:"workbuddy-desktop",version:"5.13.2"}`）。没有找到可提交任务/发 prompt 的回环 API。
3. **凭证只在 daemon 内存里还原。** 启动日志 `[DaemonRPC] #1 daemon:credential-protection-bootstrap` 表明主进程通过 stdio 把解密后的凭证载荷交给 daemon；`~/.workbuddy/auth/workbuddy-desktop.info` 是 `$wbEncrypted` 加密文件，设计约束也禁止复制/解密。daemon 调起的 bundled `codebuddy-lite-wb.mjs` 由 daemon 通过内部凭证交接获得登录态；独立运行该 CLI 报 `Authentication required`（前期已确认）。
4. **深链只能打开已有会话/记录。** `workbuddy://chat/<id>`、`workbuddy://automation/run?...` 仅用于打开会话或已有 automation 运行记录，没有「新建任务 + prompt + space + model」参数。
5. **扩展机制不可作为外部桥接。** daemon 的扩展宿主确实能给扩展授予 `wb:conversations:sendPrompt` 等 MethodCh，但自定义扩展需要进入 WorkBuddy 扩展分发/安装体系（用户扩展目录 + distribution gate），且属于修改 WorkBuddy 既有配置来「塞任务」，违反 spec 非目标。

## 未执行的步骤

- Step 4（在「学科」space 用 `hy4.1-flash` 发真实最小任务）：因协议在 Step 2–3 判定不可用，未向真实 space 发起会话（也未退出/重启用户的 WorkBuddy 客户端）。
- Step 5（退出客户端后的错误形态 / `open -a WorkBuddy` 恢复耗时）：同上，未做破坏性操作；可留作备选方案选定后再测。

## 备选方案（待郜老师定夺）

1. **独立 CodeBuddy CLI 路线（原方案 B，spec 里的备选）**：用 bundled `codebuddy-lite-wb.mjs -p --output-format json --model <id> --cwd <space 目录>` 跑任务。需要一次性解决登录态（郜老师配合登录，或提供官方 API key）；产物会真实落在「学科」space 目录，但**不会**在 WorkBuddy 客户端 UI 里生成会话/任务记录（不满足「客户端里可见」）；`--model` 选项列表当前是 glm/kimi/minimax/deepseek 等，`hy4.1-flash` 是否可用要登录后实测。
2. **云 API 路线**：走 `wb.request/http.fetch` 调 `workbuddy.cn/console/as/conversations` 创建云端会话。登录态现成、不碰本地凭证；但会话是 `transport=cloud`，不属于本地「学科」space（本地 sessions 的 `space_id` 与云端不互通），大概率不满足「在学科分组里可见」。
3. **GUI 自动化（AppleScript/无障碍）**：模拟点击 WorkBuddy 窗口输入 prompt。无需协议但脆弱、依赖辅助功能权限、随 UI 改版即碎，且 spec 明确列为非目标，除非郜老师明确接受，不建议。
4. **改走扩展/插件方向**：若郜老师愿意在 WorkBuddy 里装一个受权限控制的本地扩展（或发布到插件市场），可让扩展服务在 daemon 内调 `wb:conversations:sendPrompt`；需要先确认用户侧安装/分发门槛与合规性，工作量与不确定性都很大。
5. **先不上 WorkBuddy 员工**：保留已完成的 DeepSeek Harness 员工（P1 已真机验证）+ Claude Code 员工，WorkBuddy 相关适配器（Task 2–5）暂停，等方案 1/2/4 有结论再恢复。
