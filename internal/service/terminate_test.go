package service

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/openovax/syskit/internal/domain"
)

// The tests that matter for termination are the refusals: a kill that
// happens when it should have been refused is not a bug a person recovers
// from.

// terminateSystem is a platform under the test's control.
type terminateSystem struct {
	processes []domain.Process
	getErr    error
	signalErr error

	signalled []domain.TerminationKind
	signalPID []int32
	calls     int
}

func (s *terminateSystem) ListProcesses(context.Context) ([]domain.Process, error) {
	return append([]domain.Process(nil), s.processes...), nil
}

func (s *terminateSystem) GetProcess(_ context.Context, pid int32) (*domain.Process, error) {
	if s.getErr != nil {
		return nil, s.getErr
	}
	for _, process := range s.processes {
		if process.PID == pid {
			copied := process
			return &copied, nil
		}
	}
	return nil, domain.ErrProcessNotFound
}

func (s *terminateSystem) KillProcess(context.Context, int32) error { return domain.ErrUnsupported }

func (s *terminateSystem) TerminateProcess(_ context.Context, pid int32, kind domain.TerminationKind) error {
	s.calls++
	if s.signalErr != nil {
		return s.signalErr
	}
	s.signalled = append(s.signalled, kind)
	s.signalPID = append(s.signalPID, pid)
	return nil
}

func newTerminatorForTest(processes ...domain.Process) (*Terminator, *terminateSystem) {
	system := &terminateSystem{processes: processes}
	terminator := NewTerminator(system)
	// The owning user is fixed so that the test does not depend on who runs
	// it.
	terminator.current = func() (string, error) { return "dev", nil }
	return terminator, system
}

func TestTerminateAsksPolitelyFirst(t *testing.T) {
	terminator, system := newTerminatorForTest(domain.Process{PID: 42, Name: "node", Username: "dev"})

	result, err := terminator.Terminate(context.Background(), 42, time.Time{}, domain.TerminateAsk)
	if err != nil {
		t.Fatalf("Terminate: %v", err)
	}
	if result.PID != 42 || result.Process != "node" || result.Kind != domain.TerminateAsk {
		t.Errorf("result %+v, want the polite request for PID 42 named node", result)
	}
	if len(system.signalled) != 1 || system.signalled[0] != domain.TerminateAsk {
		t.Errorf("signalled %v, want one polite request", system.signalled)
	}
}

func TestTerminateRefusesAProcessThatTookItsPIDsPlace(t *testing.T) {
	// A PID the system reused names another program: the one the person
	// confirmed is gone, and ending its successor would answer a question
	// nobody asked.
	started := time.Date(2026, time.April, 1, 9, 0, 0, 0, time.UTC)
	terminator, system := newTerminatorForTest(domain.Process{
		PID: 42, Name: "node", Username: "dev",
		StartTime: started.Add(time.Minute),
	})

	_, err := terminator.Terminate(context.Background(), 42, started, domain.TerminateAsk)
	if !errors.Is(err, domain.ErrProcessNotFound) {
		t.Fatalf("err = %v, want a refusal: the confirmed process is gone", err)
	}
	if system.calls != 0 {
		t.Errorf("%d signals sent, want none: another program holds the PID now", system.calls)
	}
}

func TestTerminateAcceptsTheConfirmedProcess(t *testing.T) {
	started := time.Date(2026, time.April, 1, 9, 0, 0, 0, time.UTC)
	terminator, system := newTerminatorForTest(domain.Process{
		PID: 42, Name: "node", Username: "dev", StartTime: started,
	})

	if _, err := terminator.Terminate(context.Background(), 42, started, domain.TerminateAsk); err != nil {
		t.Fatalf("Terminate: %v", err)
	}
	if len(system.signalled) != 1 {
		t.Errorf("signalled %v, want one polite request", system.signalled)
	}
}

func TestTerminateRefusesAnotherUsersProcess(t *testing.T) {
	terminator, system := newTerminatorForTest(domain.Process{PID: 42, Name: "launchd", Username: "root"})

	_, err := terminator.Terminate(context.Background(), 42, time.Time{}, domain.TerminateForce)
	if !errors.Is(err, domain.ErrNotOwned) {
		t.Fatalf("err = %v, want a refusal", err)
	}
	if system.calls != 0 {
		t.Errorf("%d signals sent, want none: the refusal must come before the signal", system.calls)
	}
}

