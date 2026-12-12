package blog

import (
	"encoding/xml"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFeedsBothRoutes(t *testing.T) {
	s := testServer(t)
	for _, status := range []string{"published", "draft"} {
		request(t, s, "POST", "/api/posts", testToken, object{
			"title": "甲 & 乙", "excerpt": "a < b", "slug": "feed-" + status, "status": status,
		}, 201)
	}
	site, err := s.site()
	if err != nil {
		t.Fatal(err)
	}
	base := strings.TrimRight(site.PublicURL, "/")
	for route, media := range map[string]string{
		"robots.txt": "text/plain", "rss.xml": "application/rss+xml", "sitemap.xml": "application/xml",
	} {
		var root string
		for _, prefix := range []string{"/", "/api/"} {
			w := httptest.NewRecorder()
			s.ServeHTTP(w, httptest.NewRequest("GET", prefix+route, nil))
			body := w.Body.String()
			if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), media) || (prefix == "/api/" && body != root) {
				t.Fatal(route, w.Code, w.Header(), body)
			}
			root = body
			if route == "robots.txt" {
				if body != "User-agent: *\nAllow: /\nSitemap: "+base+"/sitemap.xml\n" {
					t.Fatal(body)
				}
				continue
			}
			if err := xml.Unmarshal([]byte(body), &struct{}{}); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(body, "feed-draft") || !strings.Contains(body, base+"/post/feed-published") {
				t.Fatal(body)
			}
			if route == "rss.xml" && (!strings.Contains(body, "甲 &amp; 乙") || !strings.Contains(body, "a &lt; b") || !strings.Contains(body, "GMT</pubDate>")) {
				t.Fatal(body)
			}
			if route == "sitemap.xml" && (!strings.Contains(body, "<lastmod>") || !strings.Contains(body, "http://www.sitemaps.org/schemas/sitemap/0.9")) {
				t.Fatal(body)
			}
		}
	}
}
