// Package migrations embeds the SQL schema files so the control plane can
// apply them on startup without an external psql binary (fresh-delivery
// friendly). go:embed can only reach files in this directory subtree, which
// is why the .sql files and this loader live together.
package migrations

import (
	"embed"
	"sort"
)

//go:embed *.sql
var files embed.FS

// File is one ordered migration.
type File struct {
	Name string
	SQL  string
}

// All returns every embedded migration in filename order. Each is expected to
// be idempotent (IF NOT EXISTS), so re-running is safe.
func All() ([]File, error) {
	entries, err := files.ReadDir(".")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	out := make([]File, 0, len(names))
	for _, n := range names {
		b, err := files.ReadFile(n)
		if err != nil {
			return nil, err
		}
		out = append(out, File{Name: n, SQL: string(b)})
	}
	return out, nil
}
