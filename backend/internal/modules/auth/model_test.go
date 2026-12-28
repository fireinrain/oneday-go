package auth

import "testing"

func TestAdminAndSuperAdminPermissionDifferenceIsOnlyUserManage(t *testing.T) {
	super := PermissionsFor("super_admin")
	admin := PermissionsFor("admin")
	if len(super) != len(AllPermissions) {
		t.Fatalf("super_admin 应拥有全部权限: %v", super)
	}
	wantAdmin := AllPermissionsExcept(PermUserManage)
	if len(admin) != len(wantAdmin) {
		t.Fatalf("admin 权限 = %v, want %v", admin, wantAdmin)
	}
	adminSet := permissionSet(admin...)
	if adminSet[PermUserManage] {
		t.Fatal("admin 不应拥有 user:manage（用户管理）")
	}
	for _, p := range wantAdmin {
		if !adminSet[p] {
			t.Fatalf("admin 缺少权限 %s", p)
		}
	}
	if !permissionSet(super...)[PermUserManage] {
		t.Fatal("super_admin 必须拥有 user:manage（用户管理）")
	}
}
