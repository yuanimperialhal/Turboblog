package blog

import (
	"strings"
	"testing"
)

func TestAskFollowUpReferences(t *testing.T) {
	posts := []Post{
		{Title: "复习计划", Content: "每周复习一次。", Slug: "plan", Status: "published"},
		{Title: "问题汇总", Content: "收集新出现的问题。", Slug: "other", Status: "published"},
	}
	query := withHistory("再说说", []any{object{"role": "user", "content": "复习计划"}})
	sources := findSources(posts, query, "")
	if len(sources) != 1 || sources[0].Slug != "plan" {
		t.Errorf("unrelated sources: %+v", sources)
	}
	if answer := localAnswer(sources); !strings.Contains(answer, "每周复习一次") || !strings.Contains(answer, "[1]") {
		t.Errorf("missing citation: %s", answer)
	}
}

func TestAskSuggestedPrompts(t *testing.T) {
	posts := []Post{
		{Title: "一个例子和要点", Content: "做一个具体例子值得记住。", Slug: "other", Status: "published"},
		{Title: "复习计划", Excerpt: "按日程复习。", Content: "例如，每周复习一次。", Slug: "plan", Status: "published"},
		{Title: "另一篇复习计划", Content: "不要引入同名词条。", Slug: "another", Status: "published"},
	}
	const topic = "《复习计划》讲了什么？"
	history := []any{object{"role": "user", "content": topic}}
	for _, prompt := range []string{topic, "请举一个具体例子。", "有哪些要点值得记住？"} {
		sources := findSources(posts, withHistory(prompt, history), "")
		if len(sources) != 1 || sources[0].Slug != "plan" {
			t.Errorf("%s: %+v", prompt, sources)
			continue
		}
		if prompt == "请举一个具体例子。" && !strings.Contains(localAnswer(sources), "每周复习一次") {
			t.Error(localAnswer(sources))
		}
	}
}

func TestAskUnknownKeywordAndLongPassage(t *testing.T) {
	posts := []Post{
		{Title: "写作", Content: "记得几个关键词就能搜到。", Slug: "text", Status: "published"},
		{Title: "部署", Content: strings.Repeat("背景", 120) + "分片备份", Slug: "files", Status: "published"},
	}
	if sources := findSources(posts, withHistory("完全不存在的关键词xyzxyz", nil), ""); len(sources) != 0 {
		t.Errorf("generic keyword matched: %+v", sources)
	}
	sources := findSources(posts, withHistory("分片备份", nil), "")
	if len(sources) != 1 || !strings.Contains(localAnswer(sources), "分片备份") {
		t.Errorf("keyword missing in excerpt: %+v", sources)
	}
}
