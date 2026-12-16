# Workbench startup

`internal/app` wires desktop features to a window. Each `app` owns one
`startupRunner`. A contribution is a Go callback with a stable `module.action`
ID, a phase and an optional performance mark. Keep the callback and cleanup
with the feature; pass dependencies directly. No package `init` or global
registry is involved.

| Owner and ID | Registered by | Phase | Lifetime |
| --- | --- | --- | --- |
| Diagnostics: `diagnostics.uiWatchdog` | `firstFrame` in `startup.go` | `blockStartup` | `startupLifetime` stops sampling on quit |
| Playground: `playground.startServer` | `newApp` after library seeding | `afterFirstFrame` | `stopPlayground` closes the server on quit |
| Desktop shell: `shell.setDockIcon` | `Run` before `WhenReady` | `afterFirstFrame` | One native call, then `dock_icon_done` |

## Choose the latest phase that works

`blockStartup` runs synchronously during the first armed view build, before
paint. Keep it short. The watchdog must observe UI stalls from that point.
Settings and library restoration still happen directly in `newApp`: the
first view needs the data, including the seeded Playground collection.

`afterFirstFrame` runs on the UI thread after the first frame. `RunOnMain`
executes inline on that thread, and a post during mount can run before paint.
Instead, a one-shot `ui.OnFrame` posts to the window context. The next turn
records `first_frame_drawn` before starting the server and setting the icon.
Disposing the startup lifetime before delivery skips the work. A gallery or
test view that never arms startup opens no listener. Project watching and
control startup still belong to `WhenReady`; their marks do not schedule them.

## Register once per app

Use `a.startup.register(phase, startupStep{id: "module.action", run: a.method})`.
Use a fixed `mark` only when diagnostics need a completion time.

Each phase closes registration before invoking its first callback. Callbacks
run in registration order, outside the lock, so an early callback can register
later work. Repeating a phase does nothing. Duplicate IDs across either phase
and registrations for a closed phase panic as programming errors.

`internal/arch` checks transitive imports: only the desktop and gallery hosts
may reach `internal/app` or the native MyGo root. Drawing helpers can use
`mygo/ui` without owning a window. Keep engines usable from the CLI and MCP.

Run `go test ./internal/arch` and `go test ./internal/app -run 'Startup|FirstFrame'`.
The frame test uses a temporary data root and MyGo's Tester queue, without
sleeping or replacing main-thread dispatch.
