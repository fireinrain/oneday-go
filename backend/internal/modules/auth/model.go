// Package auth 实现用户、角色、权限与登录会话。
//
// 行为与迁移前的 Python 实现保持一致：
//   - 密码哈希格式 pbkdf2_sha256$iterations$salt_hex$hash_hex；
//   - 会话表只存 token 的 sha256，7 天过期；
//   - 角色 super_admin / admin / viewer，权限由代码映射；
//   - 旧版稳定令牌（sha256("ffs::admin::<email>::<password>")）仍识别为
//     虚拟 super_admin，保证前端已存 token 平滑过渡。
package auth

import "sort"

// Permission 是权限点。
type Permission string

const (
	PermUserManage  Permission = "user:manage"
	PermDataRead    Permission = "data:read"
	PermDataWrite   Permission = "data:write"
	PermPickRun     Permission = "pick:run"
	PermGamePlay    Permission = "game:play"
	PermPortfolio   Permission = "portfolio:write"
	PermWatchlist   Permission = "watchlist:write"
	PermDiary       Permission = "diary:write"
	PermReportsRead Permission = "reports:read"
)

// AllPermissions 是全部权限点（顺序与前端展示无关，输出时排序）。
var AllPermissions = []Permission{
	PermUserManage, PermDataRead, PermDataWrite, PermPickRun, PermGamePlay,
	PermPortfolio, PermWatchlist, PermDiary, PermReportsRead,
}

// PermissionLabels 是权限点的中文说明。
var PermissionLabels = map[Permission]string{
	PermUserManage:  "用户管理",
	PermDataRead:    "查看数据状态",
	PermDataWrite:   "抓取/回补/补跑",
	PermPickRun:     "策略选股与回测",
	PermGamePlay:    "模拟游戏",
	PermPortfolio:   "组合模拟",
	PermWatchlist:   "自选与曾涨停观察",
	PermDiary:       "复盘日记",
	PermReportsRead: "每日报告",
}

// RoleLabels 是角色说明。
var RoleLabels = map[string]string{
	"super_admin": "超级管理员",
	"admin":       "管理员",
	"viewer":      "只读观察员",
}

// RolePermissions 是角色到权限点的映射。
var RolePermissions = map[string]map[Permission]bool{
	"super_admin": permissionSet(AllPermissions...),
	"admin":       permissionSet(AllPermissionsExcept(PermUserManage)...),
	"viewer":      permissionSet(PermDataRead, PermReportsRead),
}

// AllPermissionsExcept 返回除指定权限外的所有权限。
func AllPermissionsExcept(excluded ...Permission) []Permission {
	skip := make(map[Permission]bool, len(excluded))
	for _, p := range excluded {
		skip[p] = true
	}
	out := make([]Permission, 0, len(AllPermissions))
	for _, p := range AllPermissions {
		if !skip[p] {
			out = append(out, p)
		}
	}
	return out
}

// PermissionsFor 返回角色的权限列表（已排序）。
func PermissionsFor(role string) []Permission {
	set, ok := RolePermissions[role]
	if !ok {
		set = RolePermissions["viewer"]
	}
	out := make([]Permission, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// ValidRole 判断角色是否合法。
func ValidRole(role string) bool {
	_, ok := RolePermissions[role]
	return ok
}

// Principal 是当前请求的身份主体。
type Principal struct {
	ID          int64
	Username    string
	Email       string
	Role        string
	DisplayName string
	Permissions map[Permission]bool
	IsLegacy    bool
}

// Has 判断是否具备权限点。
func (p *Principal) Has(perm Permission) bool {
	return p != nil && p.Permissions[perm]
}

// IsSuperAdmin 判断是否超级管理员。
func (p *Principal) IsSuperAdmin() bool {
	return p != nil && p.Role == "super_admin"
}

// User 是用户实体（对应 users 表）。
type User struct {
	ID           int64
	Username     string
	Email        string
	PasswordHash string
	Role         string
	Status       string
	DisplayName  string
	IsBuiltin    bool
	LastLoginAt  string
	CreatedAt    string
	UpdatedAt    string
}

// Session 是登录会话（对应 auth_session 表）。
type Session struct {
	TokenHash string
	UserID    int64
	ExpiresAt string
	CreatedAt string
}

func permissionSet(perms ...Permission) map[Permission]bool {
	m := make(map[Permission]bool, len(perms))
	for _, p := range perms {
		m[p] = true
	}
	return m
}
