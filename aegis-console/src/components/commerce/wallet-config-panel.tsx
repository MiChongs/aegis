"use client";

import { useAppKeyPermissionChecker } from "@/lib/app-permission-hooks";
import { FinanceSettingsSection } from "./finance/finance-settings-section";
import { WalletPackagesSection } from "./wallet-packages-section";
import { WalletSettingsSection } from "./wallet-settings-section";

/** 钱包设置与充值档位的写入权限点；读走 app:wallet:read */
export const WALLET_CONFIG_PERMISSION = "app:wallet:config";

/**
 * 交易中心「设置」页签：财务设置、钱包设置、充值档位。
 *
 * 没有写权限时对应区块只读，不出保存与新建按钮 —— 点了也只会被后端 403 拒掉。
 */
export function CommerceSettingsPanel({ appKey, walletCurrency }: { appKey: string; walletCurrency: string }) {
  const can = useAppKeyPermissionChecker(appKey);
  const canConfig = can(WALLET_CONFIG_PERMISSION);
  return (
    <div className="flex flex-col gap-4">
      <FinanceSettingsSection appKey={appKey} canEdit={can("app:commerce:write")} />
      <WalletSettingsSection appKey={appKey} canConfig={canConfig} />
      <WalletPackagesSection appKey={appKey} currency={walletCurrency} canConfig={canConfig} />
    </div>
  );
}
