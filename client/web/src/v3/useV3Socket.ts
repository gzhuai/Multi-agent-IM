// v3 WebSocket 连接：/ws?user_id=&username= → 订阅当前频道、接收 message / agent_event / route_info。

import { useEffect, useRef } from "react";
import { useAuthStore } from "../stores/authStore";
import { useV3Store } from "./store";
import { DEV_USER_ID } from "./api";

export function useV3Socket(): void {
  const wsRef = useRef<WebSocket | null>(null);

  useEffect(() => {
    let disposed = false;
    let retryTimer: number | undefined;

    const connect = () => {
      if (disposed) return;
      const { userId, username, token } = useAuthStore.getState();
      const uid = userId || DEV_USER_ID;
      const uname = username || "你";
      const proto = window.location.protocol === "https:" ? "wss" : "ws";
      const tokenParam = token ? `&token=${encodeURIComponent(token)}` : "";
      const url = `${proto}://${window.location.host}/ws?user_id=${encodeURIComponent(uid)}&username=${encodeURIComponent(uname)}${tokenParam}`;

      let ws: WebSocket;
      try {
        ws = new WebSocket(url);
      } catch {
        retryTimer = window.setTimeout(connect, 3000);
        return;
      }
      wsRef.current = ws;
      useV3Store.getState().setWsSend((payload: unknown) => {
        if (ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify(payload));
      });

      ws.onopen = () => {
        const store = useV3Store.getState();
        store.setWsConnected(true);
        const active = store.activeChannelId;
        if (active) ws.send(JSON.stringify({ type: "subscribe", channel_id: active }));
      };
      ws.onmessage = (ev) => {
        try {
          useV3Store.getState().handleWsEvent(JSON.parse(ev.data as string));
        } catch (e) {
          console.error("handleWsEvent failed", e);
        }
      };
      ws.onclose = () => {
        useV3Store.getState().setWsConnected(false);
        if (!disposed) retryTimer = window.setTimeout(connect, 3000);
      };
      ws.onerror = () => {
        // onclose 会负责重连
      };
    };

    connect();
    return () => {
      disposed = true;
      if (retryTimer) window.clearTimeout(retryTimer);
      useV3Store.getState().setWsSend(null);
      wsRef.current?.close();
    };
  }, []);
}
