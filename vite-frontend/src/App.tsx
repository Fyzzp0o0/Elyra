import {
  Route,
  Routes,
  useLocation,
  useNavigate,
  useParams,
  Navigate,
} from "react-router-dom";
import { lazy, Suspense, useEffect, useState } from "react";

import IndexPage from "@/pages/index";
import StatusPage from "@/status-theme/status-page";
import NodeDetail from "@/status-theme/node-detail";
import AdminLayout from "@/layouts/admin";
import H5Layout from "@/layouts/h5";
import H5SimpleLayout from "@/layouts/h5-simple";
import { isAdmin, isLoggedIn } from "@/utils/auth";
import { siteConfig, updateSiteConfig } from "@/config/site";
import { useH5Mode } from "@/hooks/useH5Mode";
import { SESSION_UPDATED_EVENT } from "@/utils/session";
import { useThemeMode } from "@/utils/theme-mode";
import { PageLoadingState } from "@/components/page-state";
import { PondBackdrop } from "@/components/pond-backdrop";
import { ErrorBoundary } from "@/components/error-boundary";

// Pages load on first visit so the login screen does not wait for all of them.
const ChangePasswordPage = lazy(() => import("@/pages/change-password"));
// The pages in the main navigation, preloaded once logged in (see
// preloadPages) so their first visit doesn't wait for the download.
const loadDashboard = () => import("@/pages/dashboard");
const loadNodeHub = () => import("@/pages/node-hub");
const loadInbound = () => import("@/pages/inbound");
const loadRelay = () => import("@/pages/relay");
const loadSubscription = () => import("@/pages/subscription");
const loadConfig = () => import("@/pages/config");

const DashboardPage = lazy(loadDashboard);
const MonitorPage = lazy(() => import("@/pages/monitor"));
const ForwardPage = lazy(() => import("@/pages/forward"));
const TunnelPage = lazy(() => import("@/pages/tunnel"));
// 节点 hosts the 内核 tab.
const NodePage = lazy(loadNodeHub);
const ProfilePage = lazy(() => import("@/pages/profile"));
const InboundPage = lazy(loadInbound);
const RelayPage = lazy(loadRelay);
const SubscriptionPage = lazy(loadSubscription);
const ConfigPage = lazy(loadConfig);
const PanelSharingPage = lazy(() => import("@/pages/panel-sharing"));
const GithubCallbackPage = lazy(() => import("@/pages/github-callback"));
const UserPage = lazy(() => import("@/pages/user"));
const MySubscriptionPage = lazy(() => import("@/pages/my-subscription"));

let pagesPreloaded = false;

/**
 * Downloads the main pages' code once the browser is idle after login.
 * The service worker caches them too, but only once it is installed and
 * after the first visit. Skipped when the user asked to save data.
 */
function preloadPages() {
  const connection = (navigator as { connection?: { saveData?: boolean } })
    .connection;

  if (pagesPreloaded || connection?.saveData) return;
  pagesPreloaded = true;
  const run = () => {
    const pages = isAdmin()
      ? [
          loadDashboard,
          loadNodeHub,
          loadInbound,
          loadRelay,
          loadSubscription,
          loadConfig,
        ]
      : [
          () => import("@/pages/forward"),
          () => import("@/pages/my-subscription"),
        ];

    for (const load of pages) void load().catch(() => {});
  };

  window.setTimeout(() => {
    if ("requestIdleCallback" in window) window.requestIdleCallback(run);
    else run();
  }, 2000);
}

const defaultHomePath = () => (isAdmin() ? "/dashboard" : "/forward");

const ProtectedRoute = ({
  children,
  useSimpleLayout = false,
  skipLayout = false,
  adminOnly = false,
}: {
  children: React.ReactNode;
  useSimpleLayout?: boolean;
  skipLayout?: boolean;
  adminOnly?: boolean;
}) => {
  const isH5 = useH5Mode();
  const authenticated = isLoggedIn();
  const { pathname } = useLocation();

  if (!authenticated) {
    return <Navigate replace to="/" />;
  }
  if (adminOnly && !isAdmin()) {
    return <Navigate replace to="/forward" />;
  }

  // 如果跳过布局，直接返回子组件
  // Inside the layout, so the menus still work after a page fails; keyed
  // by path, so moving to another page clears the error.
  const page = (
    <ErrorBoundary key={pathname}>
      <Suspense fallback={<PageLoadingState message="正在加载..." />}>
        {children}
      </Suspense>
    </ErrorBoundary>
  );

  if (skipLayout) {
    return page;
  }

  // 根据模式和页面类型选择布局
  const Layout =
    isH5 && useSimpleLayout ? H5SimpleLayout : isH5 ? H5Layout : AdminLayout;

  return <Layout>{page}</Layout>;
};

