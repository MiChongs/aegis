package service

import (
	"testing"

	ticketdomain "aegis/internal/domain/ticket"
)

func TestTicketConsoleLink(t *testing.T) {
	for _, tc := range []struct {
		kind string
		want string
	}{
		{ticketdomain.KindTicket, "/feedback?kind=ticket&id=42"},
		{"", "/feedback?kind=ticket&id=42"},
		{ticketdomain.KindFeedback, "/feedback?id=42"},
	} {
		for _, base := range []string{"", "https://console.example.com"} {
			svc := &TicketService{}
			if base != "" {
				svc.notify = &NotifyHub{consoleBaseURL: base}
			}
			if got := svc.ticketConsoleLink(42, tc.kind); got != base+tc.want {
				t.Errorf("kind=%q base=%q: got %q, want %q", tc.kind, base, got, base+tc.want)
			}
		}
	}
}
