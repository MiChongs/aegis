// 示意数据入口：会话与外壳，以及各页面（mocks-pages.mjs）
import { resolve, route } from "./registry.mjs";
import "./mocks-pages.mjs";

route("GET", "/api/admin/auth/me", {
  adminId: 1,
  account: "admin",
  displayName: "管理员",
  isSuperAdmin: true,
  isSystemAdmin: true,
  tier: "system",
  tokenId: "demo",
  issuedAt: "2026-12-13T08:00:00Z",
  expiresAt: "2026-12-14T08:00:00Z",
  assignments: [],
  permissions: { global: [], apps: {}, anyApp: [], all: true },
  selfService: { canCreateApp: true, privileged: true, appQuota: 100, appsCreated: 6 },
});

route("GET", "/api/public/branding", {
  platformName: "Aegis",
  consoleName: "Aegis 控制台",
  logoURL: "",
  logoDarkURL: "",
  faviconURL: "",
  primaryColor: "",
  primaryColorDark: "",
  accentColor: "",
  loginBgURL: "",
  loginBgColor: "",
  footerText: "",
  customCSS: "",
});

route("GET", "/api/system/announcements/active", []);

export default resolve;