// 登录页面路由组件 - 已登录则按角色重定向
/** 水庭模式:未登录访客只看到池塘与右上角登录按钮。 */
const ZenHome = ({ onLogin }: { onLogin: () => void }) => {
  return (
    <div className="fixed right-4 top-4 z-50 flex items-center gap-1.5">
      <button
        className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-border bg-background/85 px-3 text-[13px] font-medium shadow-xs backdrop-blur transition-colors hover:bg-default-100"
        type="button"
        onClick={onLogin}
      >
        登录
      </button>
    </div>
  );
};

/** 首页:公开探针页(水庭模式时仅池塘)+ 右上角登录小窗。 */
const HomePage = () => {
  const [loginOpen, setLoginOpen] = useState(false);
  const [zen, setZen] = useState(
    () =>
      !isLoggedIn() &&
      localStorage.getItem("vite_config_pond_zen_mode") === "true",
  );

  useEffect(() => {
    // 访客浏览器(含移动端)在公开配置拉取完成后才拿到水庭开关,
    // 这里订阅更新,拉取落地后自动切换为纯池塘首页。
    const update = () =>
      setZen(
        !isLoggedIn() &&
          localStorage.getItem("vite_config_pond_zen_mode") === "true",
      );

    window.addEventListener("site-config-updated", update);

    return () => window.removeEventListener("site-config-updated", update);
  }, []);

  return (
    <>
      {zen ? (
        <ZenHome onLogin={() => setLoginOpen(true)} />
      ) : (
        <StatusPage onLogin={() => setLoginOpen(true)} />
      )}
      {loginOpen && <IndexPage onClose={() => setLoginOpen(false)} />}
    </>
  );
};

const ProbeNodePage = () => {
  const [loginOpen, setLoginOpen] = useState(false);
  const { id } = useParams<{ id: string }>();
  const nodeId = Number(id);

  if (!Number.isFinite(nodeId) || nodeId <= 0) {
    return <Navigate replace to="/" />;
  }

  return (
    <>
      <NodeDetail id={nodeId} onLogin={() => setLoginOpen(true)} />
      {loginOpen && <IndexPage onClose={() => setLoginOpen(false)} />}
    </>
  );
};

