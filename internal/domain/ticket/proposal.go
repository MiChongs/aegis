package ticket

import "time"

// 新功能提议（docs/feedback-proposals.md）。
//
// 提议就是一条意见反馈：分类开了「公开提议」（Category.Proposal），用户提交后另记一行 feedback_proposals，
// 同一应用的所有用户都能在「新功能提议」里看到它，投「想要」或「不想要」。
// 投票期 ProposalVotingPeriod（七天），期满按票数定结果：想要的多就进「待做」，否则不再公开。
// 处理人把它标为已解决，说明已经做出来了，公开列表显示「已上线」。
//
// 阶段完全由工单状态、票数与投票截止时刻算出，库里不存，所以不需要定时任务去「结算」。

// ProposalVotingPeriod 投票期。
const ProposalVotingPeriod = 7 * 24 * time.Hour

// 提议阶段
const (
	ProposalVoting   = "voting"   // 投票中：截止前，所有人可投
	ProposalPlanned  = "planned"  // 待做：期满时想要多于不想要
	ProposalDone     = "done"     // 已上线：处理人已标为已解决
	ProposalDeclined = "declined" // 未通过：期满时想要不多于不想要，不再公开
	ProposalClosed   = "closed"   // 已结束：不采纳、撤销或未解决就关闭，不再公开
)

// ProposalPhaseLabels 阶段中文名。
var ProposalPhaseLabels = map[string]string{
	ProposalVoting:   "投票中",
	ProposalPlanned:  "待做",
	ProposalDone:     "已上线",
	ProposalDeclined: "未通过",
	ProposalClosed:   "已结束",
}

// ProposalPhaseLabel 阶段中文名；未知阶段原样返回。
func ProposalPhaseLabel(phase string) string {
	if label, ok := ProposalPhaseLabels[phase]; ok {
		return label
	}
	return phase
}

// 投票取值
const (
	VoteWant   = "want"
	VoteUnwant = "unwant"
	VoteNone   = "none" // 撤回自己的票
)

// 处理人结论（feedback_proposals.decision）：处理人在提议页直接定阶段时记下，空为没定过。
// 已上线、已结束、投票中由工单状态与截止时刻表达，不需要另记。
const (
	ProposalDecisionPlanned  = "planned"  // 直接定为待做，不等投票结束
	ProposalDecisionDeclined = "declined" // 定为未通过，工单同时改为不采纳
)

// ProposalPhase 算出一条提议当前的阶段。
//
// 次序：先看工单结论（已解决算已上线；处理人定为未通过的不采纳算未通过；其余不采纳、撤销、
// 未解决就关闭算已结束），再看处理人是否定为待做，然后看投票期是否结束，最后比票数。
// 截止时刻本身已算期满。处理人结论只在工单状态与它相符时起作用：定为未通过后又被重开、
// 定为待做后又被关闭，都回到按状态与票数判定。
func ProposalPhase(status string, resolvedAt *time.Time, decision string, want, unwant int64, votingEndsAt, now time.Time) string {
	switch status {
	case StatusResolved:
		return ProposalDone
	case StatusClosed:
		if resolvedAt != nil {
			return ProposalDone
		}
		return ProposalClosed
	case StatusRejected:
		if decision == ProposalDecisionDeclined {
			return ProposalDeclined
		}
		return ProposalClosed
	case StatusCancelled:
		return ProposalClosed
	}
	if decision == ProposalDecisionPlanned {
		return ProposalPlanned
	}
	if now.Before(votingEndsAt) {
		return ProposalVoting
	}
	if want > unwant {
		return ProposalPlanned
	}
	return ProposalDeclined
}

// ProposalPublic 该阶段是否出现在用户端的公开列表里。
func ProposalPublic(phase string) bool {
	return phase == ProposalVoting || phase == ProposalPlanned || phase == ProposalDone
}

// ProposalStats 管理端看到的提议数据（工单详情与提议列表里的 proposal 区块）。
type ProposalStats struct {
	WantCount    int64     `json:"wantCount"`
	UnwantCount  int64     `json:"unwantCount"`
	VotingEndsAt time.Time `json:"votingEndsAt"`
	Phase        string    `json:"phase"`
	PhaseText    string    `json:"phaseText"`
	Public       bool      `json:"public"`
	// Decided 当前阶段是处理人在提议页直接定的（待做、未通过），不是投票结果
	Decided bool `json:"decided"`
	// CommentCount 评论条数（含官方评论）
	CommentCount int64 `json:"commentCount"`
}

// NewProposalStats 按票数、工单状态与处理人结论填好阶段。
func NewProposalStats(item *Ticket, decision string, want, unwant int64, votingEndsAt, now time.Time) *ProposalStats {
	phase := ProposalPhase(item.Status, item.ResolvedAt, decision, want, unwant, votingEndsAt, now)
	return &ProposalStats{
		WantCount: want, UnwantCount: unwant, VotingEndsAt: votingEndsAt,
		Phase: phase, PhaseText: ProposalPhaseLabel(phase), Public: ProposalPublic(phase),
		Decided: ProposalDecisionInForce(item.Status, decision),
	}
}

// ProposalDecisionInForce 处理人结论此刻是否起作用：待做要求工单还没有结论，未通过要求工单是不采纳。
func ProposalDecisionInForce(status, decision string) bool {
	switch decision {
	case ProposalDecisionPlanned:
		return status != StatusResolved && status != StatusClosed && status != StatusRejected && status != StatusCancelled
	case ProposalDecisionDeclined:
		return status == StatusRejected
	}
	return false
}

// ProposalPhaseCommand 处理人在提议页把提议改到某个阶段。
//
//   - voting 投票中：清掉处理人结论；投票期已过的重新开放 ProposalVotingPeriod；已有结论的工单重开为处理中
//   - planned 待做：结论记为待做，投票就此结束；已有结论的工单重开为处理中
//   - done 已上线：工单改为已解决，Note 作为解决说明发给提议人
//   - declined 未通过：结论记为未通过，投票就此结束，工单改为不采纳，Note 作为不采纳理由告知提议人
//   - closed 已结束：清掉处理人结论，工单改为已关闭
type ProposalPhaseCommand struct {
	Phase string `json:"phase"`
	Note  string `json:"note,omitempty"`
}

// ProposalAdminQuery 管理端提议列表。
type ProposalAdminQuery struct {
	AppID *int64
	Phase string // 空为全部
	Sort  string // latest（默认）/ want / votes
	Page  int
	Limit int
}

// ProposalPhaseCounts 管理端提议列表的分阶段计数（页签用）。
type ProposalPhaseCounts map[string]int64
