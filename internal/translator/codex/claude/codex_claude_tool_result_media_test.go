package claude

import (
	"testing"

	"github.com/MoeForge/moego/ojson"
)

// A tool_result can carry the same media as a user turn (Claude Code's Read
// tool returns PDFs as document blocks). Each must reach Codex as a typed
// part, not be dropped or sent as raw JSON text.
func TestConvertClaudeRequestToCodex_ToolResultCarriesURLImagesAndPDFs(t *testing.T) {
	cases := []struct {
		name      string
		content   string
		wantTypes []string
		check     func(t *testing.T, parts []ojson.Result)
	}{
		{
			name:      "url image with text",
			content:   `[{"type":"text","text":"screenshot:"},{"type":"image","source":{"type":"url","url":"https://example.com/a.png"}}]`,
			wantTypes: []string{"input_text", "input_image"},
			check: func(t *testing.T, parts []ojson.Result) {
				if got := parts[1].Get("image_url").String(); got != "https://example.com/a.png" {
					t.Fatalf("image_url = %q", got)
				}
			},
		},
		{
			name:      "pdf with text",
			content:   `[{"type":"text","text":"file:"},{"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"JVBERi0xLjQK"}}]`,
			wantTypes: []string{"input_text", "input_file"},
			check: func(t *testing.T, parts []ojson.Result) {
				if got := parts[1].Get("file_data").String(); got != "data:application/pdf;base64,JVBERi0xLjQK" {
					t.Fatalf("file_data = %q", got)
				}
			},
		},
		{
			name:      "pdf only",
			content:   `[{"type":"document","source":{"type":"base64","media_type":"application/pdf","data":"JVBERi0xLjQK"}}]`,
			wantTypes: []string{"input_file"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := `{"model":"gpt-5.2","max_tokens":100,"messages":[` +
				`{"role":"user","content":"go"},` +
				`{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"Read","input":{"p":"x"}}]},` +
				`{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":` + tc.content + `}]}],` +
				`"tools":[{"name":"Read","input_schema":{"type":"object"}}]}`
			out, err := ConvertClaudeRequestToCodex("gpt-5.2", []byte(in), true)
			if err != nil {
				t.Fatalf("ConvertClaudeRequestToCodex error: %v", err)
			}
			output := ojson.GetBytes(out, `input.#(type=="function_call_output").output`)
			if !output.IsArray() {
				t.Fatalf("output is not an array of parts: %s", output.Raw)
			}
			parts := output.Array()
			if len(parts) != len(tc.wantTypes) {
				t.Fatalf("got %d parts, want %d: %s", len(parts), len(tc.wantTypes), output.Raw)
			}
			for i, want := range tc.wantTypes {
				if got := parts[i].Get("type").String(); got != want {
					t.Fatalf("part %d type = %q, want %q: %s", i, got, want, output.Raw)
				}
			}
			if tc.check != nil {
				tc.check(t, parts)
			}
		})
	}
}
