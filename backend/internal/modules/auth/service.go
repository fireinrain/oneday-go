package auth

import (
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fireinrain/oneday-go/backend/internal/shared/apperr"
)

const (
	// SessionDays 是会话有效期（与原项目一致）。
	SessionDays = 7
	// pbkdf2Iterations 与 Python 实现一致；校验时以存储值为准。
	pbkdf2Iterations = 200_000
)

// cnZone 固定东八区，避免依赖运行环境时区。数据库中的时间字符串
// 与原系统一样使用该时区的本地时间。
var cnZone = time.FixedZone("CST", 8*3600)

// DefaultAdminPassword 是生产不可使用的默认管理员密码。
const DefaultAdminPassword = "admin123"

// Config 是认证模块配置。
type Config struct {
	AdminEmail    string
	AdminPassword string
	// AllowLegacyToken 是否接受旧版由管理员账号密码派生的稳定令牌。
	// 默认关闭；即使开启，管理员密码为默认值时也不会启用（与 Python 一致）。
	AllowLegacyToken bool
	// 登录失败限流（<=0 使用默认值：同 IP+账号 5 次 / 同 IP 20 次 / 15 分钟）。
	LoginMaxFails   int
	LoginIPMaxFails int
	LoginWindow     time.Duration
	// CookieSecure 强制会话 Cookie 带 Secure（TLS 请求/代理头可自动启用）。
	CookieSecure bool
}

// CookieSecure 返回是否强制会话 Cookie 使用 Secure 属性。
func (s *Service) CookieSecure() bool { return s != nil && s.cfg.CookieSecure }

// principalCacheTTL 是 token→主体 的短缓存时长；用户/会话的任何变更都会清空缓存。
const principalCacheTTL = 30 * time.Second

// principalCacheMax 限制缓存条目数，防止异常流量把内存撑大。
const principalCacheMax = 512

type cachedPrincipal struct {
	principal        *Principal
	sessionExpiresAt string
	expiresAt        time.Time
}

// Service 承载认证与用户管理业务规则。
type Service struct {
	repo        Repository
	cfg         Config
	now         func() time.Time
	legacyToken string
	loginGuard  *LoginGuard

	// 热路径缓存：每个 API 请求原本要做会话表 + 用户表两次查询，命中时零查询。
	mu         sync.Mutex
	principals map[string]cachedPrincipal
	// adminMu 串行化会用“先计数再写入”的用户管理操作（最后一名启用超管保护）。
	adminMu sync.Mutex
}

// NewService 创建认证服务。now 可在测试中替换。
//
// 旧版稳定令牌默认关闭：它不查会话表、无法吊销，且在默认管理员密码下可被推导。
// 仅当 AllowLegacyToken=true 且管理员密码不是默认值时才启用。
func NewService(repo Repository, cfg Config) *Service {
	s := &Service{
		repo:       repo,
		cfg:        cfg,
		now:        time.Now,
		loginGuard: NewLoginGuard(cfg.LoginMaxFails, cfg.LoginIPMaxFails, cfg.LoginWindow),
	}
	if cfg.AllowLegacyToken {
		if cfg.AdminPassword == "" || cfg.AdminPassword == DefaultAdminPassword {
			slog.Default().Warn("旧版稳定令牌未启用：请先修改默认管理员密码")
		} else {
			s.legacyToken = LegacyToken(cfg.AdminEmail, cfg.AdminPassword)
		}
	}
	return s
}

// LoginGuard 返回登录失败限流器（供 Handler 查询/测试）。
func (s *Service) LoginGuard() *LoginGuard { return s.loginGuard }

