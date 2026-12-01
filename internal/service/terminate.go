package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/user"
	"strings"
	"time"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/ports"
)

// Terminator ends processes, under one rule that every platform inherits:
// SysKit only ends processes the current user owns, and it asks politely
// first.
//
// The rule lives here rather than in each adapter because a boundary that
// is re-decided per platform drifts. It is also the reason the app never
// elevates itself: ending someone else's process is not a feature to
// unlock, it is a thing this tool does not do.
type Terminator struct {
	processes ports.ProcessProvider
	current   func() (string, error)
	now       func() time.Time
}

// NewTerminator returns a terminator over the process provider.
func NewTerminator(processes ports.ProcessProvider) *Terminator {
	return &Terminator{
		processes: processes,
		current:   currentUsername,
		now:       time.Now,
	}
}

// SetCurrentUserForTest fixes the user the terminator compares against.
// It exists so that a test can speak about "this user's processes" without
// depending on who runs the suite; production reads the real account.
func (t *Terminator) SetCurrentUserForTest(name string) {
	t.current = func() (string, error) { return name, nil }
}

// currentUsername is who this process runs as, which decides whose
// processes it may end.
func currentUsername() (string, error) {
	account, err := user.Current()
	if err != nil {
		return "", err
	}
	return account.Username, nil
}

// ErrTerminatingSelf is returned for this very process: ending the tool
// from inside the tool leaves nobody to report the result.
var ErrTerminatingSelf = errors.New("refusing to terminate SysKit itself")

// Terminate asks a process to exit and reports what happened.
//
// It checks, in this order: that the PID is one, that it is not this
// process, that the process is the one the caller saw, that it exists and
// belongs to this user, and only then that the platform can carry out the
// request. Checking the platform last means a person who asks to end their
// own process on Linux gets the truth about their process, not a message
// about the operating system.
//
// expectStart is when the process the caller confirmed started, as the read
// that asked for the confirmation reported it: a PID the system reused in
// the meantime already names another program, and ending that program would
// be an answer to a question nobody asked. A zero time is a caller that has
// no identity to compare, as one confirming a group by its PIDs alone.
func (t *Terminator) Terminate(ctx context.Context, pid int32, expectStart time.Time, kind domain.TerminationKind) (domain.Termination, error) {
	if pid <= 0 {
		return domain.Termination{}, fmt.Errorf("invalid PID %d: must be positive", pid)
	}
	if int(pid) == os.Getpid() {
		return domain.Termination{}, ErrTerminatingSelf
	}
	if err := ctx.Err(); err != nil {
		return domain.Termination{}, err
	}

	result, err := t.processes.GetProcess(ctx, pid)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return domain.Termination{}, ctxErr
	}
	if err != nil && result == nil {
		return domain.Termination{}, err
	}
	if result == nil {
		return domain.Termination{}, domain.ErrProcessNotFound
	}
	if !expectStart.IsZero() && !result.StartTime.IsZero() && !result.StartTime.Equal(expectStart) {
		return domain.Termination{}, fmt.Errorf("%w: PID %d now names a process that started at %s",
			domain.ErrProcessNotFound, pid, result.StartTime.Format(time.RFC3339))
	}

	// Ownership is checked before the platform is asked to do anything:
	// the answer is the same whether or not this system would have allowed
	// it, and it must not depend on the process still being alive.
	if err := t.checkOwnership(result.Username); err != nil {
		return domain.Termination{}, err
	}

	if err := t.processes.TerminateProcess(ctx, pid, kind); err != nil {
		return domain.Termination{}, err
	}
	return domain.Termination{PID: pid, Process: result.Name, Kind: kind}, nil
}

// checkOwnership reports whether this user may end a process owned by
// owner.
//
// An empty owner is a refusal, not a pass: a process whose owner could not
// be read is one whose owner cannot be proven, and ending it anyway would
// make the rule mean nothing.
func (t *Terminator) checkOwnership(owner string) error {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return fmt.Errorf("%w: the process's owner could not be read", domain.ErrNotOwned)
	}
	self, err := t.current()
	if err != nil {
		return fmt.Errorf("%w: this user could not be read: %v", domain.ErrNotOwned, err)
	}
	if !sameUser(owner, self) {
		return fmt.Errorf("%w: it belongs to %s, and SysKit may end only %s's processes",
			domain.ErrNotOwned, owner, self)
	}
	return nil
}

// sameUser compares two user names as the platforms report them. Windows
// reports accounts as DOMAIN\user while os/user may give either form, so a
// suffix match after the domain is accepted; elsewhere the names must be
// equal.
func sameUser(owner, self string) bool {
	if owner == self {
		return true
	}
	// Windows reports accounts as DOMAIN\user. A bare "user" may name the
	// same account, but "OTHERDOMAIN\user" never does: accepting any domain
	// with the right account name would end another domain's process, which
	// is the boundary this function exists to hold.
	ownerDomain, ownerName, ownerHasDomain := splitDomain(owner)
	selfDomain, selfName, selfHasDomain := splitDomain(self)
	if ownerName != selfName {
		return false
	}
	switch {
	case !ownerHasDomain:
		return true // "user" against "DOMAIN\user": the local form
	case !selfHasDomain:
		return true // the caller is bare, the process names its domain
	default:
		return strings.EqualFold(ownerDomain, selfDomain)
	}
}

// splitDomain separates "DOMAIN\user" into its parts.
func splitDomain(name string) (domain, account string, hasDomain bool) {
	index := strings.LastIndex(name, `\`)
	if index < 0 {
		return "", name, false
	}
	return name[:index], name[index+1:], true
}
