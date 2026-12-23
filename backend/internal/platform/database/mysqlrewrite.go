package database

import (
	"regexp"
	"strings"
)

var (
	onConflictRe    = regexp.MustCompile(`(?is)ON\s+CONFLICT\s*\([^)]*\)\s+DO\s+UPDATE\s+SET\s+`)
	excludedRe      = regexp.MustCompile(`(?i)\b(\w+)\s*=\s*excluded\.(\w+)`)
	insertReplaceRe = regexp.MustCompile(`(?i)INSERT\s+OR\s+REPLACE\s+INTO`)
	insertIgnoreRe  = regexp.MustCompile(`(?i)INSERT\s+OR\s+IGNORE\s+INTO`)
	sqlKeyFix       = regexp.MustCompile("(?i)\\b(PRIMARY|FOREIGN|UNIQUE|DUPLICATE) `KEY`")
)

// mysqlRewrite 把 SQLite/PostgreSQL 风格的冲突语法改写为 MySQL 形式。
// 这让 store 里已有的 ON CONFLICT … DO UPDATE 与 INSERT OR REPLACE 无须逐处修改。
func mysqlRewrite(query string) string {
	q := insertReplaceRe.ReplaceAllString(query, "REPLACE INTO")
	q = insertIgnoreRe.ReplaceAllString(q, "INSERT IGNORE INTO")

	loc := onConflictRe.FindStringIndex(q)
	if loc != nil {
		head := q[:loc[0]]
		tail := excludedRe.ReplaceAllString(q[loc[1]:], "$1 = VALUES($2)")
		q = head + "ON DUPLICATE KEY UPDATE " + tail
	}
	q = quoteMySQLReserved(q)
	// 引用阶段会把 SQL 关键字里的 KEY 也当成标识符，这里还原。
	return sqlKeyFix.ReplaceAllString(q, "$1 KEY")
}

// quoteMySQLReserved 给 MySQL 保留字标识符加反引号。
// 只处理本项目实际用到的 rank / rows；跳过字符串、反引号标识符与注释。
func quoteMySQLReserved(query string) string {
	var b strings.Builder
	b.Grow(len(query) + 16)
	for i := 0; i < len(query); {
		c := query[i]
		switch {
		case c == '\'':
			j := i + 1
			for j < len(query) {
				if query[j] == '\'' {
					if j+1 < len(query) && query[j+1] == '\'' {
						j += 2
						continue
					}
					j++
					break
				}
				j++
			}
			b.WriteString(query[i:j])
			i = j
		case c == '`':
			j := i + 1
			for j < len(query) {
				if query[j] == '`' {
					if j+1 < len(query) && query[j+1] == '`' {
						j += 2
						continue
					}
					j++
					break
				}
				j++
			}
			b.WriteString(query[i:j])
			i = j
		case c == '-' && i+1 < len(query) && query[i+1] == '-':
			j := i
			for j < len(query) && query[j] != '\n' {
				j++
			}
			b.WriteString(query[i:j])
			i = j
		case c == '/' && i+1 < len(query) && query[i+1] == '*':
			j := i + 2
			for j+1 < len(query) && !(query[j] == '*' && query[j+1] == '/') {
				j++
			}
			if j+1 < len(query) {
				j += 2
			} else {
				j = len(query)
			}
			b.WriteString(query[i:j])
			i = j
		case isIdentStart(c):
			j := i
			for j < len(query) && isIdentChar(query[j]) {
				j++
			}
			word := query[i:j]
			switch strings.ToLower(word) {
			case "rank", "rows", "key":
				b.WriteByte('`')
				b.WriteString(word)
				b.WriteByte('`')
			default:
				b.WriteString(word)
			}
			i = j
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String()
}

func isIdentStart(c byte) bool {
	return c == '_' || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

func isIdentChar(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}
