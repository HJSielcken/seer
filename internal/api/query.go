package api

import "github.com/HJSielcken/seer/internal/indexer"

func indexerQuery(typ, title, imdb string, year int) indexer.Query {
	q := indexer.Query{Type: typ, Title: title, IMDBID: imdb, Year: year}
	if typ == "tv" {
		q.Season = 1
	}
	return q
}
