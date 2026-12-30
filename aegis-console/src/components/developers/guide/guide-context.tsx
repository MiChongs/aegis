"use client";

import { createContext, useContext, useMemo, useState } from "react";
import {
  getAppIntegrationConfig,
  type AppIntegrationConfig,
  type SecurityLevel
} from "@/lib/api/app-auth-protocol";
import { ApiError } from "@/lib/api/client";
import { appConfig } from "@/lib/env";
import type { SnippetContext } from "@/lib/integration-snippets";
import { useOrigin } from "@/lib/use-client-value";

export const PLACEHOLDER_APP_KEY = "your_app_key";

type GuideState = {
  appKeyInput: string;
  setAppKeyInput: (value: string) => void;
  /** 读到的真实配置，只对应当前输入框里的 App Key，改了输入就作废 */
  config: AppIntegrationConfig | null;
  probing: boolean;
  probeError: string;
  probe: () => Promise<void>;
  level: SecurityLevel;
  setLevel: (level: SecurityLevel) => void;
  /** 记住的示例语言，全页代码块共用；某一段没有这门语言时显示它的第一项 */
  lang: string | null;
  setLang: (lang: string) => void;
  snippet: SnippetContext;
};

const GuideContext = createContext<GuideState | null>(null);

export function useGuide(): GuideState {
  const value = useContext(GuideContext);
  if (!value) throw new Error("useGuide 必须在 GuideProvider 内使用");
  return value;
}

/** 全页共用的接入参数：App Key、安全等级与示例语言，改一处，所有示例跟着变 */
export function GuideProvider({ children }: { children: React.ReactNode }) {
  const [appKeyInput, setInput] = useState("");
  const [config, setConfig] = useState<AppIntegrationConfig | null>(null);
  const [probing, setProbing] = useState(false);
  const [probeError, setProbeError] = useState("");
  const [level, setLevel] = useState<SecurityLevel>("standard");
  const [lang, setLang] = useState<string | null>(null);

  // 同源部署时 apiBaseUrl 为空串，回落到当前页面 origin（服务端渲染阶段为空）
  const origin = useOrigin();
  const baseUrl = appConfig.apiBaseUrl || origin;
  const appKey = appKeyInput.trim() || PLACEHOLDER_APP_KEY;
  const snippet = useMemo(() => ({ baseUrl, appKey, level }), [baseUrl, appKey, level]);

  function setAppKeyInput(value: string) {
    setInput(value);
    setConfig(null);
    setProbeError("");
  }

  async function probe() {
    const key = appKeyInput.trim();
    if (!key || probing) return;
    setProbing(true);
    setProbeError("");
    try {
      const next = await getAppIntegrationConfig(key);
      setConfig(next);
      setLevel(next.security.level);
    } catch (error) {
      setConfig(null);
      setProbeError(error instanceof ApiError || error instanceof Error ? error.message : "请求失败");
    } finally {
      setProbing(false);
    }
  }

  return (
    <GuideContext.Provider
      value={{
        appKeyInput,
        setAppKeyInput,
        config,
        probing,
        probeError,
        probe,
        level,
        setLevel,
        lang,
        setLang,
        snippet
      }}
    >
      {children}
    </GuideContext.Provider>
  );
}
