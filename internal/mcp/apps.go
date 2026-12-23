package mcp

import (
	"context"
	"embed"
	"fmt"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Components in the chat (the MCP Apps extension): a tool names a page, the
// chat shows it in a frame and hands it the answer of the tool. Its buttons
// call the same tools, through the chat. Chats that don't know this show the
// answer as text.

const (
	appsExtension = "io.modelcontextprotocol/ui"
	appMIME       = "text/html;profile=mcp-app"
)

//go:embed ui
var uiFiles embed.FS

// componentOf tells which page draws the answer of a tool. All tools with the
// same one answer alike.
var componentOf = map[string]string{
	"search_library": "titles", "search_titles": "titles", "discover": "titles", "related": "titles", "show_titles": "titles", "add_title": "titles", "set_auto_download": "titles",
	"search_downloads": "releases",
	"downloads":        "downloads", "start_download": "downloads",
	"get_title":          "title",
	"history":            "activity",
	"torrents":           "torrents",
	"search_performance": "speed",
	"status":             "status",
}

var components = []struct{ name, title string }{
	{"titles", "Movies and series"}, {"releases", "Downloads to pick from"}, {"downloads", "Downloads"}, {"title", "A title"}, {"activity", "Activity"}, {"torrents", "Torrents"}, {"speed", "Search performance"}, {"status", "Status of seer"},
}

func componentURI(name string) string { return "ui://seer/" + name }

// componentPage puts a page together. It loads nothing but posters: a chat
// lets it load no other scripts.
func componentPage(name, title string) string {
	read := func(file string) string {
		b, _ := uiFiles.ReadFile("ui/" + file) // not every page has its own style
		return strings.TrimSpace(string(b))
	}
	return fmt.Sprintf(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>%s</title>
<style>%s
%s</style></head>
<body><div id="app"><p class="empty">Loading.</p></div>
<script>%s
%s</script></body></html>
`, title, read("base.css"), read(name+".css"), read("base.js"), read(name+".js"))
}

func addComponents(srv *sdk.Server) {
	for _, c := range components {
		uri, html := componentURI(c.name), componentPage(c.name, c.title)
		srv.AddResource(&sdk.Resource{URI: uri, Name: "seer-" + c.name, Title: c.title, MIMEType: appMIME},
			func(context.Context, *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
				return &sdk.ReadResourceResult{Contents: []*sdk.ResourceContents{{URI: uri, MIMEType: appMIME, Text: html, Meta: sdk.Meta{"ui": map[string]any{
					"csp": map[string]any{"resourceDomains": []string{"https://image.tmdb.org"}, "connectDomains": []string{}}, "prefersBorder": true,
				}}}}}, nil
			})
	}
}
