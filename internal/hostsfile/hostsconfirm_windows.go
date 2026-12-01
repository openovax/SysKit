//go:build windows

package hostsfile

import (
	"fmt"
	"strings"

	"golang.org/x/sys/windows"
)

// confirmApply shows what the elevated write will do before it does it. The
// system's consent prompt names this program and nothing else, and any
// process of this user can ask for this helper, so a person who approved
// "SysKit" should still see the file and the content being written.
func confirmApply(hostsPath string, content []byte) bool {
	preview := previewText(content, 6, 100)
	text := fmt.Sprintf("SysKit will write the hosts file:\n\n%s\n\n%d bytes  SHA-256 %s\n\n%s",
		hostsPath, len(content), Hash(content), preview)
	body, err := windows.UTF16PtrFromString(text)
	if err != nil {
		return false
	}
	caption, err := windows.UTF16PtrFromString("SysKit · hosts")
	if err != nil {
		return false
	}
	const (
		mbOKCancel    = 0x00000001
		mbIconWarning = 0x00000030
		mbTopmost     = 0x00040000
		idOK          = 1
	)
	choice, _ := windows.MessageBox(0, body, caption, mbOKCancel|mbIconWarning|mbTopmost)
	return choice == idOK
}

// previewText shows the first lines of the content without a BOM, each cut to
// its width, so the confirmation reads as the file and not a hash alone.
func previewText(content []byte, lines, width int) string {
	text := strings.TrimPrefix(string(content), bomUTF8)
	parts := strings.Split(text, "\n")
	if len(parts) > lines {
		parts = parts[:lines]
	}
	for index, part := range parts {
		part = strings.TrimRight(part, "\r")
		runes := []rune(part)
		if len(runes) > width {
			part = string(runes[:width]) + "…"
		}
		parts[index] = part
	}
	return strings.Join(parts, "\n")
}
