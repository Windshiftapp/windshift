package database

import "golang.org/x/text/cases"

var searchFold = cases.Fold()

// FoldSearchText applies Unicode case folding for case-insensitive matching.
func FoldSearchText(value string) string {
	return searchFold.String(value)
}
