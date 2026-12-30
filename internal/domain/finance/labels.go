package finance

// 界面、Excel 与 PDF 共用的叫法。前端直接显示后端给的 label，不另抄一份。

var purposeLabels = map[string]string{
	"vip_purchase":      "会员",
	"wallet_recharge":   "余额充值",
	"integral_purchase": "积分",
	PurposeGoods:        "商品",
}

// PurposeLabel 收款用途的叫法
func PurposeLabel(key string) string {
	if v, ok := purposeLabels[key]; ok {
		return v
	}
	return key
}

// Purposes 用途的固定顺序
func Purposes() []string {
	return []string{"vip_purchase", "integral_purchase", PurposeGoods, "wallet_recharge"}
}

var walletLabels = map[string]string{
	"recharge": "余额充值", "recharge_bonus": "充值赠送", "integral_exchange": "兑换积分", "consume": "余额消费",
	"refund": "退款入账", "refund_out": "充值退款扣回", "admin_adjust": "管理员增加", "admin_adjust_out": "管理员扣减",
	"vip_purchase": "会员开通", "order_pay": "订单支付", "card_key": "卡密入账", "points_exchange": "积分兑换",
	"invite": "邀请奖励", "leaderboard": "排行榜奖励", "item_grant": "物品发放", "ai_refund": "AI 调用退款",
	"ai_package": "AI 额度包", "recharge_bonus_out": "充值赠送扣回",
}

// WalletLabel 钱包流水类型的叫法。双向都有的类型（退款、调账）出账时查 <type>_out
func WalletLabel(kind string, out bool) string {
	if out {
		if v, ok := walletLabels[kind+"_out"]; ok {
			return v
		}
	}
	if v, ok := walletLabels[kind]; ok {
		return v
	}
	return kind
}

var statusLabels = map[string]string{
	"paid": "已支付", "pending": "待支付", "expired": "已过期", "failed": "支付失败", "closed": "已关闭", "refunded": "已退款",
	"none": "未退款", "partial": "部分退款", "full": "全额退款",
}

// StatusLabel 订单状态与订单退款状态的叫法
func StatusLabel(status string) string {
	if v, ok := statusLabels[status]; ok {
		return v
	}
	return status
}

var refundLabels = map[string]string{
	"pending": "待处理", "processing": "处理中", "success": "已退款", "failed": "退款失败", "closed": "已关闭",
}

// RefundLabel 退款单状态的叫法
func RefundLabel(status string) string {
	if v, ok := refundLabels[status]; ok {
		return v
	}
	return status
}

var vipChannelLabels = map[string]string{
	"wallet": "余额购买", "payment_order": "在线支付", "admin_grant": "管理员授予", "trial": "试用", "card_key": "卡密", "ad_reward": "激励广告",
	"points_store": "积分兑换", "invite": "邀请奖励", "leaderboard": "排行榜奖励", "lottery": "抽奖", "item_grant": "物品发放",
	"admin_revoke": "管理员收回", "legacy_import": "历史导入", "lifetime_convert": "转为永久",
}

// VipChannelLabel 会员来源的叫法，不认识的返回空串
func VipChannelLabel(channel string) string { return vipChannelLabels[channel] }

var matchLabels = map[string]string{
	MatchOK: "一致", MatchAmount: "金额不符", MatchStatus: "平台未收款", MatchMissingPlatform: "平台没有", MatchMissingChannel: "账单没有",
}

// MatchLabel 渠道账单比对结果的叫法
func MatchLabel(result string) string { return matchLabels[result] }
