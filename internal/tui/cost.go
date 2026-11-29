package tui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/sedatbilece/ocak/internal/provider"
)

// Cloud cost tracking and the session budget (PLAN.md C3). Each cloud reply
// reports its cost; the session total is compared with
// cloud.max_session_usd (0 = no limit). When it is reached the running turn
// stops and new messages are refused until the user raises the limit for
// this session with /budget.

// addCost records one cloud request and reports whether the session budget
// is now spent.
func (m *Model) addCost(u provider.Usage) bool {
	m.lastCost = u.CostUSD
	m.sessionCost += u.CostUSD
	m.cloudRequests++
	if u.PromptTokens > 0 {
		m.cacheFrac = float64(u.CachedTokens) / float64(u.PromptTokens)
	}
	return m.overBudget()
}

// budgetLimit is the session limit in USD, or 0 for none.
func (m Model) budgetLimit() float64 {
	if m.cfg.Cloud.MaxSessionUSD <= 0 {
		return 0
	}
	return m.cfg.Cloud.MaxSessionUSD + m.budgetExtra
}

func (m Model) overBudget() bool {
	limit := m.budgetLimit()
	return limit > 0 && m.sessionCost >= limit
}

func (m Model) budgetMessage() string {
	return fmt.Sprintf("session budget reached: $%.4f spent of $%.2f (cloud.max_session_usd). "+
		"Type /budget to allow another $%.2f for this session, or /budget <usd> for a specific amount.",
		m.sessionCost, m.budgetLimit(), m.cfg.Cloud.MaxSessionUSD)
}

// runBudgetCommand handles "/budget" (raise by max_session_usd) and
// "/budget <usd>" (raise by that amount). The config file is not changed.
func (m *Model) runBudgetCommand(args []string) {
	if m.cfg.Cloud.MaxSessionUSD <= 0 {
		m.addEntry(entryNote, fmt.Sprintf("no session budget is set (cloud.max_session_usd = 0); spent so far: $%.4f", m.sessionCost))
		return
	}
	add := m.cfg.Cloud.MaxSessionUSD
	if len(args) > 0 {
		v, err := strconv.ParseFloat(strings.TrimPrefix(args[0], "$"), 64)
		if err != nil || v <= 0 {
			m.addEntry(entryError, "usage: /budget [usd], e.g. /budget 1.50")
			return
		}
		add = v
	}
	m.budgetExtra += add
	note := fmt.Sprintf("session budget raised to $%.2f for this session ($%.4f spent)", m.budgetLimit(), m.sessionCost)
	if m.heldMessage != "" && m.ta.Value() == "" {
		m.ta.SetValue(m.heldMessage)
		m.heldMessage = ""
		note += "; your unsent message is back in the input — press Enter to send it"
	}
	m.addEntry(entryNote, note)
}

// formatUSD renders costs with enough digits for cheap requests:
// $0.0042, $0.38, $18.62.
func formatUSD(v float64) string {
	switch {
	case v == 0:
		return "$0"
	case v < 0.01:
		return fmt.Sprintf("$%.4f", v)
	case v < 1:
		return fmt.Sprintf("$%.3f", v)
	default:
		return fmt.Sprintf("$%.2f", v)
	}
}
