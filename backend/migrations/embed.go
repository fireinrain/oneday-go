// Package migrations 内嵌数据库迁移脚本。
//
// SQL 文件按文件名排序执行，版本号即文件名。新增迁移请使用递增编号，
// 且已发布的迁移文件不得修改（见 migrations/README.md）。
package migrations

import (
	"embed"
	"io/fs"
)

//go:embed *.sql postgres/*.sql mysql/*.sql
var embedded embed.FS

// FS 是 SQLite 迁移集（根目录）。
var FS fs.FS = mustSub(".")

// Postgres 是 PostgreSQL 迁移集（postgres/ 子目录，由脚本生成）。
var Postgres fs.FS = mustSub("postgres")

// MySQL 是 MySQL 迁移集（mysql/ 子目录，由脚本生成）。
var MySQL fs.FS = mustSub("mysql")

func mustSub(dir string) fs.FS {
	sub, err := fs.Sub(embedded, dir)
	if err != nil {
		panic(err)
	}
	return sub
}
