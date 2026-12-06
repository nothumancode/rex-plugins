package config

import "testing"

func TestIconAndView(t *testing.T) {
	for icon, want := range map[string]string{"": "browser", "none": "", "browser": "browser", "ladybird": "ladybird"} {
		if got := (Config{Icon: icon}).IconName(); got != want {
			t.Errorf("icon %q: %q, want %q", icon, got, want)
		}
	}
	for view, want := range map[string]string{"": "auto", "mobile": "mobile", "desktop": "desktop", "phone": "auto"} {
		if got := (Config{View: view}).ViewMode(); got != want {
			t.Errorf("view %q: %q, want %q", view, got, want)
		}
	}
}
