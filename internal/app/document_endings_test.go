package app

import (
	"os"
	"path/filepath"
	"testing"
	"unicode/utf8"

	"github.com/baba983/vscroxy/internal/capture"
	"github.com/baba983/vscroxy/internal/hosts"
	"github.com/baba983/vscroxy/internal/request"
	"github.com/egoist/mygo/ui/editor"
)

func FuzzDocumentEndings(f *testing.F) {
	for _, text := range []string{"", "a\nb\n", "猫\r\nZ\r\n", "a\rb\r", "猫\r\n🙂\ré\n\n"} {
		f.Add(text)
	}
	f.Fuzz(func(t *testing.T, text string) {
		if !utf8.ValidString(text) {
			t.Skip()
		}
		b := editor.NewBuffer(text)
		if documentText(b) != text {
			t.Fatal("load changed source")
		}
		const other = "before\n"
		b.Reset(other)
		replaceDocument(b, text)
		if documentText(b) != text || text != other && (!b.Undo() || documentText(b) != other || b.CanUndo()) {
			t.Fatal("replacement or undo changed source")
		}
	})
}

func TestDocumentEndingsHTTP(t *testing.T) {
	a := libraryApp(t)
	const lf, crlf = "猫\nZ\n", "猫\r\nZ\r\n"
	d := a.newDocument(savedRequest{ID: "first", Name: "First", Method: "POST", Body: lf}, "")
	tt := newTester(t, func() { a.requestBodyText(d) }, 640, 360)
	tt.Frame()
	body := d.bodyTextField().observe()
	check := func(want string) {
		t.Helper()
		step(tt)
		tt.Frame()
		if d.value().Body != want || body.Get() != want || documentText(d.bodyEditor.Buffer) != want {
			t.Fatalf("draft %q, signal %q, buffer %q, want %q", d.value().Body, body.Get(), documentText(d.bodyEditor.Buffer), want)
		}
	}
	for _, next := range []string{crlf, lf, "猫\r\n🙂\ré\n\n"} {
		before := d.composeBody
		r := d.value()
		r.Body = next
		d.replaceDraft(a, r)
		check(next)
		if !d.bodyEditor.Buffer.Undo() {
			t.Fatal("external edit was not undoable")
		}
		check(before)
		if !d.bodyEditor.Buffer.Redo() {
			t.Fatal("external edit was not redoable")
		}
		check(next)
	}
	if err := a.writeLibrary([]savedRequest{d.value()}, nil); err != nil {
		t.Fatal(err)
	}
	rows, _, _, err := loadLibrary(a.library.root)
	if err != nil || len(rows) != 1 || rows[0].Body != d.composeBody {
		t.Fatalf("body did not round-trip: %v", err)
	}
	d.load(a, savedRequest{ID: "second", Body: d.composeBody}, "second")
	if d.bodyEditor != nil || d.dirty() {
		t.Fatal("the second resource inherited the first editor or became dirty")
	}
}

func TestDocumentEndingsMapLocal(t *testing.T) {
	a := libraryApp(t)
	dir := t.TempDir()
	a.rulesPath = filepath.Join(dir, "rules.json")
	path := filepath.Join(dir, "body.txt")
	const body = "猫\r\nZ\r\n"
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	a.editRule(-1, capture.Rule{Type: capture.RuleMapLocal, Match: "/example", Target: path})
	a.loadRuleBody()
	e := &a.ruleUI
	if e.body == nil || e.ruleBodyEdited() {
		t.Fatal("opening a file should produce a clean editor")
	}
	e.status = "201"
	a.saveRule()
	after, err := os.Stat(path)
	if err != nil || e.problem != "" || len(a.rules) != 1 || a.rules[0].Status != 201 || !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
		t.Fatalf("metadata save failed or rewrote body: %s, %v", e.problem, err)
	}
	a.editRule(0, a.rules[0]) // saving closed the editor
	a.loadRuleBody()
	e.body.Buffer.Edit(editor.Edit{Text: "!"})
	a.saveRule()
	a.editRule(0, a.rules[0])
	a.loadRuleBody()
	if e.problem != "" || e.bodyText != "!"+body || e.ruleBodyEdited() || e.body.Buffer.CanUndo() {
		t.Fatalf("reopened body %q, problem %s", e.bodyText, e.problem)
	}
}

