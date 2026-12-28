package auth

// LoginRequest 是登录请求。username 与 email 二选一，原项目两者都接受。
type LoginRequest struct {
	Email    string `json:"email"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// Account 返回优先使用的账号字段。
func (r LoginRequest) Account() string {
	if r.Username != "" {
		return r.Username
	}
	return r.Email
}

// PrincipalPayload 是登录成功与 /me 的身份信息，字段与原前端一致。
type PrincipalPayload struct {
	Role         string   `json:"role"`
	Email        *string  `json:"email"`
	Username     *string  `json:"username"`
	DisplayName  *string  `json:"display_name"`
	Permissions  []string `json:"permissions"`
	IsSuperAdmin bool     `json:"is_super_admin"`
}

// LoginResponse 在身份信息之外附带会话 token（供服务层与 HTTP 设置 Cookie；
// HTTP 响应会清空该字段并设置 HttpOnly Cookie，不再把 token 暴露给前端 JS）。
type LoginResponse struct {
	PrincipalPayload
	Token string `json:"token,omitempty"`
}

// GuestPayload 是未登录时 /me 的返回。
func GuestPayload() PrincipalPayload {
	return PrincipalPayload{
		Role:         "guest",
		Permissions:  []string{},
		IsSuperAdmin: false,
	}
}

// Payload 把主体转换为对外结构。
func (p *Principal) Payload() PrincipalPayload {
	if p == nil {
		return GuestPayload()
	}
	email, username, display := p.Email, p.Username, p.DisplayName
	perms := make([]string, 0, len(p.Permissions))
	for _, perm := range PermissionsFor(p.Role) {
		perms = append(perms, string(perm))
	}
	return PrincipalPayload{
		Role:         p.Role,
		Email:        &email,
		Username:     &username,
		DisplayName:  &display,
		Permissions:  perms,
		IsSuperAdmin: p.Role == "super_admin",
	}
}

// UserView 是可下发给前端的用户信息（永不含 password_hash）。
type UserView struct {
	ID          int64   `json:"id"`
	Username    string  `json:"username"`
	Email       string  `json:"email"`
	DisplayName string  `json:"display_name"`
	Role        string  `json:"role"`
	RoleLabel   string  `json:"role_label"`
	Status      string  `json:"status"`
	IsBuiltin   bool    `json:"is_builtin"`
	LastLoginAt *string `json:"last_login_at"`
	CreatedAt   *string `json:"created_at"`
}

// View 转换用户实体。
func (u *User) View() UserView {
	role := u.Role
	if role == "" {
		role = "viewer"
	}
	status := u.Status
	if status == "" {
		status = "active"
	}
	v := UserView{
		ID:          u.ID,
		Username:    u.Username,
		Email:       u.Email,
		DisplayName: u.DisplayName,
		Role:        role,
		RoleLabel:   roleLabel(role),
		Status:      status,
		IsBuiltin:   u.IsBuiltin,
	}
	if u.LastLoginAt != "" {
		v.LastLoginAt = &u.LastLoginAt
	}
	if u.CreatedAt != "" {
		v.CreatedAt = &u.CreatedAt
	}
	return v
}

func roleLabel(role string) string {
	if label, ok := RoleLabels[role]; ok {
		return label
	}
	return role
}

// CreateUserInput 是创建用户请求。
type CreateUserInput struct {
	Username    string `json:"username"`
	Email       string `json:"email"`
	Password    string `json:"password"`
	Role        string `json:"role"`
	DisplayName string `json:"display_name"`
}

// UpdateUserInput 是可编辑字段；nil 表示不修改。
type UpdateUserInput struct {
	Email       *string `json:"email"`
	Role        *string `json:"role"`
	Status      *string `json:"status"`
	DisplayName *string `json:"display_name"`
}

// PasswordInput 是重置密码请求。
type PasswordInput struct {
	Password string `json:"password"`
}

// RoleOption 与 PermissionOption 用于前端下拉和权限说明。
type RoleOption struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Permissions []string `json:"permissions"`
}

// PermissionOption 是权限点说明。
type PermissionOption struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}