// LoginWithLimit 在 Login 之前做登录失败限流：
// 同一 (IP, 账号) 或同一 IP 超过窗口内失败上限返回 429。
// 只对凭证错误（401）计数，成功登录清零该 (IP, 账号) 的失败计数。
func (s *Service) LoginWithLimit(ctx context.Context, req LoginRequest, ip string) (*LoginResponse, error) {
	account := strings.TrimSpace(req.Account())
	if wait := s.loginGuard.RetryAfter(ip, account); wait > 0 {
		secs := int(wait.Seconds()) + 1
		if secs < 1 {
			secs = 1
		}
		return nil, apperr.New(http.StatusTooManyRequests, http.StatusTooManyRequests,
			fmt.Sprintf("登录尝试过多，请 %d 秒后再试", secs))
	}
	res, err := s.Login(ctx, req)
	if err != nil {
		if ae, ok := apperr.As(err); ok && ae.Status == http.StatusUnauthorized {
			s.loginGuard.Fail(ip, account)
		}
		return nil, err
	}
	s.loginGuard.Success(ip, account)
	return res, nil
}

// Init 在启动时执行幂等初始化：首次启动种子内置超级管理员，并清理过期会话。
func (s *Service) Init(ctx context.Context) error {
	n, err := s.repo.CountUsers(ctx)
	if err != nil {
		return apperr.Internal(err)
	}
	if n == 0 {
		now := s.nowString()
		hash, err := HashPassword(s.cfg.AdminPassword)
		if err != nil {
			return apperr.Internal(err)
		}
		if _, err := s.repo.CreateUser(ctx, User{
			Username:     s.cfg.AdminEmail,
			Email:        s.cfg.AdminEmail,
			PasswordHash: hash,
			Role:         "super_admin",
			Status:       "active",
			DisplayName:  "超级管理员",
			IsBuiltin:    true,
			CreatedAt:    now,
			UpdatedAt:    now,
		}); err != nil && !errors.Is(err, ErrDuplicateUser) {
			return apperr.Internal(err)
		}
	}
	if err := s.repo.PurgeExpiredSessions(ctx, s.nowString()); err != nil {
		return apperr.Internal(err)
	}
	return nil
}

// DefaultAdminPasswordInUse 检查是否存在启用中的超级管理员仍在使用默认密码。
// 仅用于启动时告警，不阻断启动；通过实际密码哈希校验，避免管理员已改密后误报。
func (s *Service) DefaultAdminPasswordInUse(ctx context.Context) (bool, error) {
	users, err := s.repo.ListUsers(ctx)
	if err != nil {
		return false, apperr.Internal(err)
	}
	for _, u := range users {
		if u.Role != "super_admin" {
			continue
		}
		if u.Status != "" && u.Status != "active" {
			continue
		}
		if VerifyPassword(DefaultAdminPassword, u.PasswordHash) {
			return true, nil
		}
	}
	return false, nil
}

// Login 校验账号密码并创建会话。
func (s *Service) Login(ctx context.Context, req LoginRequest) (*LoginResponse, error) {
	account := strings.TrimSpace(req.Account())
	if account == "" || req.Password == "" {
		return nil, apperr.Unauthorized("账号或密码错误")
	}
	u, err := s.repo.FindUserByAccount(ctx, account)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return nil, apperr.Unauthorized("账号或密码错误")
		}
		return nil, apperr.Internal(err)
	}
	if !VerifyPassword(req.Password, u.PasswordHash) {
		return nil, apperr.Unauthorized("账号或密码错误")
	}
	p := principalOf(u, false)
	if p == nil {
		return nil, apperr.Forbidden("账号已停用")
	}

	token := newToken()
	now := s.now()
	if err := s.repo.CreateSession(ctx, Session{
		TokenHash: hashToken(token),
		UserID:    u.ID,
		ExpiresAt: now.AddDate(0, 0, SessionDays).Format(timeLayout),
		CreatedAt: now.Format(timeLayout),
	}); err != nil {
		return nil, apperr.Internal(err)
	}
	if err := s.repo.TouchLogin(ctx, u.ID, now.Format(timeLayout)); err != nil {
		return nil, apperr.Internal(err)
	}

	return &LoginResponse{PrincipalPayload: p.Payload(), Token: token}, nil
}

// Logout 删除当前 token 对应的会话；空 token 视为成功。
func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	hash := hashToken(token)
	if err := s.repo.DeleteSession(ctx, hash); err != nil {
		return apperr.Internal(err)
	}
	s.invalidateToken(hash)
	return nil
}