func TestTerminateRefusesAProcessWhoseOwnerIsUnknown(t *testing.T) {
	// A process whose owner could not be read is one whose owner cannot be
	// proven. Treating that as permission would make the rule mean nothing.
	terminator, system := newTerminatorForTest(domain.Process{PID: 42, Name: "mystery", Username: ""})

	_, err := terminator.Terminate(context.Background(), 42, time.Time{}, domain.TerminateAsk)
	if !errors.Is(err, domain.ErrNotOwned) {
		t.Fatalf("err = %v, want a refusal for an unknown owner", err)
	}
	if system.calls != 0 {
		t.Errorf("%d signals sent, want none", system.calls)
	}
}

func TestTerminateRefusesItself(t *testing.T) {
	self := int32(os.Getpid())
	terminator, system := newTerminatorForTest(domain.Process{PID: self, Name: "SysKit", Username: "dev"})

	_, err := terminator.Terminate(context.Background(), self, time.Time{}, domain.TerminateAsk)
	if !errors.Is(err, ErrTerminatingSelf) {
		t.Fatalf("err = %v, want a refusal to end this process", err)
	}
	if system.calls != 0 {
		t.Errorf("%d signals sent, want none", system.calls)
	}
}

func TestTerminateRefusesAnInvalidPID(t *testing.T) {
	terminator, system := newTerminatorForTest()
	for _, pid := range []int32{0, -1} {
		if _, err := terminator.Terminate(context.Background(), pid, time.Time{}, domain.TerminateAsk); err == nil {
			t.Errorf("PID %d was accepted", pid)
		}
	}
	if system.calls != 0 {
		t.Errorf("%d signals sent for invalid PIDs, want none", system.calls)
	}
}

func TestTerminateReportsAProcessThatIsGone(t *testing.T) {
	terminator, _ := newTerminatorForTest()
	_, err := terminator.Terminate(context.Background(), 999, time.Time{}, domain.TerminateAsk)
	if !errors.Is(err, domain.ErrProcessNotFound) {
		t.Errorf("err = %v, want not found", err)
	}
}

func TestTerminateReportsThePlatformsRefusal(t *testing.T) {
	terminator, system := newTerminatorForTest(domain.Process{PID: 42, Name: "node", Username: "dev"})
	system.signalErr = domain.ErrUnsupportedTermination

	_, err := terminator.Terminate(context.Background(), 42, time.Time{}, domain.TerminateAsk)
	if !errors.Is(err, domain.ErrUnsupportedTermination) {
		t.Errorf("err = %v, want the platform's refusal passed through", err)
	}
}

func TestTerminateStopsWhenTheCallerGivesUp(t *testing.T) {
	terminator, system := newTerminatorForTest(domain.Process{PID: 42, Name: "node", Username: "dev"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := terminator.Terminate(ctx, 42, time.Time{}, domain.TerminateAsk)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want cancellation", err)
	}
	if system.calls != 0 {
		t.Errorf("%d signals sent after the caller gave up, want none", system.calls)
	}
}

func TestSameUserAcceptsWindowsAccountForms(t *testing.T) {
	tests := []struct {
		owner string
		self  string
		want  bool
	}{
		{"dev", "dev", true},
		{`DESKTOP-1\dev`, "dev", true},
		{`DESKTOP-1\dev`, `DESKTOP-1\dev`, true},
		{"root", "dev", false},
		{`OTHER\root`, "dev", false},
		{"", "dev", false},
	}
	for _, tt := range tests {
		if got := sameUser(tt.owner, tt.self); got != tt.want {
			t.Errorf("sameUser(%q, %q) = %v, want %v", tt.owner, tt.self, got, tt.want)
		}
	}
}

func TestSameUserRefusesAnotherDomainWithTheSameAccount(t *testing.T) {
	// Windows names accounts DOMAIN\user. A bare "dev" may name the same
	// account, but another domain's "dev" is a different person, and ending
	// their process is the boundary this check exists to hold.
	tests := []struct {
		owner string
		self  string
		want  bool
	}{
		{"dev", "dev", true},
		{`DESKTOP-1\dev`, "dev", true},
		{`DESKTOP-1\dev`, `DESKTOP-1\dev`, true},
		{`DESKTOP-1\dev`, `DESKTOP-2\dev`, false},
		{`OTHER\dev`, "dev", true},
		{"dev", `DESKTOP-1\dev`, true},
		{`DESKTOP-1\dev`, "root", false},
	}
	for _, tt := range tests {
		if got := sameUser(tt.owner, tt.self); got != tt.want {
			t.Errorf("sameUser(%q, %q) = %v, want %v", tt.owner, tt.self, got, tt.want)
		}
	}
}
