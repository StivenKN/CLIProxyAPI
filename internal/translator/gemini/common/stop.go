package common

import (
	"github.com/MoeForge/moego/ojson"
)

// maxGeminiStopSequences is the most stop sequences Gemini accepts; it rejects
// a request with more.
const maxGeminiStopSequences = 5

// StopSequences converts a Claude `stop_sequences` or OpenAI `stop` value (a string
// or an array) into the list Gemini expects in generationConfig.stopSequences.
// Empty entries are skipped and the list is cut to Gemini's limit, since either
// would make Gemini reject a request that used to succeed when the field was
// dropped. It returns nil when there is nothing to set.
func StopSequences(value ojson.Result) []string {
	if !value.Exists() {
		return nil
	}
	var sequences []string
	add := func(seq string) bool {
		if seq != "" {
			sequences = append(sequences, seq)
		}
		return len(sequences) < maxGeminiStopSequences
	}
	if value.IsArray() {
		value.ForEach(func(_, seq ojson.Result) bool {
			return add(seq.String())
		})
	} else if value.Type == ojson.String {
		add(value.String())
	}
	return sequences
}
