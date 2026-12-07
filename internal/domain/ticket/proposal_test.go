package ticket

import (
	"testing"
	"time"
)

func TestProposalPhase(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	future := now.Add(time.Hour)
	past := now.Add(-time.Hour)
	resolved := past
	cases := []struct {
		name       string
		status     string
		resolvedAt *time.Time
		decision   string
		want       int64
		unwant     int64
		endsAt     time.Time
		phase      string
	}{
		{"投票期内不论票数都是投票中", StatusOpen, nil, "", 0, 9, future, ProposalVoting},
		{"截止时刻本身算期满", StatusProcessing, nil, "", 3, 1, now, ProposalPlanned},
		{"期满想要多进待做", StatusPending, nil, "", 5, 4, past, ProposalPlanned},
		{"期满票数相同不通过", StatusOpen, nil, "", 2, 2, past, ProposalDeclined},
		{"期满没人投不通过", StatusOpen, nil, "", 0, 0, past, ProposalDeclined},
		{"已解决即已上线，投票期内也是", StatusResolved, &resolved, "", 0, 5, future, ProposalDone},
		{"解决后自动关闭仍是已上线", StatusClosed, &resolved, "", 1, 0, past, ProposalDone},
		{"未解决就关闭算已结束", StatusClosed, nil, "", 9, 0, past, ProposalClosed},
		{"不采纳算已结束", StatusRejected, nil, "", 9, 0, future, ProposalClosed},
		{"撤销算已结束", StatusCancelled, nil, "", 9, 0, future, ProposalClosed},
		{"处理人定为待做，票数不够也是待做", StatusProcessing, nil, ProposalDecisionPlanned, 0, 9, past, ProposalPlanned},
		{"处理人定为待做，投票期内也是待做", StatusProcessing, nil, ProposalDecisionPlanned, 0, 0, future, ProposalPlanned},
		{"定为待做后解决即已上线", StatusResolved, &resolved, ProposalDecisionPlanned, 0, 0, past, ProposalDone},
		{"定为待做后关闭算已结束", StatusClosed, nil, ProposalDecisionPlanned, 9, 0, past, ProposalClosed},
		{"处理人定为未通过的不采纳是未通过", StatusRejected, nil, ProposalDecisionDeclined, 9, 0, past, ProposalDeclined},
		{"定为未通过后重开按票数判定", StatusProcessing, nil, ProposalDecisionDeclined, 5, 1, past, ProposalPlanned},
		{"定为未通过后撤销算已结束", StatusCancelled, nil, ProposalDecisionDeclined, 0, 0, past, ProposalClosed},
	}
	for _, c := range cases {
		got := ProposalPhase(c.status, c.resolvedAt, c.decision, c.want, c.unwant, c.endsAt, now)
		if got != c.phase {
			t.Errorf("%s: got %s, want %s", c.name, got, c.phase)
		}
	}
}

func TestProposalPublic(t *testing.T) {
	for phase, public := range map[string]bool{
		ProposalVoting: true, ProposalPlanned: true, ProposalDone: true,
		ProposalDeclined: false, ProposalClosed: false,
	} {
		if ProposalPublic(phase) != public {
			t.Errorf("%s: public = %v", phase, !public)
		}
	}
}

func TestNewProposalStats(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	stats := NewProposalStats(&Ticket{Status: StatusOpen}, "", 1, 3, now.Add(-time.Minute), now)
	if stats.Phase != ProposalDeclined || stats.PhaseText != "未通过" || stats.Public || stats.Decided {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	decided := NewProposalStats(&Ticket{Status: StatusProcessing}, ProposalDecisionPlanned, 0, 3, now.Add(-time.Minute), now)
	if decided.Phase != ProposalPlanned || !decided.Public || !decided.Decided {
		t.Fatalf("unexpected decided stats: %+v", decided)
	}
	// 结论已被状态盖过（定为未通过后又重开）就不算处理人定的
	stale := NewProposalStats(&Ticket{Status: StatusProcessing}, ProposalDecisionDeclined, 0, 3, now.Add(-time.Minute), now)
	if stale.Phase != ProposalDeclined || stale.Decided {
		t.Fatalf("unexpected stale stats: %+v", stale)
	}
}
