package desktopui

import (
	"strings"
	"testing"
)

// The toast's colour says what it is: green for a success, red for an
// error. The bar beside the text carries the tint.
func TestToastColorsTellSuccessFromError(t *testing.T) {
	h := newHarness(t, nil)
	t.Cleanup(h.app.Close)

	h.app.notifySuccess("saved")
	h.tester.Frame()
	rect, ok := h.tester.Find("saved")
	if !ok {
		t.Fatalf("the success toast is missing: %v", h.texts())
	}
	// It shows at the top, not the bottom.
	if rect.Y > 200 {
		t.Fatalf("the toast sits at y=%.0f, want the top of the window", rect.Y)
	}
	image := h.tester.Image()
	r, g, b, _ := image.At(int(rect.X)-12, int(rect.Y+rect.H/2)).RGBA()
	if !(g > r && g > b) {
		t.Fatalf("the success toast is not green: %d,%d,%d", r>>8, g>>8, b>>8)
	}

	h.app.notifyError("failed")
	h.tester.Frame()
	rect, ok = h.tester.Find("failed")
	if !ok {
		t.Fatalf("the error toast is missing: %v", h.texts())
	}
	image = h.tester.Image()
	r, g, b, _ = image.At(int(rect.X)-12, int(rect.Y+rect.H/2)).RGBA()
	if !(r > g && r > b) {
		t.Fatalf("the error toast is not red: %d,%d,%d", r>>8, g>>8, b>>8)
	}
}

// The toast's close button still works although its face passes clicks
// through to the page.
func TestAToastClosesFromItsButton(t *testing.T) {
	h := newHarness(t, nil)
	t.Cleanup(h.app.Close)
	h.app.notifyError("failed")
	h.tester.Frame()
	if err := h.tester.Click(h.app.strings.Common.Close); err != nil {
		t.Fatalf("the close button is not reachable: %v", err)
	}
	h.tester.Frame()
	if h.hasText("failed") {
		t.Fatalf("the toast stayed: %v", h.texts())
	}
}

// A message with no spaces to wrap at still stays inside the window.
func TestALongToastStaysInsideTheWindow(t *testing.T) {
	h := newHarness(t, nil)
	t.Cleanup(h.app.Close)
	long := strings.Repeat("A", 400)
	h.app.notifyInfo(long)
	h.tester.Frame()
	rect, ok := h.tester.Find(toastTitle(long))
	if !ok {
		t.Fatalf("the long toast is missing: %v", h.texts())
	}
	if rect.X < 0 || rect.X+rect.W > 1280 {
		t.Fatalf("the long toast runs out of the window: %v", rect)
	}
	if _, ok := h.tester.Find(h.app.strings.Common.Close); !ok {
		t.Fatal("the long toast pushed its close button out of the window")
	}
}

// A copy says what was copied, not its whole value: a public key has no
// spaces to wrap at and would run past the toast.
func TestCopyToastNamesTheThingNotItsValue(t *testing.T) {
	h := newHarness(t, nil)
	t.Cleanup(h.app.Close)
	h.app.copyValue("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExample", "公钥")
	if got, want := lastNotice(h.app), h.app.strings.Chrome.Copied+": 公钥"; got != want {
		t.Fatalf("notice = %q, want %q", got, want)
	}
}

// A build without a clipboard keeps its copy buttons silent rather than
// reporting a copy that never happened.
func TestCopyWithoutAClipboardSaysNothing(t *testing.T) {
	h := newHarness(t, nil)
	t.Cleanup(h.app.Close)
	h.app.Clipboard = nil
	h.app.copyValue("pid-42", "PID")
	if got := lastNotice(h.app); got != "" {
		t.Fatalf("notice = %q, want none", got)
	}
}
