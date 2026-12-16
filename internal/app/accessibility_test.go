package app

import (
	"fmt"
	"testing"

	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/egoist/mygo/ui"
)

func TestSearchReplaceAccessibility(t *testing.T) {
	for _, lang := range []struct{ tag, query, toggle, field, all, replace, cancel string }{
		{"en-US", "Search Everywhere", "Toggle Replace", "Replace with", "Replace All", "Replace", "Cancel"},
		{"zh-Hans", "全局搜索", "切换替换输入框", "替换为", "全部替换", "替换", "取消"},
	} {
		for _, scale := range []float32{1, 1.5} {
			t.Run(fmt.Sprintf("%s/%g", lang.tag, scale), func(t *testing.T) {
				a, first := searchReplaceFixture(t)
				prepareSearch(t, a, "token", "scope")
				previous := uikit.TextScale()
				t.Cleanup(func() { uikit.SetTextScale(previous) })
				uikit.SetTextScale(scale)
				tt := newTester(t, func() {
					theme := uikit.Theme(false)
					ui.Current().SetTheme(theme)
					a.searchInputs(theme)
					a.searchReplaceConfirm()
				}, 640, 400)
				setLocale(t, tt, lang.tag)
				tt.Frame()
				control := func(role ui.AccessRole, name string) ui.AccessInfo {
					t.Helper()
					n, ok := tt.AccessByRole(role, name)
					if !ok || n.Bounds.W <= 0 || n.Bounds.H <= 0 {
						t.Fatalf("missing visible role %v named %q", role, name)
					}
					return n
				}
				control(ui.RoleTextField, lang.query)
				if d := control(ui.RoleDisclosure, lang.toggle); d.Expanded || !d.Focusable {
					t.Fatal("expected a collapsed, focusable disclosure")
				}
				if err := tt.Focus(lang.query); err != nil {
					t.Fatal(err)
				}
				tt.Key(ui.Shift, ui.KeyTab)
				if !control(ui.RoleDisclosure, lang.toggle).Focused {
					t.Fatal("Shift+Tab skipped the disclosure")
				}
				tt.Key(0, ui.KeySpace)
				if !control(ui.RoleDisclosure, lang.toggle).Expanded || !a.searchAll.replace.open {
					t.Fatal("Space did not expand Replace")
				}
				control(ui.RoleTextField, lang.field)
				control(ui.RoleButton, lang.all)
				if err := tt.Focus(lang.all); err != nil {
					t.Fatal(err)
				}
				tt.Key(0, ui.KeyEnter)
				control(ui.RoleAlertDialog, lang.all)
				if !control(ui.RoleButton, lang.replace).Focused {
					t.Fatal("focus did not enter the confirmation")
				}
				tt.Key(0, ui.KeyTab)
				if !control(ui.RoleButton, lang.cancel).Focused {
					t.Fatal("Tab did not wrap to Cancel")
				}
				tt.Key(0, ui.KeyEscape)
				if a.searchAll.replace.confirmOpen || !control(ui.RoleButton, lang.all).Focused || savedBody(t, a, first.ID) != first.Body {
					t.Fatal("Escape must return focus to Replace All without writing")
				}
			})
		}
	}
}

func TestFolderRenameIME(t *testing.T) {
	a, _ := searchReplaceFixture(t)
	a.startFolderRename("Shop")
	tt := newTester(t, func() { a.folderName("Shop", "Shop", nil) }, 320, 80)
	setLocale(t, tt, "zh-Hans")
	tt.Frame()
	if n, ok := tt.AccessByRole(ui.RoleTextField, "重命名 Shop"); !ok || !n.Focused {
		t.Fatal("rename field did not take focus")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("New")
	tt.Compose("dian", 4)
	// Tester filters Enter while marked text is active, standing in for the OS.
	tt.Key(0, ui.KeyEnter)
	if a.folderRename.path != "Shop" || a.requests[0].Collection != "Shop" {
		t.Fatal("candidate Enter committed the folder rename")
	}
	tt.Type("店")
	if a.folderRename.name != "New店" {
		t.Fatalf("committed draft = %q", a.folderRename.name)
	}
	tt.Key(0, ui.KeyEnter)
	if a.folderRename.path != "" || a.requests[0].Collection != "New店" {
		t.Fatal("ordinary Enter did not rename the folder")
	}
}
