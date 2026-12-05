package app

import (
	"image/color"
	"math"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/baba983/vscroxy/internal/applog"
	"github.com/baba983/vscroxy/internal/async"
	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/traycat"
	"github.com/egoist/mygo"
)

// frameRate is the prototype's drawing rate, and the rate of the ship's
// clips.
const frameRate = 12

// trayAnimator draws the menu bar cat. Frames are rasterized at 12 fps only
// while a reaction plays or the pupils change; between reactions it draws one
// still PNG and both timers are cancelled, so an idle menu bar ticks nothing.
type trayAnimator struct {
	reaction trayReaction
	renderer *traycat.Renderer
	epoch    time.Time
	animate  bool
	// live says a tray exists, so the capture goroutine may post arrivals.
	live atomic.Bool
	// traffic counts arrivals since the last main-thread update; posted
	// keeps one update in flight, so a burst is one notification.
	traffic atomic.Int64
	posted  atomic.Bool

	timer   *async.IntervalTimer
	wake    *async.RunOnceScheduler
	running bool
	wakeAt  float64 // the event wake is scheduled for, in seconds
	runner  func() error

	last     trayStill
	haveLast bool
}

// trayStill is what an unchanging icon shows, so repeated state updates do
// not replace an identical image.
type trayStill struct {
	closed   bool
	dilation float64
	body     [3]float64
	dark     bool
	template bool
}

// startTrayAnimation prepares the clock and the two timers. The interval
// timer is cancelled until something moves; the run-once scheduler carries
// only the next steady flick, relax deadline or held flick.
func (a *app) startTrayAnimation() {
	anim := &a.trayAnim
	anim.renderer = traycat.NewRenderer()
	anim.epoch = a.timerClock().Now()
	anim.reaction.init()
	anim.wakeAt = math.Inf(-1)
	anim.runner = func() error {
		a.onMain(func() { a.tickTray(a.trayNow()) })
		return nil
	}
	anim.timer = async.NewIntervalTimer(anim.runner, time.Second/frameRate, async.WithClock(a.timerClock()))
	anim.timer.Cancel()
	anim.wake = async.NewRunOnceScheduler(anim.runner, time.Hour, async.WithClock(a.timerClock()))
	anim.live.Store(true)
}

// stopTrayAnimation stops both timers for good as the app quits.
func (a *app) stopTrayAnimation() {
	anim := &a.trayAnim
	anim.live.Store(false)
	if anim.timer != nil {
		anim.timer.Dispose()
	}
	if anim.wake != nil {
		anim.wake.Dispose()
	}
}

// trayNow is the reaction engine's clock: seconds since the tray was made.
func (a *app) trayNow() time.Duration { return a.timerClock().Now().Sub(a.trayAnim.epoch) }

// updateTrayAnimation hands the app's state to the cat: capture, recording,
// paused requests, Reduce Motion and the animation switch. It runs on the
// main thread, from syncTray and from the breakpoint paths.
func (a *app) updateTrayAnimation() {
	if a.tray.tray == nil || a.trayAnim.renderer == nil {
		return
	}
	anim := &a.trayAnim
	anim.animate = runtime.GOOS == "darwin" && a.trayAnimation && !mygo.Theme.Preferences().ReduceMotion
	now := a.trayNow()
	anim.reaction.setMode(a.trayBaseMode(), a.pendingBreakpoints(), now.Seconds(), anim.animate)
	a.tickTray(now)
}

// trayBaseMode is which of the three resting states the app is in; a paused
// request takes over from all of them.
func (a *app) trayBaseMode() trayMode {
	if a.srv == nil || !a.srv.Running() {
		return trayStopped
	}
	if a.recordingPaused {
		return trayPaused
	}
	return trayRecording
}

// pendingBreakpoints counts the paused exchanges whose pause has not ended,
// the one on screen and the queue behind it. A timeout or a decision from
// another client closes Done; the queue drain drops those entries only while
// a frame is drawn, which a hidden window does not do, so the count reads
// Done itself. Main thread only.
func (a *app) pendingBreakpoints() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	count := 0
	if breakpointPending(a.bp) {
		count++
	}
	for i := range a.bps {
		if breakpointPending(&a.bps[i]) {
			count++
		}
	}
	return count
}

