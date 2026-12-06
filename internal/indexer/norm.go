package indexer

import "github.com/macklus/arrgo/internal/textnorm"

func normTitle(s string) string { return textnorm.Title(s) }