// invalidateToken 移除单个 token 的缓存主体（登出时调用）。
func (s *Service) invalidateToken(tokenHash string) {
	s.mu.Lock()
	delete(s.principals, tokenHash)
	s.mu.Unlock()
}

// invalidatePrincipals 清空全部缓存（用户角色/状态/密码/会话发生变化时调用）。
func (s *Service) invalidatePrincipals() {
	s.mu.Lock()
	s.principals = nil
	s.mu.Unlock()
}

func (s *Service) cachedPrincipal(tokenHash string) (*Principal, bool) {
	s.mu.Lock()
	entry, ok := s.principals[tokenHash]
	s.mu.Unlock()
	if !ok {
		return nil, false
	}
	if !s.now().Before(entry.expiresAt) || s.nowString() >= entry.sessionExpiresAt {
		s.invalidateToken(tokenHash)
		return nil, false
	}
	return entry.principal, true
}

func (s *Service) putPrincipal(tokenHash string, p *Principal, sessionExpiresAt string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.principals == nil {
		s.principals = make(map[string]cachedPrincipal)
	}
	if len(s.principals) >= principalCacheMax {
		// 满了就整体清空；主体缓存只是加速，清空不影响正确性。
		s.principals = make(map[string]cachedPrincipal)
	}
	s.principals[tokenHash] = cachedPrincipal{
		principal:        p,
		sessionExpiresAt: sessionExpiresAt,
		expiresAt:        s.now().Add(principalCacheTTL),
	}
}

// ResolveToken 解析 token 为主体。无 token / 无效 / 过期返回 (nil, nil)，
// 只有数据库错误才返回 err。
func (s *Service) ResolveToken(ctx context.Context, token string) (*Principal, error) {
	if token == "" {
		return nil, nil
	}
	if s.legacyToken != "" && hmac.Equal([]byte(token), []byte(s.legacyToken)) {
		return &Principal{
			ID:          0,
			Username:    s.cfg.AdminEmail,
			Email:       s.cfg.AdminEmail,
			Role:        "super_admin",
			DisplayName: "超级管理员",
			Permissions: RolePermissions["super_admin"],
			IsLegacy:    true,
		}, nil
	}

	tokenHash := hashToken(token)
	if p, ok := s.cachedPrincipal(tokenHash); ok {
		return p, nil
	}

	sess, err := s.repo.GetSession(ctx, tokenHash)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	if sess == nil || sess.ExpiresAt <= s.nowString() {
		return nil, nil
	}
	u, err := s.repo.GetUser(ctx, sess.UserID)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return nil, nil
		}
		return nil, apperr.Internal(err)
	}
	p := principalOf(u, false)
	if p != nil {
		s.putPrincipal(tokenHash, p, sess.ExpiresAt)
	}
	return p, nil
}

// ListUsers 返回分页用户视图。
func (s *Service) ListUsers(ctx context.Context, page, pageSize int) ([]UserView, int, error) {
	users, err := s.repo.ListUsers(ctx)
	if err != nil {
		return nil, 0, apperr.Internal(err)
	}
	views := make([]UserView, 0, len(users))
	for i := range users {
		views = append(views, users[i].View())
	}
	return views, len(views), nil
}

// RoleOptions 返回角色、权限点清单。
func (s *Service) RoleOptions() (map[string]any, error) {
	roles := make([]RoleOption, 0, len(RoleLabels))
	roleKeys := make([]string, 0, len(RoleLabels))
	for k := range RoleLabels {
		roleKeys = append(roleKeys, k)
	}
	sort.Strings(roleKeys)
	for _, k := range roleKeys {
		perms := PermissionsFor(k)
		strs := make([]string, 0, len(perms))
		for _, p := range perms {
			strs = append(strs, string(p))
		}
		roles = append(roles, RoleOption{Key: k, Label: RoleLabels[k], Permissions: strs})
	}
	perms := make([]PermissionOption, 0, len(AllPermissions))
	for _, p := range AllPermissions {
		perms = append(perms, PermissionOption{Key: string(p), Label: PermissionLabels[p]})
	}
	sort.Slice(perms, func(i, j int) bool { return perms[i].Key < perms[j].Key })
	return map[string]any{"roles": roles, "permissions": perms}, nil
}