// breakpointPending reports whether bp's pause is still waiting. A nil Done
// is a breakpoint with no watcher (tests construct those); an open Done is a
// live pause, and a closed one has ended.
func breakpointPending(bp *capture.Breakpoint) bool {
	if bp == nil {
		return false
	}
	if bp.Done == nil {
		return true
	}
	select {
	case <-bp.Done:
		return false
	default:
		return true
	}
}

// noteTrayTraffic tells the cat that flows arrived. It is called from the
// capture goroutine, so it only counts and asks the main thread to react;
// one update is in flight however large the burst.
func (a *app) noteTrayTraffic() {
	anim := &a.trayAnim
	if !anim.live.Load() {
		return
	}
	anim.traffic.Add(1)
	if !anim.posted.CompareAndSwap(false, true) {
		return
	}
	if a.win == nil {
		anim.posted.Store(false)
		return
	}
	a.win.Update(func() {
		anim.posted.Store(false)
		n := anim.traffic.Swap(0)
		if n == 0 {
			return
		}
		now := a.trayNow().Seconds()
		anim.reaction.traffic(now, int(n))
		a.tickTray(a.trayNow())
	})
}

// tickTray advances the cat, draws what it looks like now and arranges the
// next wake. A playing reaction runs the 12 fps timer; a still image stops it
// and arms only the next scheduled event. Main thread only.
func (a *app) tickTray(now time.Duration) {
	anim := &a.trayAnim
	if a.tray.tray == nil || anim.renderer == nil {
		return
	}
	secs := now.Seconds()
	anim.reaction.advance(secs)
	a.drawTray(secs)
	if anim.reaction.busy(secs) {
		anim.wake.Cancel()
		anim.wakeAt = math.Inf(-1)
		if !anim.running {
			anim.timer.CancelAndSet(anim.runner, time.Second/frameRate)
			anim.running = true
		}
		return
	}
	if anim.running {
		anim.timer.Cancel()
		anim.running = false
	}
	at, ok := anim.reaction.nextEvent(secs)
	if !ok {
		anim.wake.Cancel()
		anim.wakeAt = math.Inf(-1)
		return
	}
	if anim.wake.IsScheduled() && anim.wakeAt == at {
		return
	}
	anim.wake.Cancel()
	wait := time.Duration((at - secs) * float64(time.Second))
	if wait < time.Millisecond {
		wait = time.Millisecond
	}
	anim.wake.Schedule(wait)
	anim.wakeAt = at
}

// drawTray draws the reaction's current frame. On macOS it is a template
// image, so the system tints it; on Windows and Linux, where template images
// are not tinted, the ink follows the bar's appearance and only still frames
// are drawn.
func (a *app) drawTray(now float64) {
	anim := &a.trayAnim
	f := anim.reaction.frame(now)
	template := runtime.GOOS == "darwin"
	dark := template || a.tray.tray.Dark()
	ink := color.RGBA{A: 255}
	if dark {
		ink = color.RGBA{R: 255, G: 255, B: 255, A: 255}
	}
	still := len(f.Impulses) == 0
	key := trayStill{closed: f.Closed, dilation: f.Dilation, body: f.Body, dark: dark, template: template}
	if still && anim.haveLast && key == anim.last {
		return
	}
	data, err := anim.renderer.PNG(f, traycat.Size, ink)
	if err != nil {
		applog.For("app").Warn("tray cat frame", "err", err)
		return
	}
	if err := a.tray.tray.SetIcon(data, template); err != nil {
		applog.For("app").Warn("tray icon", "err", err)
		return
	}
	anim.last, anim.haveLast = key, still
}

// setTrayAnimation keeps the General switch and settles the cat at once:
// still images when off, animation again when on.
func (a *app) setTrayAnimation(on bool) {
	if a.trayAnimation == on {
		return
	}
	a.trayAnimation = on
	a.bypassSettingsSave()
	if err := a.persistSettings(); err != nil {
		return
	}
	a.updateTrayAnimation()
}

// trayIcon draws one frame for the tray's first icon, before the system can
// tell the bar's appearance.
func (a *app) trayIcon(f traycat.Frame) []byte {
	data, err := a.trayAnim.renderer.PNG(f, traycat.Size, color.RGBA{A: 255})
	if err != nil {
		applog.For("app").Warn("tray cat icon", "err", err)
		return nil
	}
	return data
}
