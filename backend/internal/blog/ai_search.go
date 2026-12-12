package blog

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

type aiPassage struct {
	Label   string `json:"label"`
	Snippet string `json:"snippet"`
	Score   int    `json:"score"`
}

type aiSource struct {
	Title    string      `json:"title"`
	Slug     string      `json:"slug"`
	URL      string      `json:"url"`
	Excerpt  string      `json:"excerpt"`
	Tags     []string    `json:"tags,omitempty"`
	Passages []aiPassage `json:"passages"`
	score    int
}

var (
	aiWords     = regexp.MustCompile(`[a-z0-9_+#.-]+|[\p{Han}]+`)
	aiStopWords = strings.Fields("一下 这个 那个 什么 怎么 为什么 为什 怎样 如何 可以 博客 文章 里面 关于 帮我 告诉 请问 the and with from")
	aiSummary   = regexp.MustCompile(`概括|摘要|总结|概述|主要内容|讲了什么|写了什么|说了什么|要点`)
	aiByTitle   = regexp.MustCompile(`^《([^》]+)》`)
	aiExample   = regexp.MustCompile(`例子|举例|实例|示例`)
	aiOmit      = regexp.MustCompile("(?s)```.*?```|!\\[[^\\]]*\\]\\([^)]+\\)")
	aiLinks     = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
)

// Retain exact phrases and add overlapping Han pairs, so questions do not
// need spaces around a term such as 轻量.
func aiTerms(query string) []string {
	seen := make(map[string]bool)
	var terms []string
	add := func(term string) {
		if !seen[term] && !slices.Contains(aiStopWords, term) {
			terms = append(terms, term)
			seen[term] = true
		}
	}
	query = strings.ReplaceAll(strings.ToLower(query), "关键词", " ")
	for _, word := range aiWords.FindAllString(query, -1) {
		chars := []rune(word)
		if len(chars) < 2 {
			continue
		}
		add(word)
		if unicode.Is(unicode.Han, chars[0]) && len(chars) > 2 {
			for i := 0; i+1 < len(chars); i++ {
				add(string(chars[i : i+2]))
			}
		}
	}
	return terms
}

func findSources(posts []Post, questions []string, slug string) []aiSource {
	// Follow-up wording such as “举一个例子” should not pull in unrelated posts.
	topic, question := questions[0], questions[len(questions)-1]
	byTitle := aiByTitle.FindStringSubmatch(topic)
	terms := aiTerms(topic)
	sources := make([]aiSource, 0)
	for _, post := range posts {
		if post.Status != "published" || (slug != "" && post.Slug != slug) {
			continue
		}
		if byTitle != nil && post.Title != byTitle[1] {
			continue
		}
		source := sourceFor(post)
		summarize := byTitle != nil || (slug != "" && aiSummary.MatchString(topic))
		for _, p := range bestPassages(post, terms, summarize, aiExample.MatchString(question)) {
			source.score += p.Score
			source.Passages = append(source.Passages, p)
		}
		if source.score > 0 {
			sources = append(sources, source)
		}
	}
	slices.SortStableFunc(sources, func(a, b aiSource) int { return cmp.Compare(b.score, a.score) })
	return sources[:min(3, len(sources))]
}

func bestPassages(post Post, terms []string, summarize, example bool) []aiPassage {
	var matches []aiPassage
	var preview aiPassage
	var illustration, detail aiPassage
	add := func(label, text string, weight int) {
		heading := strings.HasPrefix(strings.TrimSpace(text), "#")
		text = strings.Join(strings.Fields(strings.Trim(text, " \t\r#>*_`~-")), " ")
		if text == "" || (label == "正文" && text == post.Title) {
			return
		}
		lower := strings.ToLower(text)
		score, first := 0, len(lower)
		for _, term := range terms {
			if index := strings.Index(lower, term); index >= 0 {
				score += weight
				first = min(first, index)
			}
		}
		bodyCandidate := example && label == "正文" && !heading && text != post.Excerpt
		if score == 0 && !bodyCandidate && (label == "标题" || preview.Snippet != "") {
			return
		}
		if utf8.RuneCountInString(text) > 180 {
			start := 0
			if score > 0 {
				start = max(0, utf8.RuneCountInString(lower[:first])-60)
			}
			chars := []rune(text)
			end := min(len(chars), start+180)
			text = string(chars[start:end])
			if start > 0 {
				text = "…" + text
			}
			if end < len(chars) {
				text += "…"
			}
		}
		p := aiPassage{label, text, score}
		if bodyCandidate {
			if strings.Contains(text, "例如") || strings.Contains(text, "比如") || aiExample.MatchString(text) {
				if illustration.Snippet == "" || p.Score > illustration.Score {
					illustration = p
				}
			} else if detail.Snippet == "" || p.Score > detail.Score ||
				(p.Score == detail.Score && strings.Count(text, "。") > strings.Count(detail.Snippet, "。")) {
				detail = p
			}
		}
		if score > 0 {
			matches = append(matches, p)
		} else if preview.Snippet == "" {
			preview = p
		}
	}
	add("标题", post.Title, 6)
	add("摘要", post.Excerpt, 4)
	content := aiLinks.ReplaceAllString(aiOmit.ReplaceAllString(post.Content, " "), "$1")
	// Keep adjacent sentences together so a claim retains its explanation.
	for text := range strings.Lines(content) {
		add("正文", text, 1)
	}
	// A title hit alone is not useful reading material. Include the actual
	// excerpt (or first paragraph) for that post and for scoped summaries.
	if preview.Snippet != "" && ((summarize && len(matches) == 0) || (len(matches) == 1 && matches[0].Label == "标题")) {
		preview.Score = 1
		matches = append(matches, preview)
	}
	slices.SortStableFunc(matches, func(a, b aiPassage) int { return cmp.Compare(b.Score, a.Score) })
	// Only use a supporting paragraph after the article itself has matched.
	if illustration.Snippet == "" {
		illustration = detail
	}
	if len(matches) > 0 && illustration.Snippet != "" && matches[0] != illustration {
		return []aiPassage{illustration, matches[0]}
	}
	return matches[:min(2, len(matches))]
}

func localAnswer(sources []aiSource) string {
	var parts []string
	for i, src := range sources[:min(2, len(sources))] {
		p := src.Passages[0]
		if p.Label == "标题" && len(src.Passages) > 1 {
			p = src.Passages[1]
		}
		parts = append(parts, fmt.Sprintf("《%s》的%s提到：%s [%d]", src.Title, p.Label, p.Snippet, i+1))
	}
	return "我从你的博客里找到了这些相关内容：\n\n" + strings.Join(parts, "\n\n")
}