func TestDocumentEndingsMQTT(t *testing.T) {
	a := libraryApp(t)
	d := a.newDocument(savedRequest{ID: "mqtt", Name: "MQTT", Protocol: "MQTT", URL: "invalid"}, "mqtt")
	u := d.mqttState()
	const body = "猫\r\nZ\r\n"
	u.loadMessage(request.MQTTMessage{Topic: "demo", Payload: body}, 0)
	d.mqttConfig.Will.Payload = body
	tt := newTester(t, func() {
		mqttPayloadEditor(&u.publish.message.Payload, &u.payloadEditor, &u.payloadFor, "publish", &u.publish.message.Type, 160)
		mqttPayloadEditor(&d.mqttConfig.Will.Payload, &u.willPayloadEditor, &u.willPayloadFor, "will", &d.mqttConfig.Will.Type, 140)
	}, 640, 360)
	tt.Frame()
	if u.draftMessage().Payload != body {
		t.Fatal("reading the publish draft changed its bytes")
	}
	u.payloadEditor.Buffer.Edit(editor.Edit{Text: "p"})
	u.willPayloadEditor.Buffer.Edit(editor.Edit{Text: "w"})
	tt.Frame()
	tt.Frame()
	u.saveMessage(&d.mqttConfig)
	if d.value().MQTT.Will.Payload != "w"+body || d.value().MQTT.Messages[0].Payload != "p"+body {
		t.Fatal("save before connect lost payload edits")
	}
	if err := a.writeLibrary([]savedRequest{d.value()}, nil); err != nil {
		t.Fatal(err)
	}
	rows, _, _, err := loadLibrary(a.library.root)
	if err != nil || len(rows) != 1 || rows[0].MQTT.Will.Payload != "w"+body || len(rows[0].MQTT.Messages) != 1 || rows[0].MQTT.Messages[0].Payload != "p"+body {
		t.Fatalf("MQTT payloads did not round-trip: %v", err)
	}
	a.connectMQTT(d) // Invalid URL stops preparation before dialing.
	if u.problem == "" || d.mqttConfig.Will.Payload != "w"+body {
		t.Fatal("connection preparation changed the will")
	}
	u.publish.message.Type = "json"
	step(tt)
	if u.payloadEditor.Buffer.Language() == nil || u.draftMessage().Payload != "p"+body {
		t.Fatal("changing encoding detached the edited payload")
	}
	u.newMessage()
	step(tt)
	if u.draftMessage().Payload != "" || u.payloadEditor.Buffer.CanUndo() {
		t.Fatal("new draft inherited payload or undo history")
	}
}

func TestDocumentEndingsFiles(t *testing.T) {
	a := libraryApp(t)
	const script = "// 猫\r\n// 🙂\r// é\n\n"
	s := &a.scripts
	s.dir, s.choice = t.TempDir(), "demo"
	if err := a.writeScript(s, s.choice, script); err != nil {
		t.Fatal(err)
	}
	s.editors = map[string]*editor.State{s.choice: {Buffer: editor.NewBuffer(script)}}
	if _, dirty := a.scriptToSave(); dirty {
		t.Fatal("unmodified script is dirty")
	}
	s.editors[s.choice].Buffer.Edit(editor.Edit{Text: " "})
	a.saveScript(s.choice)
	a.loadScriptDir(s)
	if _, dirty := a.scriptToSave(); dirty || s.texts[s.choice] != " "+script {
		t.Fatal("script did not round-trip")
	}

	const profile = "127.0.0.1 demo.test\r\n# 猫\r\n"
	h := &a.profiles
	h.dir = t.TempDir()
	h.set.Profiles = []hosts.Profile{{Name: "demo", Text: profile}}
	h.editors = map[string]*editor.State{"demo": {Buffer: editor.NewBuffer(profile)}}
	if _, dirty := a.profileToSave(); dirty {
		t.Fatal("unmodified profile is dirty")
	}
	h.editors["demo"].Buffer.Edit(editor.Edit{Text: " "})
	a.saveProfile(0)
	data, err := os.ReadFile(h.path("demo"))
	if _, dirty := a.profileToSave(); dirty || err != nil || string(data) != " "+profile {
		t.Fatalf("profile did not round-trip: %v", err)
	}

	const source = "openapi: 3.0.3\r\ninfo: {title: Shop, version: '1'}\npaths: {}\r\n"
	a.apisPath = filepath.Join(t.TempDir(), "apis.json")
	a.addAPI(apiSpec{Source: source}, false)
	a.saveAPI(a.activeAPI())
	a.apis = nil
	a.loadSavedAPIs()
	if d := a.activeAPI(); d == nil || d.dirty() || documentText(d.code.Buffer) != source {
		t.Fatal("OpenAPI source did not round-trip")
	}
}
