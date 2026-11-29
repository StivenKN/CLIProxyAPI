package common

import (
	"reflect"
	"testing"

	"github.com/MoeForge/moego/ojson"
)

func TestStopSequencesSkipsEmptyAndCapsAtGeminiLimit(t *testing.T) {
	cases := map[string][]string{
		`""`:                            nil,
		`["", null, "END"]`:             {"END"},
		`["a","b","c","d","e","f","g"]`: {"a", "b", "c", "d", "e"},
		`"END"`:                         {"END"},
		`[]`:                            nil,
		`42`:                            nil,
	}
	for raw, want := range cases {
		got := StopSequences(ojson.Parse(raw))
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("StopSequences(%s) = %#v, want %#v", raw, got, want)
		}
	}
}
