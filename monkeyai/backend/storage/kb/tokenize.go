package kb

import (
	"strings"
	"unicode"
)

const (
	defaultMaxSearchTokens = 2048
	chunkRunes             = 1200
	overlapRunes           = 200
)

func Tokenize(value string) string {
	runes := []rune(strings.ToLower(value))
	tokens := make([]string, 0, len(runes)/2)
	seen := map[string]bool{}
	add := func(token string) {
		token = strings.TrimSpace(token)
		if token == "" || seen[token] {
			return
		}
		seen[token] = true
		tokens = append(tokens, token)
	}

	for index := 0; index < len(runes); {
		r := runes[index]
		switch {
		case unicode.Is(unicode.Han, r):
			start := index
			for index < len(runes) && unicode.Is(unicode.Han, runes[index]) {
				index++
			}
			sequence := runes[start:index]
			if len(sequence) == 1 {
				add(string(sequence))
				continue
			}
			for i := 0; i+1 < len(sequence); i++ {
				add(string(sequence[i : i+2]))
			}
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			start := index
			for index < len(runes) && (unicode.IsLetter(runes[index]) || unicode.IsDigit(runes[index])) {
				index++
			}
			add(string(runes[start:index]))
		default:
			index++
		}
	}
	if len(tokens) > defaultMaxSearchTokens {
		tokens = tokens[:defaultMaxSearchTokens]
	}
	return strings.Join(tokens, " ")
}

// Images need object queries such as 狗 to match within a longer description.
// Keep the existing text tokenizer unchanged for other document formats.
func DocumentTokens(value, fileType string) string {
	tokens := Tokenize(value)
	if fileType != "jpg" && fileType != "png" && fileType != "webp" {
		return tokens
	}
	words := strings.Fields(tokens)
	seen := map[string]bool{}
	for _, word := range words {
		seen[word] = true
	}
	for _, r := range value {
		word := string(r)
		if unicode.Is(unicode.Han, r) && !seen[word] && len(words) < defaultMaxSearchTokens {
			words = append(words, word)
			seen[word] = true
		}
	}
	return strings.Join(words, " ")
}
func SplitContent(content string) []string {
	content = strings.TrimSpace(content)
	if content == "" {
		return nil
	}
	runes := []rune(content)
	chunks := make([]string, 0, (len(runes)+chunkRunes-1)/chunkRunes)
	for start := 0; start < len(runes); {
		end := min(start+chunkRunes, len(runes))
		piece := strings.TrimSpace(string(runes[start:end]))
		if piece != "" {
			chunks = append(chunks, piece)
		}
		if end == len(runes) {
			break
		}
		start = end - overlapRunes
	}
	return chunks
}
