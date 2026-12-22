// Package migrations 内嵌数据库迁移脚本。
//
// SQL 文件按文件名排序执行，版本号即文件名。新增迁移请使用递增编号，
// 且已发布的迁移文件不得修改（见 migrations/README.md）。
package migrations

import "embed"

// FS 包含全部 *.sql 迁移脚本。
//
//go:embed *.sql
var FS embed.FS
