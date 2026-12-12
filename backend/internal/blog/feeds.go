package blog

import (
	"encoding/xml"
	"io"
	"net/http"
	"path"
	"strings"
	"time"
)

type sitemapEntry struct {
	Location string `xml:"loc"`
	LastMod  string `xml:"lastmod,omitempty"`
}

type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	Description string `xml:"description"`
	PubDate     string `xml:"pubDate,omitempty"`
}

func (s *Server) feed(w http.ResponseWriter, r *http.Request) error {
	site, err := s.site()
	if err != nil {
		return err
	}
	base := strings.TrimRight(site.PublicURL, "/")
	name := path.Base(r.URL.Path)
	if name == "robots.txt" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, err = io.WriteString(w, "User-agent: *\nAllow: /\nSitemap: "+base+"/sitemap.xml\n")
		return err
	}
	posts, err := s.posts(false, "")
	if err != nil {
		return err
	}
	var data []byte
	switch name {
	case "sitemap.xml":
		doc := struct {
			XMLName xml.Name       `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 urlset"`
			URLs    []sitemapEntry `xml:"url"`
		}{URLs: []sitemapEntry{{Location: base}}}
		for _, p := range posts {
			doc.URLs = append(doc.URLs, sitemapEntry{base + "/post/" + p.Slug, p.UpdatedAt.UTC().Format(time.RFC3339Nano)})
		}
		data, err = xml.Marshal(doc)
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	case "rss.xml":
		doc := struct {
			XMLName xml.Name `xml:"rss"`
			Version string   `xml:"version,attr"`
			Channel struct {
				rssItem
				Items []rssItem `xml:"item"`
			} `xml:"channel"`
		}{Version: "2.0"}
		doc.Channel.rssItem = rssItem{Title: site.Title, Link: base, Description: site.Description}
		for _, p := range posts {
			date := p.CreatedAt
			if p.PublishedAt != nil {
				date = *p.PublishedAt
			}
			doc.Channel.Items = append(doc.Channel.Items, rssItem{
				Title: p.Title, Link: base + "/post/" + p.Slug, Description: p.Excerpt,
				PubDate: date.UTC().Format(http.TimeFormat),
			})
		}
		data, err = xml.Marshal(doc)
		w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	default:
		return fail(http.StatusNotFound, "Route not found")
	}
	if err != nil {
		return err
	}
	_, err = w.Write(append([]byte(xml.Header), data...))
	return err
}
