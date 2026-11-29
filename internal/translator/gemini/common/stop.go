package common

import (
	"github.com/MoeForge/moego/ojson"
)

// StopSequences converts a Claude `stop_sequences` or OpenAI `stop` value (a string
// or an array) into the list Gemini expects in generationConfig.stopSequences.
// Array entries are stringified as-is. It returns nil when there is nothing to set.
func StopSequences(value ojson.Result) []string {
	if !value.Exists() {
		return nil
	}
	if value.IsArray() {
		var sequences []string
		value.ForEach(func(_, seq ojson.Result) bool {
			sequences = append(sequences, seq.String())
			return true
		})
		return sequences
	}
	if value.Type == ojson.String {
		return []string{value.String()}
	}
	return nil
}
