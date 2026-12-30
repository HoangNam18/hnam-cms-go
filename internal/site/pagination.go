package site

import "strconv"

const publicPageSize = 20
const maxPublicPage = 10000

type pagination struct {
	PreviousPage, NextPage int
}

func parsePublicPage(raw string) (int, bool) {
	if raw == "" {
		return 1, true
	}
	number, err := strconv.Atoi(raw)
	return number, err == nil && number >= 1 && number <= maxPublicPage
}
