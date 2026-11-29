package app

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

// The session lists name the event on their second line: an MQTT message's
// topic, a Socket.IO event, or an SSE event type that is not the default.
// A lifecycle row already says its name on the first line, so it keeps the
// plain sequence and facts.
func TestEventRowsNameTheirEvent(t *testing.T) {
	for _, c := range []struct {
		screen, want, absent string
	}{
		{"editor-mqtt", "#3 · sensors/kitchen/temperature · 15:04:07.000 · QoS 1 · 39 B", "#1 · Connected"},
		{"editor-socketio", "#2 · question · #7 · 15:04:06.000 · 17 B", "#1 · Connected"},
		{"sse-session", "#2 · price · 15:04:06.000 · 64 B", "#3 · message"},
	} {
		t.Run(c.screen, func(t *testing.T) {
			g := NewGallery(c.screen)
			if g == nil {
				t.Fatalf("%s is not a gallery screen", c.screen)
			}
			defer g.Close()
			tt := ui.NewTester(g.View, 1280, 800)
			tt.SetLocale("en-US")
			tt.Frame()
			texts := tt.Texts()
			found := false
			for _, text := range texts {
				if strings.Contains(text, c.want) {
					found = true
				}
				if strings.Contains(text, c.absent) {
					t.Fatalf("a row names an event twice: %q", text)
				}
			}
			if !found {
				t.Fatalf("no row says %q: %q", c.want, texts)
			}
		})
	}
}

// A long topic keeps its start and its last level, which names the message:
// the levels between them become one ellipsis rather than a cut in the middle
// of the last level.
func TestMQTTTopicLabelKeepsItsLastLevel(t *testing.T) {
	long := "factory/line-7/west-wing/kiln/zone-3/temperature/sensor-probe/fahrenheit/value"
	got := mqttTopicLabel(long)
	if n := utf8.RuneCountInString(got); n != mqttTopicWidth {
		t.Fatalf("%q is %d runes, want %d", got, n, mqttTopicWidth)
	}
	if !strings.HasPrefix(got, "factory/line-7") || !strings.HasSuffix(got, "…/value") {
		t.Fatalf("%q does not keep the start and the last level", got)
	}
	if strings.Contains(got, "fahrenheit") {
		t.Fatalf("%q keeps a level the ellipsis should replace", got)
	}
	short := "sensors/kitchen/temperature"
	if got := mqttTopicLabel(short); got != short {
		t.Fatalf("a short topic became %q", got)
	}
}
