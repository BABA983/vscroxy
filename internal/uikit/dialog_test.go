package uikit

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// A dialog's panel carries the title the caller gives Modal, so assistive
// technology announces what opened, not just an unnamed dialog.
func TestModalNamesItsPanel(t *testing.T) {
	open := ui.NewSignal(true)
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(Theme(false))
		Modal(open, "Delete 3 requests?", func() {
			DialogColumn(DialogSmall).Children(func() {
				DialogTitle("Delete 3 requests?")
				DialogFooter().Children(func() {
					SecondaryButton("Cancel")
					DestructiveButton("Delete")
				})
			})
		})
	}, 640, 400)
	tt.Frame()
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleDialog {
			if a.Name != "Delete 3 requests?" {
				t.Fatalf("dialog name = %q, want its title", a.Name)
			}
			return
		}
	}
	t.Fatal("the modal did not expose a dialog")
}

// A confirmation starts on its primary action, so Enter chooses it; Escape
// cancels. A destructive primary starts on Cancel, as macOS does, and the
// dialog is an alert dialog named by its title and described by its message.
func TestConfirmDialogKeyboardAndDangerFocus(t *testing.T) {
	// build asks o, recording in got which choice ran; each choice closes it.
	build := func(open *ui.Signal[bool], got *string, o ConfirmOptions) func() {
		answer := func(name string) func() {
			return func() { *got = name; open.Set(false) }
		}
		o.OnPrimary, o.OnSecondary, o.OnCancel = answer("primary"), answer("secondary"), answer("cancel")
		return func() {
			c := ui.Current()
			c.SetTheme(Theme(false))
			ConfirmDialog(open, func() ConfirmOptions { return o })
		}
	}

	t.Run("Enter chooses the primary", func(t *testing.T) {
		open, got := ui.NewSignal(true), ""
		o := ConfirmOptions{Title: "Save changes?", Message: "The draft is not on disk.", Primary: "Save", Secondary: "Don't Save", Cancel: "Cancel"}
		tt := ui.NewTester(build(open, &got, o), 640, 400)
		tt.Frame()
		if !tt.Focused("Save") {
			t.Fatalf("the focus is not on Save; access=%v", tt.AccessAll())
		}
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if got != "primary" || open.Peek() || tt.HasText("Save changes?") {
			t.Fatalf("Enter chose %q (open=%v), want the primary and closed", got, open.Peek())
		}
	})

	t.Run("Escape cancels", func(t *testing.T) {
		open, got := ui.NewSignal(true), ""
		o := ConfirmOptions{Title: "Save changes?", Message: "The draft is not on disk.", Primary: "Save", Cancel: "Cancel"}
		tt := ui.NewTester(build(open, &got, o), 640, 400)
		tt.Frame()
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if got != "cancel" || open.Peek() {
			t.Fatalf("Escape chose %q (open=%v), want cancel and closed", got, open.Peek())
		}
	})

	t.Run("a destructive primary leaves the focus on Cancel", func(t *testing.T) {
		open, got := ui.NewSignal(true), ""
		const title, message = "Delete 3 requests?", "Their files are removed from the library."
		o := ConfirmOptions{Title: title, Message: message, Severity: SeverityDanger, Primary: "Delete", Cancel: "Cancel", PrimaryDanger: true}
		tt := ui.NewTester(build(open, &got, o), 640, 400)
		tt.Frame()
		if !tt.Focused("Cancel") {
			t.Fatalf("the focus is not on Cancel; access=%v", tt.AccessAll())
		}
		alert, ok := tt.AccessByRole(ui.RoleAlertDialog, title)
		if !ok {
			t.Fatalf("no alert dialog named %q; access=%v", title, tt.AccessAll())
		}
		if alert.Description != message {
			t.Fatalf("alert description = %q, want %q", alert.Description, message)
		}
		// A destructive primary is one button, not a PrimaryButton left
		// behind under the DestructiveButton that replaced it.
		n := 0
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleButton && a.Name == o.Primary {
				n++
			}
		}
		if n != 1 {
			t.Fatalf("%d buttons named %q, want one", n, o.Primary)
		}
	})
}

// Closing a confirmation gives the focus back to the control that opened
// it, so a keyboard user goes on where they were.
func TestConfirmDialogRestoresTheOpenersFocus(t *testing.T) {
	open := ui.NewSignal(false)
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(Theme(false))
		PrimaryButton("Delete").OnClick(func() { open.Set(true) })
		// A choice without a function only closes the question.
		ConfirmDialog(open, func() ConfirmOptions {
			return ConfirmOptions{Title: "Delete it?", Primary: "Delete", Cancel: "Cancel"}
		})
	}, 640, 400)
	tt.Frame()
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	if !open.Peek() {
		t.Fatal("the confirmation did not open")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if open.Peek() {
		t.Fatal("Escape did not close the confirmation")
	}
	if !tt.Focused("Delete") {
		t.Fatalf("the focus did not go back to the opener; access=%v", tt.AccessAll())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
}
