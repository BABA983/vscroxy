package app

import (
	"io"
	"log/slog"
	"net"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/baba983/vscroxy/internal/request"
	"github.com/baba983/vscroxy/internal/uikit"
	"github.com/baba983/vscroxy/locales"
	"github.com/egoist/mygo/ui"
	mqtt "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/hooks/auth"
	"github.com/mochi-mqtt/server/v2/listeners"
)

func startAppMQTTBroker(t *testing.T) string {
	t.Helper()
	server := mqtt.New(&mqtt.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err := server.AddHook(new(auth.AllowHook), nil); err != nil {
		t.Fatal(err)
	}
	tcp := listeners.NewTCP(listeners.Config{ID: "tcp", Address: "127.0.0.1:0"})
	if err := server.AddListener(tcp); err != nil {
		t.Fatal(err)
	}
	if err := server.Serve(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })
	return tcp.Address()
}

// startAppTCPProxy forwards to target and can drop every live connection,
// which looks like a network loss to both ends.
func startAppTCPProxy(t *testing.T, target string) (string, func()) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var conns []net.Conn
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			upstream, err := net.Dial("tcp", target)
			if err != nil {
				_ = client.Close()
				continue
			}
			mu.Lock()
			conns = append(conns, client, upstream)
			mu.Unlock()
			go func() {
				_, _ = io.Copy(upstream, client)
				_ = upstream.Close()
				_ = client.Close()
			}()
			go func() {
				_, _ = io.Copy(client, upstream)
				_ = client.Close()
				_ = upstream.Close()
			}()
		}
	}()
	drop := func() {
		mu.Lock()
		for _, conn := range conns {
			_ = conn.Close()
		}
		conns = nil
		mu.Unlock()
	}
	t.Cleanup(func() {
		_ = listener.Close()
		drop()
	})
	return listener.Addr().String(), drop
}

