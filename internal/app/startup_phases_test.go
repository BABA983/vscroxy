package app

import (
	"strings"
	"testing"
)

func TestStartupRegistrationClosesAtPhaseEntry(t *testing.T) {
	p := newStartupRunner()
	var order string
	reject := func(reason string, register func()) {
		t.Helper()
		defer func() {
			msg, _ := recover().(string)
			if !strings.Contains(msg, reason) {
				t.Fatalf("registration panic = %q, want %q", msg, reason)
			}
		}()
		register()
	}
	second := startupStep{id: "test.second", run: func() { order += "2" }}
	first := startupStep{id: "test.first", run: func() {
		order += "1"
		reject("late startup contribution: test.second", func() { p.register(startupBlockStartup, second) })
		p.register(startupAfterFirstFrame, second)
	}}
	p.register(startupBlockStartup, first)
	reject("duplicate startup contribution: test.first", func() { p.register(startupBlockStartup, first) })
	p.run(startupBlockStartup)
	p.run(startupBlockStartup)
	if order != "1" {
		t.Fatalf("before paint: %q", order)
	}
	reject("duplicate startup contribution: test.first", func() { p.register(startupAfterFirstFrame, first) })
	p.register(startupAfterFirstFrame, startupStep{id: "test.third", run: func() { order += "3" }})
	p.run(startupAfterFirstFrame)
	p.run(startupAfterFirstFrame)
	reject("late startup contribution: test.second", func() { p.register(startupAfterFirstFrame, second) })
	if order != "123" {
		t.Fatalf("after paint: %q", order)
	}
}
