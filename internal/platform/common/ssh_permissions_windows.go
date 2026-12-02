//go:build windows

package common

import (
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/openovax/syskit/internal/domain"
	"github.com/openovax/syskit/internal/platform/childproc"
)

// allowedKeySIDs are the principals ssh for Windows accepts on a private
// key: the key's owner (read from the token), SYSTEM, and the
// Administrators group. Anyone else granted access makes the key too open.
func allowedKeySIDs() map[string]bool {
	allowed := map[string]bool{"S-1-5-18": true, "S-1-5-32-544": true}
	if sid := currentUserSID(); sid != "" {
		allowed[sid] = true
	}
	return allowed
}

// currentUserSID is the account this process runs as, in SID form: a
// string that compares and prints the same in every system language.
var currentUserSID = sync.OnceValue(func() string {
	token, err := windows.OpenCurrentProcessToken()
	if err != nil {
		return ""
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil || user.User.Sid == nil {
		return ""
	}
	return user.User.Sid.String()
})

// KeyPermissions reads the key file's DACL and reports an allowed entry
// for anyone but the owner, SYSTEM or Administrators. The system's own
// error messages are localized, so the note is the SID rather than a name.
func (p *SSHFileProvider) KeyPermissions(path string) (domain.PermState, string) {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return domain.PermUnknown, ""
	}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil {
		return domain.PermUnknown, ""
	}
	allowed := allowedKeySIDs()
	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			return domain.PermUnknown, ""
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || ace.Mask == 0 {
			continue
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if who := sid.String(); !allowed[who] {
			return domain.PermOpen, who
		}
	}
	return domain.PermOK, ""
}

// SecurePrivateKey leaves a key readable by its owner alone, through icacls
// with the account's SID, which does not depend on the system language.
// The reset clears explicit grants from anyone else - /grant:r replaces only
// the named SID's entry - and the inheritance sweep drops the parent's.
func (p *SSHFileProvider) SecurePrivateKey(path string) error {
	sid := currentUserSID()
	if sid == "" {
		return fmt.Errorf("the current user's SID could not be read")
	}
	reset := exec.Command("icacls", path, "/reset")
	childproc.Hide(reset)
	if out, err := reset.CombinedOutput(); err != nil {
		return fmt.Errorf("icacls: %w: %s", err, strings.TrimSpace(string(out)))
	}
	tighten := exec.Command("icacls", path, "/inheritance:r", "/grant:r", "*"+sid+":F")
	childproc.Hide(tighten)
	out, err := tighten.CombinedOutput()
	if err != nil {
		return fmt.Errorf("icacls: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
