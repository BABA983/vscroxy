package app

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// TestStartupRestoresEverySavedScalar saves a settings file in which every
// scalar setting differs from its zero value, starts the app on it, and checks
// that the app writes the same values back. A setting the startup code forgets
// to load would be lost on the next save; adding a field to settings without
// loading it fails here.
func TestStartupRestoresEverySavedScalar(t *testing.T) {
	// Values that the app validates; every other scalar gets a generic
	// non-zero value of its kind.
	valid := map[string]any{
		"Appearance":        "dark",
		"LogLevel":          "debug",
		"Language":          "zh-Hans",
		"InspectorLayout":   "bottom",
		"RightSidebarWidth": float32(300),
		"AttentionSignals":  "off",
		"ProxyPort":         0,  // a fixed port would be bound at startup
		"KeyLogPath":        "", // sets SSLKEYLOGFILE for the whole process
		"ProjectDir":        "", // moves the library
	}
	var want settings
	v := reflect.ValueOf(&want).Elem()
	for i := range v.NumField() {
		name := v.Type().Field(i).Name
		f := v.Field(i)
		if value, ok := valid[name]; ok {
			f.Set(reflect.ValueOf(value).Convert(f.Type()))
			continue
		}
		switch f.Kind() {
		case reflect.String:
			f.SetString("x")
		case reflect.Bool:
			f.SetBool(true)
		case reflect.Int, reflect.Int64:
			f.SetInt(7)
		case reflect.Float32, reflect.Float64:
			f.SetFloat(0.5)
		case reflect.Pointer:
			if f.Type().Elem().Kind() == reflect.Bool {
				f.Set(reflect.New(f.Type().Elem())) // an explicit false
			}
		}
	}

	home := t.TempDir()
	useTempHome(t, home)
	t.Setenv("USERPROFILE", home)
	path := filepath.Join(home, ".vscroxy", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeSettings(path, want, ""); err != nil {
		t.Fatal(err)
	}
	a := newApp()
	defer func() {
		if a.srv != nil {
			a.srv.Close()
		}
	}()
	defer a.views.stopSearch()
	if a.srv == nil {
		t.Fatal(a.errText)
	}
	if got := a.srv.BreakWait(); got != 7*time.Second {
		t.Errorf("the proxy waits %v after startup, want the saved 7s", got)
	}
	got := reflect.ValueOf(a.currentSettings())
	for i := range v.NumField() {
		field := v.Type().Field(i)
		switch v.Field(i).Kind() {
		case reflect.String, reflect.Bool, reflect.Int, reflect.Int64, reflect.Float32, reflect.Float64, reflect.Pointer:
		default:
			continue
		}
		if !reflect.DeepEqual(got.Field(i).Interface(), v.Field(i).Interface()) {
			t.Errorf("%s: saved %#v, the app writes back %#v; load it in newApp", field.Name, v.Field(i).Interface(), got.Field(i).Interface())
		}
	}
}

// TestImportedSettingsApplyTheBreakWait checks that an imported configuration
// changes how long the running proxy pauses, not only what is saved.
func TestImportedSettingsApplyTheBreakWait(t *testing.T) {
	a := workspaceApp()
	a.srv = requestProxy(t)
	if err := a.applySettings(settings{BreakWait: 300}); err != nil {
		t.Fatal(err)
	}
	if got := a.srv.BreakWait(); got != 5*time.Minute {
		t.Fatalf("the proxy waits %v after importing a 300-second wait", got)
	}
}
