package auth

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/fireinrain/oneday-go/backend/internal/platform/database"
	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
)

// ErrUserNotFound 表示用户不存在。
var ErrUserNotFound = errors.New("用户不存在")

// ErrDuplicateUser 表示用户名或邮箱冲突。
var ErrDuplicateUser = errors.New("用户名或邮箱已存在")

// UserChanges 是用户可编辑字段，nil 表示不修改。
type UserChanges struct {
	Email       *string
	Role        *string
	Status      *string
	DisplayName *string
}

// Repository 是认证模块的持久化接口。
// 上层只依赖接口，便于用内存实现做单元测试。
type Repository interface {
	CountUsers(ctx context.Context) (int, error)
	ListUsers(ctx context.Context) ([]User, error)
	GetUser(ctx context.Context, id int64) (*User, error)
	FindUserByAccount(ctx context.Context, account string) (*User, error)
	CreateUser(ctx context.Context, u User) (int64, error)
	UpdateUser(ctx context.Context, id int64, ch UserChanges, updatedAt string) error
	DeleteUser(ctx context.Context, id int64) error
	SetPassword(ctx context.Context, id int64, hash, updatedAt string) error
	TouchLogin(ctx context.Context, id int64, at string) error
	CountActiveSuperAdmins(ctx context.Context) (int, error)

	CreateSession(ctx context.Context, s Session) error
	GetSession(ctx context.Context, tokenHash string) (*Session, error)
	DeleteSession(ctx context.Context, tokenHash string) error
	DeleteUserSessions(ctx context.Context, userID int64) error
	PurgeExpiredSessions(ctx context.Context, now string) error
}

// SQLRepository 是 Repository 的 database/sql 实现。
type SQLRepository struct {
	db      *sql.DB
	dialect database.Dialect
}

// SetDialect 设置 SQL 方言（由启动装配层注入）。
func (r *SQLRepository) SetDialect(d database.Dialect) {
	if d != nil {
		r.dialect = d
	}
}

func (r *SQLRepository) dialectOr() database.Dialect {
	if r.dialect == nil {
		return database.SQLiteDialect()
	}
	return r.dialect
}

// NewSQLRepository 创建 SQL 实现。
func NewSQLRepository(db *sql.DB) *SQLRepository {
	return &SQLRepository{db: db}
}

const userColumns = `id, username, email, password_hash,
	COALESCE(role,'viewer'), COALESCE(status,'active'), COALESCE(display_name,''),
	COALESCE(is_builtin,0), COALESCE(last_login_at,''), COALESCE(created_at,''), COALESCE(updated_at,'')`

func scanUser(row interface{ Scan(...any) error }) (*User, error) {
	var (
		u         User
		isBuiltin int
	)
	if err := row.Scan(&u.ID, &u.Username, &u.Email, &u.PasswordHash, &u.Role, &u.Status,
		&u.DisplayName, &isBuiltin, &u.LastLoginAt, &u.CreatedAt, &u.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUserNotFound
		}
		return nil, err
	}
	u.IsBuiltin = isBuiltin != 0
	return &u, nil
}

func (r *SQLRepository) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM users`).Scan(&n)
	return n, err
}

func (r *SQLRepository) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+userColumns+` FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

func (r *SQLRepository) GetUser(ctx context.Context, id int64) (*User, error) {
	row := r.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE id = ?`, id)
	return scanUser(row)
}

func (r *SQLRepository) FindUserByAccount(ctx context.Context, account string) (*User, error) {
	row := r.db.QueryRowContext(ctx,
		`SELECT `+userColumns+` FROM users WHERE username = ? OR email = ? LIMIT 1`, account, account)
	return scanUser(row)
}

func (r *SQLRepository) CreateUser(ctx context.Context, u User) (int64, error) {
	id, err := database.InsertReturningID(ctx, r.db, r.dialectOr(),
		`INSERT INTO users(username, email, password_hash, role, status, display_name, is_builtin, created_at, updated_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.Username, u.Email, u.PasswordHash, u.Role, u.Status, u.DisplayName, boolToInt(u.IsBuiltin), u.CreatedAt, u.UpdatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return 0, ErrDuplicateUser
		}
		return 0, err
	}
	return id, nil
}

func (r *SQLRepository) UpdateUser(ctx context.Context, id int64, ch UserChanges, updatedAt string) error {
	sets := make([]string, 0, 5)
	args := make([]any, 0, 6)
	if ch.Email != nil {
		sets, args = append(sets, "email = ?"), append(args, *ch.Email)
	}
	if ch.Role != nil {
		sets, args = append(sets, "role = ?"), append(args, *ch.Role)
	}
	if ch.Status != nil {
		sets, args = append(sets, "status = ?"), append(args, *ch.Status)
	}
	if ch.DisplayName != nil {
		sets, args = append(sets, "display_name = ?"), append(args, *ch.DisplayName)
	}
	if len(sets) == 0 {
		return nil
	}
	sets, args = append(sets, "updated_at = ?"), append(args, updatedAt)
	args = append(args, id)
	_, err := r.db.ExecContext(ctx, `UPDATE users SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...)
	if err != nil && isUniqueViolation(err) {
		return ErrDuplicateUser
	}
	return err
}

func (r *SQLRepository) DeleteUser(ctx context.Context, id int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
	return err
}

func (r *SQLRepository) SetPassword(ctx context.Context, id int64, hash, updatedAt string) error {
	_, err := r.db.ExecContext(ctx,
		`UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`, hash, updatedAt, id)
	return err
}

func (r *SQLRepository) TouchLogin(ctx context.Context, id int64, at string) error {
	if id == 0 {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `UPDATE users SET last_login_at = ? WHERE id = ?`, at, id)
	return err
}

func (r *SQLRepository) CountActiveSuperAdmins(ctx context.Context) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM users WHERE role = 'super_admin' AND status = 'active'`).Scan(&n)
	return n, err
}

func (r *SQLRepository) CreateSession(ctx context.Context, s Session) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO auth_session(token_hash, user_id, expires_at, created_at) VALUES(?, ?, ?, ?)`,
		s.TokenHash, s.UserID, s.ExpiresAt, s.CreatedAt)
	return err
}

func (r *SQLRepository) GetSession(ctx context.Context, tokenHash string) (*Session, error) {
	var s Session
	err := r.db.QueryRowContext(ctx,
		`SELECT token_hash, user_id, expires_at, COALESCE(created_at,'') FROM auth_session WHERE token_hash = ?`,
		tokenHash).Scan(&s.TokenHash, &s.UserID, &s.ExpiresAt, &s.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (r *SQLRepository) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM auth_session WHERE token_hash = ?`, tokenHash)
	return err
}

func (r *SQLRepository) DeleteUserSessions(ctx context.Context, userID int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM auth_session WHERE user_id = ?`, userID)
	return err
}

func (r *SQLRepository) PurgeExpiredSessions(ctx context.Context, now string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM auth_session WHERE expires_at <= ?`, now)
	return err
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return true
	}
	var myErr *mysql.MySQLError
	if errors.As(err, &myErr) && myErr.Number == 1062 {
		return true
	}
	// 兜底：兼容包装后的驱动错误与测试内存实现。
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint") ||
		strings.Contains(msg, "constraint failed") ||
		strings.Contains(msg, "duplicate entry")
}

// ensure interface compliance.
var _ Repository = (*SQLRepository)(nil)
