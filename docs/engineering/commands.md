# Why a shortcut did or did not run

`resolveShortcut` in `internal/app/action.go` is the window dispatcher's decision,
not a second binding table. In a local test or debugger, on the UI thread with
the main window mounted, inspect the first result without calling the second:

```go
key := keybindingOf("app.shortcuts")
decision, _ := resolveShortcut(a.actions(), key, ui.Current().FocusTakesText(), runtime.GOOS)
menu := a.nativeMenuDecision(pick(a.actions(), "app.shortcuts"))
```

`a.actions()` shares one `commandContext` build per model tick with the menu
and command palette. It includes grouped actions. Focus can move between ticks,
so the window and native menu read it at delivery. Do not cache the handler:
it closes over this pass's target. The decision carries only a command ID,
alternate-binding flag, owner and reason. Never log keys, labels, field contents,
or the action list. There is no event recorder or persisted trace.

## Read the owner

The first enabled match with a handler wins, including alternate bindings. For
example, Start and Stop share Cmd/Ctrl+period. When neither can run, the first
match explains the disabled key. The dispatcher never retries a later binding
after yielding to text.

| Owner | Meaning |
| --- | --- |
| `unbound` | No global binding matched. A view may still own the key. |
| `outside-content` | Native menu only: focus is outside the main content, for example in a sheet. |
| `tool` | Native menu only: the foreground Settings tool owns Save. |
| `text` | The focused field or editor owns the binding, or Windows reported a possible AltGr chord. The native accelerator disappears; explicit menu and palette actions retain their own enabled state. |
| `disabled` | The action reports the same `why()` as the palette, or lacks a handler. |
| `command` | The second result is the exact handler that `runShortcutKey` runs via `act`. |

MyGo can consume a key in a focused widget or hold window shortcuts behind a
modal before the callback fires. The native menu requires content focus; a
window shortcut can still arrive when nothing has focus. This probe explains the global binding, not
individual widget handlers or OS events. Settings tools route native Save to
the tool separately. A tab menu can also target a different draft via `actionsFor`.

## Reproduce locally

```sh
go test ./internal/app -run 'Test(ShortcutDecision|ShortcutHelpYieldsToTextFocus|KeybindingOwnersAreUnique|BreakpointModalKeysResolveThePause)' -count=1 -v
```

`TestShortcutDecisionWindow` compares Stop with the native menu and palette,
focuses the body editor, presses Cmd/Ctrl+/, then opens the sheet by explicit
menu click and tries New Request behind it. `TestShortcutDecisionOrder` checks
the alternate binding, Windows AltGr and registry order without a Windows host.
