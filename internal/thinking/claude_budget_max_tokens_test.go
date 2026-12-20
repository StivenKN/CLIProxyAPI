package thinking_test

import (
	"testing"

	"github.com/MoeForge/moego/ojson"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/thinking"
	_ "github.com/router-for-me/CLIProxyAPI/v8/internal/thinking/provider/claude"
)

// Claude needs 1024 <= budget_tokens < max_tokens on budget models. With
// max_tokens below the minimum budget there is no valid budget, so thinking
// must be turned off rather than left at a budget Claude rejects with a 400.
func TestApplyThinking_ClaudeBudgetDisabledWhenMaxTokensBelowMinimum(t *testing.T) {
	body := []byte(`{"model":"claude-sonnet-4-5-20250929","max_tokens":1000,"messages":[{"role":"user","content":"hi"}]}`)
	out, err := thinking.ApplyThinking(body, "claude-sonnet-4-5-20250929(medium)", "claude", "claude", "claude")
	if err != nil {
		t.Fatalf("ApplyThinking: %v", err)
	}
	root := ojson.ParseBytes(out)
	if got := root.Get("thinking.type").String(); got != "disabled" {
		t.Fatalf("thinking.type = %q, want disabled; body %s", got, out)
	}
	if root.Get("thinking.budget_tokens").Exists() {
		t.Fatalf("budget_tokens left in body: %s", out)
	}
	if got := root.Get("max_tokens").Int(); got != 1000 {
		t.Fatalf("max_tokens = %d, want the client's 1000", got)
	}
}
