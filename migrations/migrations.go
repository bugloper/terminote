// Package migrations embeds the SQL schema migrations into the binary.
package migrations

import "embed"

// FS holds files named NNNN_description.sql, numbered from 0001 without gaps.
//
//go:embed *.sql
var FS embed.FS