function App() {
  const location = useLocation();
  const navigate = useNavigate();
  const { effectiveMode } = useThemeMode();

  useEffect(() => {
    if (isLoggedIn()) preloadPages();
  }, [location.pathname]);

  // 全局登录状态监听，当检测到未登录且不在首页时，跳转到首页
  useEffect(() => {
    const handleSessionUpdate = () => {
      if (!isLoggedIn() && location.pathname !== "/") {
        navigate("/", { replace: true });
      }
    };

    window.addEventListener(SESSION_UPDATED_EVENT, handleSessionUpdate);

    return () => {
      window.removeEventListener(SESSION_UPDATED_EVENT, handleSessionUpdate);
    };
  }, [location.pathname, navigate]);

  // 处理自定义背景图片
  useEffect(() => {
    const updateBg = () => {
      const customBg =
        (effectiveMode === "dark"
          ? siteConfig.app_bg_image_dark
          : siteConfig.app_bg_image_light) || siteConfig.app_bg_image;

      const root = document.documentElement;
      const isImage =
        customBg.startsWith("http") ||
        customBg.startsWith("data:") ||
        customBg.startsWith("/") ||
        customBg.startsWith("blob:");
      // "" and "theme" are the default plain background, as is "wallpaper"
      // (the built-in picture, since removed) where a panel still has it
      // saved; anything else is an image URL or a colour.
      const mode =
        !customBg || customBg === "theme" || customBg === "wallpaper"
          ? "plain"
          : "custom";

      root.classList.toggle("has-custom-bg", mode === "custom");
      root.classList.remove("has-theme-bg");
      if (mode === "custom") {
        root.style.setProperty(
          "--custom-bg-image",
          isImage ? `url(${customBg})` : "none",
        );
        root.style.setProperty(
          "--custom-bg-color",
          isImage ? "transparent" : customBg,
        );
      } else {
        root.style.removeProperty("--custom-bg-image");
        root.style.removeProperty("--custom-bg-color");
      }
    };

    updateBg();
    window.addEventListener("site-config-updated", updateBg);

    return () => {
      window.removeEventListener("site-config-updated", updateBg);
    };
  }, [effectiveMode]);

  // 立即设置页面标题（使用已从缓存读取的配置）
  useEffect(() => {
    document.title = siteConfig.name;

    void updateSiteConfig();

    const handleConfigUpdate = () => {
      void updateSiteConfig();
    };

    window.addEventListener("configUpdated", handleConfigUpdate);

    return () => {
      window.removeEventListener("configUpdated", handleConfigUpdate);
    };
  }, []);

  // No key and no exit animation: the layout stays mounted across pages
  // and the next page mounts (and starts loading) right away, instead of
  // after the old one has animated out.
  return (
    <>
      <PondBackdrop />
      <Routes location={location}>
        <Route element={<HomePage />} path="/" />
        <Route element={<ProbeNodePage />} path="/probe/:id" />
        <Route element={<Navigate replace to="/" />} path="/status/*" />
        <Route
          element={
            <Suspense fallback={<PageLoadingState message="正在加载..." />}>
              <GithubCallbackPage />
            </Suspense>
          }
          path="/github-callback"
        />
        <Route
          element={
            <ProtectedRoute skipLayout={true}>
              <ChangePasswordPage />
            </ProtectedRoute>
          }
          path="/change-password"
        />
        <Route
          element={
            <ProtectedRoute adminOnly>
              <DashboardPage />
            </ProtectedRoute>
          }
          path="/dashboard"
        />
        <Route
          element={
            <ProtectedRoute adminOnly>
              <MonitorPage />
            </ProtectedRoute>
          }
          path="/monitor"
        />
        <Route
          element={
            <ProtectedRoute>
              <ForwardPage />
            </ProtectedRoute>
          }
          path="/forward"
        />
        <Route
          element={
            <ProtectedRoute adminOnly>
              <TunnelPage />
            </ProtectedRoute>
          }
          path="/tunnel"
        />
        <Route
          element={
            <ProtectedRoute adminOnly>
              <NodePage />
            </ProtectedRoute>
          }
          path="/node"
        />
        <Route
          element={
            <ProtectedRoute>
              <ProfilePage />
            </ProtectedRoute>
          }
          path="/profile"
        />
        <Route
          element={
            <ProtectedRoute adminOnly>
              <InboundPage />
            </ProtectedRoute>
          }
          path="/inbound"
        />
        <Route
          element={
            <ProtectedRoute adminOnly>
              <RelayPage />
            </ProtectedRoute>
          }
          path="/relay"
        />
        <Route
          element={
            <ProtectedRoute adminOnly>
              <SubscriptionPage />
            </ProtectedRoute>
          }
          path="/subscription"
        />
        <Route
          element={
            <ProtectedRoute>
              <MySubscriptionPage />
            </ProtectedRoute>
          }
          path="/my-subscription"
        />
        <Route
          element={
            <ProtectedRoute adminOnly useSimpleLayout={true}>
              <UserPage />
            </ProtectedRoute>
          }
          path="/user"
        />
        <Route
          element={
            <ProtectedRoute adminOnly>
              <ConfigPage />
            </ProtectedRoute>
          }
          path="/config"
        />
        <Route
          element={
            <ProtectedRoute adminOnly useSimpleLayout={true}>
              <PanelSharingPage />
            </ProtectedRoute>
          }
          path="/panel-sharing"
        />
        <Route
          element={
            <Navigate replace to={isLoggedIn() ? defaultHomePath() : "/"} />
          }
          path="*"
        />
      </Routes>
    </>
  );
}

export default App;
