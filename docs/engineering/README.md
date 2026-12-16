# Building a native MyGo workbench

Start with a saved request. Open the command palette, type `?`, choose
Requests, and open a result. Edit the draft, switch tabs and come back.
The search field is transient; the edit belongs to the document. Closing a
view, cancelling a task and finishing a task are three different events.

## Trace the interaction

| Question | Read | Source |
| --- | --- | --- |
| Can a service wait until after the first frame? | [Startup phases](workbench.md) | [Startup runner](../../internal/app/startup_phases.go) |
| Who handles a key while an editor has focus? | [Shortcut decisions](commands.md) | [Dispatcher](../../internal/app/action.go) |
| How does `?` switch search scope without closing the palette? | [Quick access and settings](search-settings.md) | [Providers](../../internal/app/palette_search.go) |
| Which copy owns an unsaved edit? | [Working copies](documents.md) | [Document tests](../../internal/app/request_document_test.go) |
| How do we know a cancelled worker actually exited? | [Resource ownership](lifecycle.md) | [Session tests](../../internal/app/session_lifetime_test.go) |

## Check a change locally

Run these examples from the repository root with the desktop build dependencies
installed. The tests use synthetic data and do not need a live capture.

```sh
go test ./internal/app -run 'QuickAccess|PaletteLongPath|WorkingCopy|SessionLifetime|ShortcutDecision' -count=1
go test ./internal/arch ./internal/uikit ./internal/gallery
```

- Use [action rows](components.md) when an input or label shares space with fixed actions.
- Distinguish [snapshots from live bindings](reactivity.md) and check for diagnostics after unmounting.
- Check [layout and visible pixels](ui-testing.md) at both window sizes and while resizing.
- Test [keyboard navigation, input methods and accessible names](accessibility.md) separately from visual alignment.
- Compare [model updates and repaint costs](performance.md) before changing signal granularity.
