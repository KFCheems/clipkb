package search

import (
	"sort"
	"strings"
	"unicode"

	"clipkb/internal/obsidian"
)

// Hit represents a ranked search match inside the Obsidian vault.
type Hit struct {
	Note    *obsidian.Note `json:"note"`
	Score   float64        `json:"score"`
	Snippet string         `json:"snippet"`
}

// Search scans notes and ranks matches across title, tags, category, summary, and full body.
// Supports both Chinese/CJK substrings and multi-keyword space-separated queries.
func Search(notes []*obsidian.Note, query, category, tag string, limit int) []Hit {
	if limit <= 0 {
		limit = 20
	}
	q := strings.TrimSpace(strings.ToLower(query))
	catFilter := strings.TrimSpace(strings.ToLower(category))
	tagFilter := strings.TrimSpace(strings.ToLower(strings.TrimPrefix(tag, "#")))

	tokens := tokenizeQuery(q)

	var hits []Hit
	for _, n := range notes {
		if catFilter != "" && strings.ToLower(n.Category) != catFilter {
			continue
		}
		if tagFilter != "" && !hasTag(n.Tags, tagFilter) {
			continue
		}

		if q == "" {
			hits = append(hits, Hit{
				Note:    n,
				Score:   1.0,
				Snippet: buildSnippet(n.Content, ""),
			})
			continue
		}

		score := scoreNote(n, q, tokens)
		if score > 0 {
			firstTok := q
			if len(tokens) > 0 {
				firstTok = tokens[0]
			}
			hits = append(hits, Hit{
				Note:    n,
				Score:   score,
				Snippet: buildSnippet(n.Content, firstTok),
			})
		}
	}

	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].Note.UpdatedAt.After(hits[j].Note.UpdatedAt)
	})

	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}

func scoreNote(n *obsidian.Note, fullQuery string, tokens []string) float64 {
	titleL := strings.ToLower(n.Title)
	summaryL := strings.ToLower(n.Summary)
	contentL := strings.ToLower(n.Content)
	catL := strings.ToLower(n.Category)
	tagsL := strings.ToLower(strings.Join(n.Tags, " "))

	var score float64
	if strings.Contains(titleL, fullQuery) {
		score += 12.0
	}
	if strings.Contains(tagsL, fullQuery) {
		score += 9.0
	}
	if strings.Contains(summaryL, fullQuery) {
		score += 6.0
	}
	if strings.Contains(contentL, fullQuery) {
		score += 4.0
	}
	if strings.Contains(catL, fullQuery) {
		score += 3.0
	}

	matchedTokens := 0
	for _, tok := range tokens {
		if tok == "" {
			continue
		}
		tokScore := 0.0
		if strings.Contains(titleL, tok) {
			tokScore += 5.0
		}
		if strings.Contains(tagsL, tok) {
			tokScore += 4.0
		}
		if strings.Contains(summaryL, tok) {
			tokScore += 2.5
		}
		if cnt := strings.Count(contentL, tok); cnt > 0 {
			if cnt > 5 {
				cnt = 5
			}
			tokScore += 1.5 + 0.4*float64(cnt)
		}
		if strings.Contains(catL, tok) {
			tokScore += 1.5
		}
		if tokScore > 0 {
			matchedTokens++
			score += tokScore
		}
	}

	if len(tokens) > 1 && matchedTokens == len(tokens) {
		score *= 1.35
	}
	return score
}

func tokenizeQuery(q string) []string {
	if q == "" {
		return nil
	}
	fields := strings.FieldsFunc(q, func(r rune) bool {
		return unicode.IsSpace(r) || r == ',' || r == '，' || r == ';' || r == '；'
	})
	var out []string
	seen := make(map[string]struct{})
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if _, ok := seen[f]; !ok {
			seen[f] = struct{}{}
			out = append(out, f)
		}
	}
	return out
}

func hasTag(tags []string, want string) bool {
	for _, t := range tags {
		if strings.EqualFold(strings.TrimPrefix(t, "#"), want) {
			return true
		}
	}
	return false
}

func buildSnippet(content, keyword string) string {
	clean := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(content, "\r\n", " "), "\n", " "))
	runes := []rune(clean)
	if len(runes) <= 140 {
		return clean
	}
	if keyword == "" {
		return string(runes[:140]) + "…"
	}

	lowerClean := strings.ToLower(clean)
	byteIdx := strings.Index(lowerClean, strings.ToLower(keyword))
	if byteIdx < 0 {
		return string(runes[:140]) + "…"
	}

	runeIdx := len([]rune(lowerClean[:byteIdx]))
	start := runeIdx - 45
	if start < 0 {
		start = 0
	}
	end := start + 140
	if end > len(runes) {
		end = len(runes)
	}
	prefix := ""
	suffix := ""
	if start > 0 {
		prefix = "…"
	}
	if end < len(runes) {
		suffix = "…"
	}
	return prefix + string(runes[start:end]) + suffix
}
