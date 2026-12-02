package desktopui

import (
	"sync"

	"github.com/egoist/mygo/ui"
)

// The window's icons, written as SVG outlines on a 16-unit grid with a
// 1.5-unit stroke so that they sit at the weight of the text beside them.
//
// They are parsed once, on first use: an icon is a few hundred bytes of
// path data, and re-parsing it every frame would show up in the frame time
// of a table that redraws while a person scrolls.

var (
	iconOnce sync.Once

	iconSearch   *ui.SVG
	iconRefresh  *ui.SVG
	iconExport   *ui.SVG
	iconSettings *ui.SVG
	iconFolder   *ui.SVG
	iconFile     *ui.SVG
	iconPort     *ui.SVG
	iconHosts    *ui.SVG
	iconProcess  *ui.SVG
	iconNetwork  *ui.SVG
	iconHandle   *ui.SVG
	iconTerminal *ui.SVG
	iconOverview *ui.SVG
	iconChevron  *ui.SVG
	iconSidebar  *ui.SVG
	iconApp      *ui.SVG
	iconCopy     *ui.SVG
	iconSpinner  *ui.SVG
	iconStop     *ui.SVG
	iconInfo     *ui.SVG
	iconLogo     *ui.SVG
)

// icons parses them all, once.
func icons() {
	iconOnce.Do(func() {
		iconSearch = icon(`<circle cx="7" cy="7" r="4.5"/><path d="M10.5 10.5 L14 14"/>`)
		iconRefresh = icon(`<path d="M13.5 8a5.5 5.5 0 1 1-1.7-4"/><path d="M13.5 1.5v3h-3"/>`)
		iconExport = icon(`<path d="M8 11V2.5"/><path d="M5 5.5 8 2.5l3 3"/><path d="M2.5 10.5v2a1 1 0 0 0 1 1h9a1 1 0 0 0 1-1v-2"/>`)
		// Three sliders rather than a spoked circle, which read as a sun
		// rather than as a setting to change.
		iconSettings = icon(`<path d="M2 4h2.3M7.3 4h6.7M2 8h6.3M11.3 8h2.7M2 12h2.1M7.1 12h6.9"/>` +
			`<circle cx="5.8" cy="4" r="1.5"/><circle cx="9.8" cy="8" r="1.5"/><circle cx="5.2" cy="12" r="1.5"/>`)
		iconFolder = icon(`<path d="M1.5 4.5a1 1 0 0 1 1-1h3l1.5 2h5.5a1 1 0 0 1 1 1v5a1 1 0 0 1-1 1h-10a1 1 0 0 1-1-1z"/>`)
		iconFile = icon(`<path d="M3.5 1.5h5l4 4v9h-9z"/><path d="M8.5 1.5v4h4"/>`)
		// A plug, because a port is where a connection attaches; the
		// crosshair it had read as "locate".
		iconPort = icon(`<path d="M5.5 1.5v3M10.5 1.5v3"/><path d="M4 4.5h8v2a4 4 0 0 1-8 0z"/><path d="M8 10.5v4"/>`)
		// A host: two machines in a rack, distinct from Files' document.
		iconHosts = icon(`<rect x="2.5" y="2" width="11" height="4.5" rx="1"/><rect x="2.5" y="9.5" width="11" height="4.5" rx="1"/><circle cx="5" cy="4.25" r="0.7"/><circle cx="5" cy="11.75" r="0.7"/>`)
		iconProcess = icon(`<rect x="1.5" y="2.5" width="13" height="9" rx="1"/><path d="M5.5 14.5h5"/><path d="M8 11.5v3"/>`)
		iconNetwork = icon(`<circle cx="8" cy="8" r="6"/><path d="M2 8h12"/><path d="M8 2c2 2 2 10 0 12M8 2c-2 2-2 10 0 12"/>`)
		iconHandle = icon(`<path d="M6.5 9.5 9.5 6.5"/><path d="M7 4.5l1-1a2.8 2.8 0 0 1 4 4l-1 1"/><path d="M9 11.5l-1 1a2.8 2.8 0 0 1-4-4l1-1"/>`)
		iconTerminal = icon(`<path d="M2 3.5h12v9H2z"/><path d="M4.5 6.5l2 1.5-2 1.5"/><path d="M8.5 9.5h3"/>`)
		iconOverview = icon(`<rect x="1.5" y="1.5" width="5.5" height="5.5" rx="1"/><rect x="9" y="1.5" width="5.5" height="5.5" rx="1"/><rect x="1.5" y="9" width="5.5" height="5.5" rx="1"/><rect x="9" y="9" width="5.5" height="5.5" rx="1"/>`)
		iconChevron = icon(`<path d="M6 4l4 4-4 4"/>`)
		iconCopy = icon(`<rect x="5.5" y="5.5" width="8" height="8" rx="1.5"/><path d="M10.5 5.5v-2a1 1 0 0 0-1-1h-6a1 1 0 0 0-1 1v6a1 1 0 0 0 1 1h2"/>`)
		iconApp = icon(`<rect x="2" y="2" width="5" height="5" rx="1"/><rect x="9" y="2" width="5" height="5" rx="1"/><rect x="2" y="9" width="5" height="5" rx="1"/><rect x="9" y="9" width="5" height="5" rx="1"/>`)
		iconSidebar = icon(`<rect x="1.5" y="2.5" width="13" height="11" rx="1.5"/><path d="M6.5 2.5v11"/>`)
		iconSpinner = icon(`<path d="M8 1.5a6.5 6.5 0 1 0 6.5 6.5"/>`)
		iconStop = icon(`<rect x="3.5" y="3.5" width="9" height="9" rx="1.5"/>`)
		iconInfo = icon(`<circle cx="8" cy="8" r="6"/><path d="M8 7v4"/><circle cx="8" cy="5" r="0.6"/>`)
		// The app's own mark, in the colors the app icon is drawn from
		// rather than currentColor: the plate stays dark in both
		// appearances, as the icon on a dock or in a window list does.
		iconLogo = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16">` +
			`<rect x="0.96" y="0.96" width="14.08" height="14.08" rx="3.2" fill="#1C1C1E"/>` +
			`<polyline points="2.88,8.32 5.44,8.32 6.72,4.8 8.64,11.84 9.92,8.32 13.12,8.32"` +
			` fill="none" stroke="#4ED18C" stroke-width="1.44" stroke-linecap="round" stroke-linejoin="round"/>` +
			`</svg>`))
	})
}

// icon builds a stroked outline icon from path data on the 16-unit grid.
//
// Stroke rather than fill keeps the weight even across shapes, and
// currentColor lets one icon serve both appearances and both the normal
// and the accent text colour.
func icon(paths string) *ui.SVG {
	data := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16">` +
		`<g fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">` +
		paths + `</g></svg>`
	return ui.MustParseSVG([]byte(data))
}

// pageIcon is the sidebar's icon for a page.
func pageIcon(id string) *ui.SVG {
	icons()
	switch id {
	case "processes":
		return iconProcess
	case "ports":
		return iconPort
	case "network":
		return iconNetwork
	case "files":
		return iconFile
	case "hosts":
		return iconHosts
	case "ssh":
		return iconTerminal
	case "handles":
		return iconHandle
	case "settings":
		return iconSettings
	default:
		return iconOverview
	}
}