func waitMQTT(t *testing.T, s *mqttSession, what string, check func() bool) {
	t.Helper()
	changed := s.changedSignal
	if changed == nil {
		if check() {
			return
		}
		t.Fatal("the MQTT session has no change signal")
	}
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	for {
		if check() {
			return
		}
		select {
		case <-changed:
		case <-s.done:
		case <-timer.C:
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func TestMQTTSessionConnectsPublishesAndSubscribes(t *testing.T) {
	address := startAppMQTTBroker(t)
	input := request.Request{Protocol: "MQTT", URL: "mqtt://" + address, MQTT: request.MQTTConfig{
		Version: request.MQTT5, ClientID: "app-session",
		Topics:   []request.MQTTTopic{{Name: "app/#", QoS: 1}},
		Messages: []request.MQTTMessage{{Topic: "app/out", Payload: "hello", Type: "text", QoS: 1}},
	}}
	scope := request.Context{}
	prepared, cfg, err := input.PrepareMQTT(scope, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := openMQTTSession(prepared.URL, input, scope, nil, cfg, nil, false, nil, nil, nil)
	t.Cleanup(s.stop)
	waitMQTT(t, s, "connection", func() bool { return s.snapshot().ready })
	waitMQTT(t, s, "subscription", func() bool { return len(s.snapshot().subscriptions) == 1 })
	s.publish(request.MQTTPublish{Topic: "app/out", Payload: []byte("hello"), QoS: 1}, "greeting")
	waitMQTT(t, s, "outgoing event", func() bool {
		for _, e := range s.snapshot().events {
			if e.direction == "Out" && e.name == "app/out" && string(e.payload) == "hello" {
				return true
			}
		}
		return false
	})
	snapshot := s.snapshot()
	if snapshot.clientID != "app-session" || snapshot.state != "Connected" {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	var connected bool
	for _, e := range snapshot.events {
		if e.direction == "System" && e.name == "Connected" && strings.Contains(e.note, "MQTT 5.0") {
			connected = true
		}
	}
	if !connected {
		t.Fatalf("no Connected event: %+v", snapshot.events)
	}
}

func TestMQTTDocumentRoundTripsThroughLibrary(t *testing.T) {
	a := libraryApp(t)
	clean, auto := false, true
	document := request.MQTTConfig{
		Version: request.MQTT5, ClientID: "vscroxy-roundtrip", KeepAlive: 45, ConnectTimeoutMs: 7000,
		CleanStart: &clean, AutoReconnect: &auto,
		Properties: request.MQTTConnectProperties{SessionExpiry: 60, UserProperties: []request.MQTTProperty{{Key: "app", Value: "demo"}}},
		Topics:     []request.MQTTTopic{{Name: "sensors/+/temp", QoS: 1, SubscriptionIdentifier: 9}},
		Messages:   []request.MQTTMessage{{Name: "Publish", Topic: "sensors/out", Payload: `{"ok":true}`, Type: "json", QoS: 2, Retain: true}},
		Will: request.MQTTWill{Enabled: true, Topic: "clients/gone", Payload: "bye", Type: "text", QoS: 1,
			Properties: request.MQTTWillProperties{WillDelay: 30}},
	}
	r := savedRequest{ID: "mqtt-1", Name: "Telemetry", Collection: "Shop", Protocol: "MQTT",
		URL: "mqtts://broker.example.com:8883", Method: "GET", MQTT: document}
	if err := a.writeLibrary([]savedRequest{r}, []request.Folder{{Path: "Shop"}}); err != nil {
		t.Fatal(err)
	}
	loaded, _, _, err := loadLibrary(a.library.root)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded) != 1 || loaded[0].Protocol != "MQTT" || loaded[0].URL != r.URL {
		t.Fatalf("loaded = %+v", loaded)
	}
	if !reflect.DeepEqual(loaded[0].MQTT, document) {
		t.Fatalf("MQTT config after reload = %+v, want %+v", loaded[0].MQTT, document)
	}
}

// The MQTT subscription form fits its pane at 1024 and at 1280: a row with no
// room for the topic, its actions and their 8-point gaps wraps onto a second
// line rather than shrinking the topic to its label or drawing a select past
// the pane's divider.
func TestMQTTSubscriptionFormStaysInsideItsPane(t *testing.T) {
	names := map[string]bool{
		"Add topic": true, "Subscribe listed": true, "Unsubscribe all": true,
		"Topic filter": true, "Topic QoS": true, "On connect": true,
		"Remove topic 1": true, "Remove topic 2": true,
		"No local": true, "Retain as published": true, "Retain handling": true,
		"Subscription identifier": true,
		"Property key":            true, "Property value": true, "Remove property 1": true, "Add property": true,
	}
	for _, size := range []struct {
		screen        string
		width, height int
	}{{"editor-mqtt-narrow", 1024, 700}, {"editor-mqtt", 1280, 800}} {
		t.Run(size.screen, func(t *testing.T) {
			g := NewGallery(size.screen)
			if g == nil {
				t.Fatalf("%s is not a gallery screen", size.screen)
			}
			defer g.Close()
			tt := newTester(t, g.View, float32(size.width), float32(size.height))
			setLocale(t, tt, "en-US")
			tt.Frame()
			tab, ok := tt.Find("MQTT editor: Connection")
			if !ok {
				t.Fatal("the MQTT editor's tabs are not drawn")
			}
			// The pane ends at the first splitter to the right of its tabs.
			var right float32
			for _, n := range tt.AccessAll() {
				if n.Role == ui.RoleSplitter && n.Bounds.H > 200 && n.Bounds.X > tab.X &&
					(right == 0 || n.Bounds.X < right) {
					right = n.Bounds.X
				}
			}
			if right == 0 {
				t.Fatal("the MQTT pane's divider is not drawn")
			}
			var controls []ui.Rect
			for _, n := range tt.AccessAll() {
				if !names[n.Name] {
					continue
				}
				b := n.Bounds
				controls = append(controls, b)
				if b.X < tab.X-0.5 || b.X+b.W > right+0.5 {
					t.Errorf("%s ends at %.1f, outside its pane %.1f..%.1f", n.Name, b.X+b.W, tab.X, right)
				}
				if n.Name == "Topic filter" && b.W < uikit.WidthField-0.5 {
					t.Errorf("the topic field is %.1f wide, narrower than its %d-point minimum", b.W, uikit.WidthField)
				}
			}
			// The count is the row's fourth item: it stays one line, moving
			// below the actions when they leave it no room.
			count, ok := tt.Find(locales.ActiveSubscriptions(2))
			if !ok {
				t.Fatal("the active subscription count is not drawn")
			}
			if count.H > uikit.HeightRow {
				t.Errorf("%q is %.1f high, more than one line", locales.ActiveSubscriptions(2), count.H)
			}
			if count.X < tab.X-0.5 || count.X+count.W > right+0.5 {
				t.Errorf("the active subscription count ends at %.1f, outside its pane %.1f..%.1f", count.X+count.W, tab.X, right)
			}
			if len(controls) < 20 {
				t.Fatalf("found %d subscription controls, want the whole form", len(controls))
			}
			for i := range controls {
				for j := i + 1; j < len(controls); j++ {
					a, b := controls[i], controls[j]
					if a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H {
						t.Fatalf("controls overlap: %+v and %+v", a, b)
					}
				}
			}
			if size.width == 1280 {
				// At 1280 the topic row has room for all four controls.
				topic, _ := tt.Find("Topic filter")
				remove, ok := tt.Find("Remove topic 1")
				if !ok || remove.Y < topic.Y-0.5 || remove.Y+remove.H > topic.Y+topic.H+0.5 {
					t.Fatalf("the topic row wrapped at 1280: field %+v, remove %+v", topic, remove)
				}
			}
		})
	}
}

// The message detail once sat beside a fixed 240-point list: at 1024 the
// response pane left it 199.6 points, and a JSON payload soft-wrapped inside
// its numbers. A pane under 600 stacks the list above the detail instead.
func TestMQTTMessageDetailFitsTheNarrowPane(t *testing.T) {
	g := NewGallery("editor-mqtt-narrow")
	if g == nil {
		t.Fatal("editor-mqtt-narrow is not a gallery screen")
	}
	defer g.Close()
	tt := newTester(t, g.View, 1024, 700)
	setLocale(t, tt, "en-US")
	tt.Frame()
	detail, ok := tt.Find(locales.MqttMessage())
	if !ok {
		t.Fatal("the message detail is not drawn")
	}
	if detail.W < 300 {
		t.Errorf("the detail editor is %.1f wide, want at least 300", detail.W)
	}
}

func TestMQTTMessageBurstUpdatesOnlyTimeline(t *testing.T) {
	a := workspaceApp()
	a.addDocument(savedRequest{Protocol: "MQTT", URL: "mqtt://" + startAppMQTTBroker(t), MQTT: request.MQTTConfig{Version: request.MQTT5, ClientID: "timeline"}}, "")
	d := a.requestDocument
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	a.connectMQTT(d)
	s := d.mqttState().session
	defer s.stop()
	waitMQTT(t, s, "connection", func() bool { return s.snapshot().ready })
	tt.Frame()
	step(tt)
	a.updates.trace = &updateTrace{}
	s.mu.Lock()
	s.snapshotCount = new(int)
	s.mu.Unlock()
	for _, name := range []string{"first", "second"} {
		s.mu.Lock()
		s.recordLocked(mqttEvent{direction: "In", name: name})
		s.mu.Unlock()
		s.signal(s.messages)
	}
	tt.Frame()
	s.mu.Lock()
	copies, count := *s.snapshotCount, len(s.events)
	s.mu.Unlock()
	if copies != 1 {
		t.Fatalf("timeline made %d snapshots for one burst, want 1", copies)
	}
	if !tt.HasText(locales.RetainedPreview3(count, 0, 0)) || a.updates.trace.scans != 0 {
		t.Fatalf("message count stale or workspace scanned: %+v", a.updates.trace)
	}
}

func TestMQTTTimelineRefreshesFilterAndReplacementSession(t *testing.T) {
	a := workspaceApp()
	a.addDocument(savedRequest{Protocol: "MQTT", URL: "mqtt://example.test"}, "")
	u := a.requestDocument.mqttState()
	u.session = &mqttSession{}
	u.session.recordLocked(mqttEvent{direction: "In", name: "first"})
	tt := newTester(t, a.view, 1280, 800)
	tt.Frame()
	u.query = "replacement"
	step(tt)
	if !tt.HasText(locales.NoMatchingMqttMessages()) {
		t.Fatal("filter change did not refresh the timeline")
	}
	// The replacement has the same event count and sequence numbers.
	u.session = &mqttSession{}
	u.session.recordLocked(mqttEvent{direction: "In", name: "replacement"})
	u.fuzzyGen++
	step(tt)
	if tt.HasText(locales.NoMatchingMqttMessages()) || !tt.HasText(locales.RetainedPreview3(1, 0, 0)) {
		t.Fatal("timeline retained filtered results from the previous session")
	}
}

func TestMQTTTimelineBounds(t *testing.T) {
	s := &mqttSession{}
	for range 250 {
		s.recordLocked(mqttEvent{direction: "In", name: "a/b", payload: []byte("x"), size: 1})
	}
	if len(s.events) != mqttTimelineLimit || s.evicted != 50 || s.seq != 250 {
		t.Fatalf("events = %d, evicted = %d, seq = %d", len(s.events), s.evicted, s.seq)
	}
	if s.events[0].seq != 51 || s.events[len(s.events)-1].seq != 250 {
		t.Fatalf("event sequence = %d..%d", s.events[0].seq, s.events[len(s.events)-1].seq)
	}
}

func TestMQTTSubscriptionsForReconnect(t *testing.T) {
	s := &mqttSession{subscriptions: map[string]request.MQTTSubscription{
		"live/#": {Topic: "live/#", QoS: 1},
	}}
	off := false
	cfg := request.MQTTConfig{Topics: []request.MQTTTopic{
		{Name: "doc/#"},
		{Name: "off/#", Subscribe: &off},
	}}
	first := s.subscriptionsFor(cfg, true)
	var firstNames []string
	for _, sub := range first {
		firstNames = append(firstNames, sub.Topic)
	}
	if !reflect.DeepEqual(firstNames, []string{"doc/#", "live/#"}) {
		t.Fatalf("first subscriptions = %q", firstNames)
	}
	// The user unsubscribed doc/# in this session; a reconnect must not bring
	// it back just because the document still lists it.
	s.subscriptions = map[string]request.MQTTSubscription{
		"live/#": {Topic: "live/#", QoS: 1},
	}
	reconnect := s.subscriptionsFor(cfg, false)
	var reconnectNames []string
	for _, sub := range reconnect {
		reconnectNames = append(reconnectNames, sub.Topic)
	}
	if !reflect.DeepEqual(reconnectNames, []string{"live/#"}) {
		t.Fatalf("reconnect subscriptions = %q", reconnectNames)
	}
}

func TestMQTTDroppedAccumulatesAcrossReconnects(t *testing.T) {
	s := &mqttSession{}
	s.addDroppedLocked(2)
	s.connDropped = 0 // a new connection starts its own counter at zero
	s.addDroppedLocked(1)
	if s.dropped != 3 {
		t.Fatalf("dropped = %d, want 3", s.dropped)
	}
}

func TestMQTTQuitWaitsOnceForAllSessions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var workers []<-chan struct{}
		for _, delay := range []time.Duration{100 * time.Millisecond, 600 * time.Millisecond} {
			done := make(chan struct{})
			workers = append(workers, done)
			go guarded(func() {
				<-time.After(delay)
				close(done)
			})
		}
		workers = append(workers, make(chan struct{})) // one unresponsive worker
		start := time.Now()
		waitDocumentWorkers(workers, time.Second)
		if elapsed := time.Since(start); elapsed != time.Second {
			t.Fatalf("waited %s for all sessions; the timeout was spent per session", elapsed)
		}
	})
}

func TestMQTTEmptyClientIDStaysClean(t *testing.T) {
	for _, version := range []int{request.MQTT311, request.MQTT5} {
		t.Run(request.MQTTVersionLabel(version), func(t *testing.T) {
			a := libraryApp(t)
			r := savedRequest{
				ID: "mqtt-clean", Name: "Clean MQTT", Collection: "Shop", Protocol: "MQTT",
				URL: "mqtt://broker.example.com", Method: "GET",
				MQTT: request.MQTTConfig{Version: version, Topics: []request.MQTTTopic{{Name: "saved/#"}}}}
			if err := a.writeLibrary([]savedRequest{r}, []request.Folder{{Path: "Shop"}}); err != nil {
				t.Fatal(err)
			}
			loaded, _, _, err := loadLibrary(a.library.root)
			if err != nil {
				t.Fatal(err)
			}
			a.addDocument(loaded[0], loaded[0].key())
			d := a.requestDocument
			tt := newTester(t, a.view, 1280, 720)
			tt.Frame()
			d.mqttState()
			if d.dirty() {
				t.Fatal("opening a saved MQTT document marked it dirty")
			}
			if d.mqttConfig.ClientID != "" {
				t.Fatalf("opening generated client ID %q", d.mqttConfig.ClientID)
			}
		})
	}
}

func TestMQTTConnectionFormUsesTypedNumbers(t *testing.T) {
	a := libraryApp(t)
	a.addDocument(savedRequest{
		Protocol: "MQTT", Name: "Numbers", URL: "https://"}, "")
	d := a.requestDocument
	tt := newTester(t, a.view, 1280, 720)
	tt.Frame()
	if d.composeURL != "mqtts://" {
		t.Fatalf("new MQTT document kept URL %q", d.composeURL)
	}
	if err := tt.Click("Keep-alive in seconds"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("90")
	tt.Frame()
	if d.mqttConfig.KeepAlive != 90 {
		t.Fatalf("typed keep-alive saved %d", d.mqttConfig.KeepAlive)
	}
	if _, ok := tt.Find("Decrease"); ok {
		t.Fatal("the number field still carries a step button")
	}
}

func TestMQTT311ConnectGeneratesClientIDWithoutSavingIt(t *testing.T) {
	address := startAppMQTTBroker(t)
	a := libraryApp(t)
	a.addDocument(savedRequest{
		Protocol: "MQTT", Name: "Empty ID", URL: "mqtt://" + address,
		MQTT: request.MQTTConfig{Version: request.MQTT311}}, "")
	d := a.requestDocument
	a.connectMQTT(d)
	s := d.mqttUI.session
	if s == nil {
		t.Fatal("connect did not create an MQTT session")
	}
	waitMQTT(t, s, "connection", func() bool { return s.snapshot().ready })
	snapshot := d.mqttUI.session.snapshot()
	if d.mqttConfig.ClientID != "" {
		t.Fatalf("connect wrote generated client ID %q into the document", d.mqttConfig.ClientID)
	}
	if snapshot.clientID == "" {
		t.Fatal("3.1.1 connection did not generate a client ID")
	}
	d.mqttUI.stop()
	awaitChan(t, d.mqttUI.session.done, "MQTT session did not stop")
}

func TestMQTT5AssignedClientIDReusedOnReconnect(t *testing.T) {
	address := startAppMQTTBroker(t)
	proxy, drop := startAppTCPProxy(t, address)
	clean := false
	input := request.Request{Protocol: "MQTT", URL: "mqtt://" + proxy,
		MQTT: request.MQTTConfig{Version: request.MQTT5, CleanStart: &clean,
			Properties: request.MQTTConnectProperties{SessionExpiry: 300},
			Topics:     []request.MQTTTopic{{Name: "assigned/topic", QoS: 1}}}}
	scope := request.Context{}
	prepared, cfg, err := input.PrepareMQTT(scope, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := openMQTTSession(prepared.URL, input, scope, nil, cfg, nil, false, nil, nil, nil)
	t.Cleanup(s.stop)
	waitMQTT(t, s, "first connection", func() bool {
		snapshot := s.snapshot()
		// The drop must happen after the first subscribe completes, or there
		// is no active subscription for the reconnection to restore.
		return snapshot.ready && slices.Contains(snapshot.subscriptions, "assigned/topic")
	})
	firstID := s.snapshot().clientID
	if firstID == "" {
		t.Fatal("broker did not assign a client ID")
	}
	drop()
	waitMQTT(t, s, "reconnecting state", func() bool { return s.snapshot().state == "Reconnecting" })
	waitMQTT(t, s, "resumed session", func() bool {
		snapshot := s.snapshot()
		// Publish only after the reconnect has re-applied its subscription;
		// ready and sessionPresent still precede that step.
		return snapshot.ready && snapshot.sessionPresent && slices.Contains(snapshot.subscriptions, "assigned/topic")
	})
	if got := s.snapshot().clientID; got != firstID {
		t.Fatalf("reconnect client ID = %q, want %q", got, firstID)
	}

	pubInput := request.Request{Protocol: "MQTT", URL: "mqtt://" + address,
		MQTT: request.MQTTConfig{Version: request.MQTT5, ClientID: "assigned-pub"}}
	pubPrepared, pubCfg, err := pubInput.PrepareMQTT(scope, nil)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := request.DialMQTT(t.Context(), pubPrepared.URL, pubCfg, nil, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := pub.Publish(t.Context(), request.MQTTPublish{Topic: "assigned/topic", Payload: []byte("queued"), QoS: 1}); err != nil {
		t.Fatal(err)
	}
	pub.Close()

	waitMQTT(t, s, "queued message", func() bool {
		for _, event := range s.snapshot().events {
			if event.direction == "In" && event.name == "assigned/topic" && string(event.payload) == "queued" {
				return true
			}
		}
		return false
	})
}

func TestMQTT311PersistentEmptyIDNeedsCleanStart(t *testing.T) {
	a := libraryApp(t)
	clean := false
	a.addDocument(savedRequest{Protocol: "MQTT", URL: "mqtt://127.0.0.1:1",
		MQTT: request.MQTTConfig{Version: request.MQTT311, CleanStart: &clean}}, "")
	d := a.requestDocument
	a.connectMQTT(d)
	if d.mqttUI == nil || d.mqttUI.session != nil {
		t.Fatal("an empty persistent 3.1.1 client ID opened a session")
	}
	if d.mqttConfig.ClientID != "" {
		t.Fatalf("connect wrote client ID %q into the document", d.mqttConfig.ClientID)
	}
	if d.mqttUI.problem == "" || !strings.Contains(d.mqttUI.problem, "requires clean start") {
		t.Fatalf("problem = %q", d.mqttUI.problem)
	}
}

func readAppMQTTPacket(conn net.Conn) ([]byte, error) {
	header := make([]byte, 1)
	if _, err := io.ReadFull(conn, header); err != nil {
		return nil, err
	}
	remaining, multiplier := 0, 1
	var length []byte
	for {
		digit := make([]byte, 1)
		if _, err := io.ReadFull(conn, digit); err != nil {
			return nil, err
		}
		length = append(length, digit[0])
		remaining += int(digit[0]&0x7f) * multiplier
		if digit[0]&0x80 == 0 {
			break
		}
		multiplier *= 128
	}
	body := make([]byte, remaining)
	if _, err := io.ReadFull(conn, body); err != nil {
		return nil, err
	}
	return append(append(header, length...), body...), nil
}

func TestMQTTQuitSendsDisconnect(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	disconnected := make(chan struct{})
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		if _, err := readAppMQTTPacket(conn); err != nil {
			return
		}
		_, _ = conn.Write([]byte{0x20, 0x02, 0, 0})
		for {
			packet, err := readAppMQTTPacket(conn)
			if err != nil {
				return
			}
			if packet[0]>>4 == 14 {
				close(disconnected)
				return
			}
		}
	}()
	input := request.Request{Protocol: "MQTT", URL: "mqtt://" + listener.Addr().String(),
		MQTT: request.MQTTConfig{Version: request.MQTT311, ClientID: "quit-disconnect", KeepAlive: 0,
			Will: request.MQTTWill{Enabled: true, Topic: "quit/will", Payload: "gone", Type: "text"}}}
	scope := request.Context{}
	prepared, cfg, err := input.PrepareMQTT(scope, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := openMQTTSession(prepared.URL, input, scope, nil, cfg, nil, false, nil, nil, nil)
	waitMQTT(t, s, "connection", func() bool { return s.snapshot().ready })
	s.stop()
	awaitChan(t, s.done, "MQTT session did not stop")
	select {
	case <-disconnected:
	case <-time.After(2 * time.Second):
		t.Fatal("quit did not send DISCONNECT before the session ended")
	}
}

func TestMQTTIncomingPayloadPreview(t *testing.T) {
	s := &mqttSession{}
	payload := []byte(strings.Repeat("a", 1<<20))
	s.recordIncomingLocked(request.MQTTIncoming{Topic: "big/topic", Payload: payload, Size: len(payload)})
	if len(s.events) != 1 || len(s.events[0].payload) != mqttRetainedPayload || s.events[0].size != len(payload) {
		t.Fatalf("event = %+v", s.events)
	}
	text := mqttEventText(s.events[0], 0)
	if text != strings.Repeat("a", mqttRetainedPayload) {
		t.Fatalf("preview carries a note: %q", text[:min(len(text), 100)])
	}
	if note := mqttEventNote(s.events[0], 0); !strings.Contains(note, "Retained 65536 of 1048576 bytes") {
		t.Fatalf("note = %q", note)
	}
	if !strings.HasPrefix(mqttEventText(s.events[0], 2), "00000000") {
		t.Fatal("hex view is not a hex dump")
	}
}
