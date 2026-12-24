import { V3App } from "./v3/V3App";
import { LoginPage } from "./pages/LoginPage";
import { useAuthStore } from "./stores/authStore";

// v3: "AI 版飞书" 前端（React 迁移自 demos/v31-prototype），旧的 v2 页面保留在 src/pages 下不再挂载。
// 未登录时显示登录页；登录后所有 /api 与 /ws 请求经 Vite 代理到 API Gateway（JWT 鉴权）。
export default function App() {
  const token = useAuthStore((s) => s.token);
  return token ? <V3App /> : <LoginPage />;
}