// CreateUser 创建用户。
func (s *Service) CreateUser(ctx context.Context, in CreateUserInput) (*UserView, error) {
	username := strings.TrimSpace(in.Username)
	email := strings.ToLower(strings.TrimSpace(in.Email))
	if username == "" || email == "" || in.Password == "" {
		return nil, apperr.BadRequest("用户名、邮箱、密码必填")
	}
	if len(in.Password) < 6 {
		return nil, apperr.BadRequest("密码至少 6 位")
	}
	role := in.Role
	if role == "" {
		role = "viewer"
	}
	if !ValidRole(role) {
		return nil, apperr.BadRequest("角色不合法")
	}
	hash, err := HashPassword(in.Password)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	now := s.nowString()
	display := strings.TrimSpace(in.DisplayName)
	if display == "" {
		display = username
	}
	id, err := s.repo.CreateUser(ctx, User{
		Username:     username,
		Email:        email,
		PasswordHash: hash,
		Role:         role,
		Status:       "active",
		DisplayName:  display,
		CreatedAt:    now,
		UpdatedAt:    now,
	})
	if err != nil {
		if errors.Is(err, ErrDuplicateUser) {
			return nil, apperr.Conflict("用户名或邮箱已存在")
		}
		return nil, apperr.Internal(err)
	}
	u, err := s.repo.GetUser(ctx, id)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	v := u.View()
	return &v, nil
}

// UpdateUser 修改用户字段，并保护内置管理员与最后一个启用超级管理员。
func (s *Service) UpdateUser(ctx context.Context, id int64, in UpdateUserInput) (*UserView, error) {
	s.adminMu.Lock()
	defer s.adminMu.Unlock()
	u, err := s.repo.GetUser(ctx, id)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return nil, apperr.NotFound("用户不存在")
		}
		return nil, apperr.Internal(err)
	}

	var ch UserChanges
	if in.DisplayName != nil {
		v := strings.TrimSpace(*in.DisplayName)
		ch.DisplayName = &v
	}
	if in.Email != nil {
		v := strings.ToLower(strings.TrimSpace(*in.Email))
		if v == "" {
			return nil, apperr.BadRequest("邮箱不能为空")
		}
		ch.Email = &v
	}
	if in.Role != nil {
		role := *in.Role
		if !ValidRole(role) {
			return nil, apperr.BadRequest("角色不合法")
		}
		if u.IsBuiltin && role != "super_admin" {
			return nil, apperr.BadRequest("内置超级管理员不可降权")
		}
		if u.Role == "super_admin" && role != "super_admin" {
			n, err := s.repo.CountActiveSuperAdmins(ctx)
			if err != nil {
				return nil, apperr.Internal(err)
			}
			if n <= 1 {
				return nil, apperr.BadRequest("至少保留一名启用状态超级管理员")
			}
		}
		ch.Role = &role
	}
	if in.Status != nil {
		status := *in.Status
		if status != "active" && status != "disabled" {
			return nil, apperr.BadRequest("状态不合法")
		}
		if u.IsBuiltin && status == "disabled" {
			return nil, apperr.BadRequest("内置超级管理员不可停用")
		}
		if u.Role == "super_admin" && status == "disabled" {
			n, err := s.repo.CountActiveSuperAdmins(ctx)
			if err != nil {
				return nil, apperr.Internal(err)
			}
			if n <= 1 {
				return nil, apperr.BadRequest("至少保留一名启用状态超级管理员")
			}
		}
		ch.Status = &status
	}

	if err := s.repo.UpdateUser(ctx, id, ch, s.nowString()); err != nil {
		if errors.Is(err, ErrDuplicateUser) {
			return nil, apperr.Conflict("邮箱已被其他用户占用")
		}
		return nil, apperr.Internal(err)
	}
	s.invalidatePrincipals()
	updated, err := s.repo.GetUser(ctx, id)
	if err != nil {
		return nil, apperr.Internal(err)
	}
	v := updated.View()
	return &v, nil
}

