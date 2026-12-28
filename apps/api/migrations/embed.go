// Package migrations holds the schema's history as goose migrations, embedded
// in every binary that needs them. The numbers are the ones the code and the
// documents refer to; goose reserves 0, so the baseline and 001 share a file.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
