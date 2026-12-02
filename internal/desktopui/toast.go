package desktopui

import (
	"github.com/egoist/mygo/ui"
)

// toastTitle keeps a message readable in its box: a value with no spaces,
// such as a key's line, is cut rather than run past the window. The whole
// message stays in the app's last message for a report or a test.
func toastTitle(message string) string {
	const limit = 160
	runes := []rune(message)
	if len(runes) <= limit {
		return message
	}
	return string(runes[:limit-1]) + "…"
}

// toastViewport draws the app's messages at the top centre: green for a
// success, red for an error, the accent for information. The centre stays
// off the page header's actions at either end; a toast goes away on its
// own, and the close button lets a long error be dismissed early.
func (a *App) toastViewport(c *ui.Context, p palette) {
	s := a.strings
	width, _ := c.Size()
	ui.ToastViewportBase(c, func(viewport ui.Element, toasts []ui.Toast) {
		// The base viewport pins its children to the bottom; start puts
		// them at the top, and the alignment centres each one.
		viewport.Justify(ui.Start).Padding(16).Gap(8).AlignItems(ui.Center)
		for _, toast := range toasts {
			parts := ui.ToastBase(c, toast)
			tint := p.accent()
			switch toast.Type {
			case "success":
				tint = p.success()
			case "error":
				tint = p.danger()
			}
			// Pass-through: the toast's face does not take a click, so the
			// page under it stays usable; the close button still does.
			box := parts.Root.Row().Gap(10).AlignItems(ui.Center).
				MaxWidth(width*0.6).Padding(10, 14).Radius(8).
				Background(p.surface()).TextColor(p.text()).
				Border(1, tint).PassThrough()
			box.Children(func() {
				ui.Box(c).Width(3).Height(26).Radius(2).Background(tint).PassThrough()
				ui.Column(c).Shrink(1).Gap(2).PassThrough().Children(func() {
					ui.Text(c, toastTitle(toast.Title)).FontSize(13).TextColor(tint).PassThrough()
					if toast.Description != "" {
						ui.Text(c, toast.Description).FontSize(11).TextColor(p.muted()).PassThrough()
					}
				})
				closeButton := parts.CloseButton().Shrink(0).Padding(2, 5).Radius(4).
					Label(s.Common.Close)
				closeButton.Children(func() {
					ui.Text(c, "×").FontSize(14).TextColor(p.muted())
				})
			})
		}
	})
}