// DeleteUser 删除用户及其会话。
func (s *Service) DeleteUser(ctx context.Context, id int64, actor *Principal) error {
	s.adminMu.Lock()
	defer s.adminMu.Unlock()
	u, err := s.repo.GetUser(ctx, id)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return apperr.NotFound("用户不存在")
		}
		return apperr.Internal(err)
	}
	if actor != nil && actor.ID != 0 && actor.ID == id {
		return apperr.BadRequest("不能删除当前登录的自己")
	}
	if u.IsBuiltin {
		return apperr.BadRequest("内置超级管理员不可删除")
	}
	if u.Role == "super_admin" {
		n, err := s.repo.CountActiveSuperAdmins(ctx)
		if err != nil {
			return apperr.Internal(err)
		}
		if n <= 1 {
			return apperr.BadRequest("至少保留一名启用状态超级管理员")
		}
	}
	if err := s.repo.DeleteUserSessions(ctx, id); err != nil {
		return apperr.Internal(err)
	}
	if err := s.repo.DeleteUser(ctx, id); err != nil {
		return apperr.Internal(err)
	}
	s.invalidatePrincipals()
	return nil
}

// ResetPassword 重置密码并吊销该用户全部会话。
func (s *Service) ResetPassword(ctx context.Context, id int64, password string) error {
	if _, err := s.repo.GetUser(ctx, id); err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return apperr.NotFound("用户不存在")
		}
		return apperr.Internal(err)
	}
	if len(password) < 6 {
		return apperr.BadRequest("密码至少 6 位")
	}
	hash, err := HashPassword(password)
	if err != nil {
		return apperr.Internal(err)
	}
	if err := s.repo.SetPassword(ctx, id, hash, s.nowString()); err != nil {
		return apperr.Internal(err)
	}
	if err := s.repo.DeleteUserSessions(ctx, id); err != nil {
		return apperr.Internal(err)
	}
	s.invalidatePrincipals()
	return nil
}

func principalOf(u *User, legacy bool) *Principal {
	if u == nil || u.Status != "active" {
		return nil
	}
	role := u.Role
	if !ValidRole(role) {
		role = "viewer"
	}
	display := u.DisplayName
	if display == "" {
		display = u.Username
	}
	return &Principal{
		ID:          u.ID,
		Username:    u.Username,
		Email:       u.Email,
		Role:        role,
		DisplayName: display,
		Permissions: RolePermissions[role],
		IsLegacy:    legacy,
	}
}

func (s *Service) nowString() string {
	return s.now().In(cnZone).Format(timeLayout)
}

const timeLayout = "2006-01-02 15:04:05"

// LegacyToken 返回旧版稳定令牌，兼容升级前保存在前端的 token。
func LegacyToken(email, password string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("ffs::admin::%s::%s", email, password)))
	return hex.EncodeToString(sum[:])
}

// HashPassword 生成与原 Python 实现相同格式的密码哈希。
func HashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("生成盐: %w", err)
	}
	dk, err := pbkdf2.Key(sha256.New, password, salt, pbkdf2Iterations, sha256.Size)
	if err != nil {
		return "", fmt.Errorf("派生密码哈希: %w", err)
	}
	return fmt.Sprintf("pbkdf2_sha256$%d$%s$%s", pbkdf2Iterations, hex.EncodeToString(salt), hex.EncodeToString(dk)), nil
}

// VerifyPassword 校验密码是否与存储的哈希匹配。
func VerifyPassword(password, stored string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2_sha256" {
		return false
	}
	iter, err := strconv.Atoi(parts[1])
	if err != nil || iter <= 0 {
		return false
	}
	salt, err := hex.DecodeString(parts[2])
	if err != nil {
		return false
	}
	want, err := hex.DecodeString(parts[3])
	if err != nil || len(want) == 0 {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, password, salt, iter, len(want))
	if err != nil {
		return false
	}
	return hmac.Equal(got, want)
}

func newToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand 失败属于不可恢复的系统级错误。
		panic("auth: 生成会话 token: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
