package config

import (
	"testing"

	"gopkg.in/yaml.v3"
)

// A '#' line inside a block scalar is string content. Left-aligning it ended the
// scalar, so a config save wrote a file that no longer parsed or that silently
// truncated the string.
func TestUpdateNestedScalarKeepsBlockScalarHashLines(t *testing.T) {
	src := []byte(`# top comment
payload:
  override:
    - models:
        - name: claude-x
      params:
        instructions: |
          You are helpful.
          # Rules
          Be brief.
    # indented comment
management:
  secret-key: old
`)
	out, err := updateNestedScalarYAML(src, []string{"management", "secret-key"}, "new")
	if err != nil {
		t.Fatalf("updateNestedScalarYAML: %v", err)
	}
	var got struct {
		Payload struct {
			Override []struct {
				Params map[string]string `yaml:"params"`
			} `yaml:"override"`
		} `yaml:"payload"`
	}
	if errUnmarshal := yaml.Unmarshal(out, &got); errUnmarshal != nil {
		t.Fatalf("saved config no longer parses: %v\n%s", errUnmarshal, out)
	}
	want := "You are helpful.\n# Rules\nBe brief.\n"
	if len(got.Payload.Override) != 1 || got.Payload.Override[0].Params["instructions"] != want {
		t.Fatalf("instructions changed by save:\n%s", out)
	}
}

// Tags and anchors may precede the block indicator; yaml.v3 keeps them on save.
func TestNormalizeCommentIndentationKeepsTaggedBlockScalars(t *testing.T) {
	for _, header := range []string{"k: &a |", "k: !!str |", "k: !custom >-", "- - |"} {
		in := "x:\n  " + header + "\n    line\n    # content\n"
		if got := string(NormalizeCommentIndentation([]byte(in))); got != in {
			t.Fatalf("%q: content changed:\n%s", header, got)
		}
	}
}

func TestNormalizeCommentIndentationStillAlignsComments(t *testing.T) {
	in := "a:\n  # note\n  b: |\n    # content\n  # after\n  c: 1\n"
	want := "a:\n# note\n  b: |\n    # content\n# after\n  c: 1\n"
	if got := string(NormalizeCommentIndentation([]byte(in))); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}
