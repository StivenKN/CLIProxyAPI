package common

import (
	"strings"

	"github.com/MoeForge/moego/ojson"
)

// OpenAIToolContentImage is a base64 image taken from an OpenAI tool message
// content array, to be sent as Gemini functionResponse inline data.
type OpenAIToolContentImage struct {
	MimeType string
	Data     string
}

// ConvertOpenAIToolContentParts flattens an OpenAI chat-completions tool message
// content array into a text result plus inline images:
//
//   - text parts (and bare strings) are joined with newlines
//   - image_url parts with a base64 data URL become images
//   - image_url parts with any other URL keep the URL as a text line
//   - any other part keeps its raw JSON as a text line
func ConvertOpenAIToolContentParts(content ojson.Result) (string, []OpenAIToolContentImage) {
	var lines []string
	var images []OpenAIToolContentImage
	content.ForEach(func(_, part ojson.Result) bool {
		switch {
		case part.Type == ojson.String:
			lines = append(lines, part.String())
		case part.Get("type").String() == "text":
			lines = append(lines, part.Get("text").String())
		case part.Get("type").String() == "image_url":
			imageURL := part.Get("image_url.url").String()
			if mimeType, data, ok := NormalizeOpenAIFileData("", "", imageURL); ok {
				images = append(images, OpenAIToolContentImage{MimeType: mimeType, Data: data})
			} else if imageURL != "" {
				lines = append(lines, imageURL)
			}
		default:
			lines = append(lines, part.Raw)
		}
		return true
	})
	return strings.Join(lines, "\n"), images
}
