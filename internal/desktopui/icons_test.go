package desktopui

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/openovax/syskit/internal/desktop"
)

// Every page gets its own icon: two pages sharing one makes the sidebar a
// guess, whatever their labels say.
func TestSidebarIconsAreDistinct(t *testing.T) {
	seen := make(map[*ui.SVG]string, len(desktop.TabIDs))
	for _, id := range desktop.TabIDs {
		icon := pageIcon(id)
		if icon == nil {
			t.Errorf("%s has no icon", id)
			continue
		}
		if other, ok := seen[icon]; ok {
			t.Errorf("%s and %s share an icon", id, other)
		}
		seen[icon] = id
	}
}
