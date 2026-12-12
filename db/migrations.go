// Package db compiles every service's migrations into its binary,
// so an image always carries exactly the schema its code was written for
package db

import (
	"embed"
	"io/fs"
	"path"
)

//go:embed */migrations/*.sql
var files embed.FS

func Migrations(service string) fs.FS {
	sub, err := fs.Sub(files, path.Join(service, "migrations"))
	if err != nil {
		panic(err)
	}

	return sub
}
