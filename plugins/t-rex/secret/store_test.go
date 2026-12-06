package secret

import (
	"strings"
	"testing"

	"rex-plugins/t-rex/config"
)

func TestQuoteForSecurity(t *testing.T) {
	if got := quote(`sk-a"b\c`); got != `"sk-a\"b\\c"` {
		t.Fatalf("got %s", got)
	}
}

func TestSourceOrder(t *testing.T) {
	t.Setenv("T_REX_TEST_KEY", "x")
	if s := Source("t-rex-test-none", config.Provider{APIKey: "k", APIKeyEnv: "T_REX_TEST_KEY"}); s != "config" {
		t.Fatalf("api_key first: %s", s)
	}
	if s := Source("t-rex-test-none", config.Provider{APIKeyEnv: "T_REX_TEST_KEY", APIKeyCmd: []string{"false"}}); s != "$T_REX_TEST_KEY" {
		t.Fatalf("env before command: %s", s)
	}
	if s := Source("t-rex-test-none", config.Provider{APIKeyEnv: "T_REX_TEST_UNSET", APIKeyCmd: []string{"false"}}); s != "command" {
		t.Fatalf("command last: %s", s)
	}
	if s := Source("t-rex-test-none", config.Provider{Managed: true}); !strings.HasPrefix(s, "none") {
		t.Fatalf("managed: %s", s)
	}
}

func TestSaveRefusesBadKeys(t *testing.T) {
	if err := Save("t-rex-test-none", "  "); err == nil {
		t.Fatal("empty key saved")
	}
	if err := Save("t-rex-test-none", "a\nb"); err == nil {
		t.Fatal("two-line key saved")
	}
}
