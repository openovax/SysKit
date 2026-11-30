package i18n

import "testing"

func TestProcessStateNamesBothLanguages(t *testing.T) {
	tests := map[string]struct{ en, zh string }{
		"sleep":     {"Sleeping", "休眠"},
		"running":   {"Running", "运行中"},
		"S":         {"Sleeping", "休眠"},
		"R":         {"Running", "运行中"},
		"zombie":    {"Zombie", "僵尸"},
		"suspended": {"Suspended", "已挂起"},
	}
	for state, want := range tests {
		if got := english.ProcessStateName(state); got != want.en {
			t.Errorf("%q in English is %q, want %q", state, got, want.en)
		}
		if got := zhHans.ProcessStateName(state); got != want.zh {
			t.Errorf("%q in Chinese is %q, want %q", state, got, want.zh)
		}
	}
}

func TestAnUnknownProcessStateIsShownAsReported(t *testing.T) {
	// A state this build has no word for is still more useful than
	// "unknown": it is what the platform said.
	if got := english.ProcessStateName("uninterruptible"); got != "uninterruptible" {
		t.Errorf("unknown state reads %q, want it passed through", got)
	}
	if got := english.ProcessStateName(""); got != "" {
		t.Errorf("empty state reads %q, want nothing", got)
	}
}
