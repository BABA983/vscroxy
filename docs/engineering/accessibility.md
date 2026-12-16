# Native accessibility and IME acceptance

## Automated checks

Run from the repository root with Go and the desktop build dependencies installed:

```sh
go test ./internal/app -count=1 -v -run '^Test(SearchReplaceAccessibility|FolderRenameIME|CatalogsMatch|UIScreensUseTheCatalog)$'
go tool mygo i18n check .
```

`TestSearchReplaceAccessibility` mounts the sidebar inputs and the real Replace All
confirmation over temporary saved data. It reads MyGo's accessibility tree in
English and Simplified Chinese at 100% and 150% kit text size, not display zoom.
It checks names, roles, nonempty visible bounds, Shift+Tab to reach the disclosure,
Space to expand, Enter to open the dialog, Tab to wrap to Cancel and Escape to
restore focus without changing the saved body. The old
chevron was a clickable column with no named, focusable disclosure.

`TestFolderRenameIME` drives the inline folder editor. It sends Enter during
`Compose("dian", 4)` before committing `店` with `Type`, then sends a separate
Enter to save `New店`. The intermediate name `New` must never be saved.
MyGo Tester filters Enter while text is marked, simulating the OS input method.
It cannot tell whether a platform sends
an extra Enter **after** clearing preedit.

## Desktop checks still require a real input method and screen reader

Use a disposable profile and `go run ./cmd/vscroxy`. Create a collection named
`Shop` with one saved request whose body contains `token` twice. No network
request is needed. Repeat in English and 简体中文 at default and 150% system text
size, restarting after each change. Record the OS, screen reader, input method,
language and actual scale. Use VoiceOver on macOS, NVDA on Windows or Orca on Linux.

1. Press Cmd/Ctrl+Shift+F and search for `token`. Shift+Tab from **Search
   Everywhere / 全局搜索** to **Toggle Replace / 切换替换输入框**. Expect a visible
   focus ring and a collapsed disclosure. Press Space to expand, Enter to collapse
   and Cmd/Ctrl+Shift+U to reopen. Check the announced state follows each change.
2. Tab to **Replace with / 替换为**, type `scope`, then focus **Replace All /
   全部替换** and press Enter. Expect a named alert dialog with **Replace / 替换**
   focused. Tab and Shift+Tab must stay inside. Press Escape, then repeat with
   **Cancel / 取消**. Both should return focus to the opener and leave `token`
   intact. Check labels, focus rings and text for clipping at both sizes.
3. In the collection tree choose Rename on `Shop`. Select all, type `New`, switch
   to a Chinese IME and compose `dian`. Use a mode in which Enter accepts the
   highlighted `店` candidate. The editor should remain focused with `New店` and
   the saved name should still be `Shop`. Press Enter again and reopen the
   collection to verify `New店`. If Enter commits raw pinyin, record that mode
   separately and also try the IME's normal candidate key.
