package platform

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"
)

func TestBuiltinAdminOnlyPasswordCanChange(t *testing.T) {
	r, err := OpenRegistry(filepath.Join(t.TempDir(), "registry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.EnsureBootstrapAdmin("initial-password"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.SaveUser(User{Username: "operator", Role: RoleAdmin, Enabled: true}, "operator-password"); err != nil {
		t.Fatal(err)
	}
	admin, err := r.Authenticate("admin", "initial-password")
	if err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*User){
		func(u *User) { u.Role = RoleMember },
		func(u *User) { u.Enabled = false },
		func(u *User) { u.DisplayName = "renamed" },
		func(u *User) { u.Duties = []string{"backend"} },
		func(u *User) { u.Username = "ADMIN" },
	} {
		changed := *admin
		mutate(&changed)
		if _, err := r.SaveUser(changed, "unwanted-password"); err == nil {
			t.Fatal("accepted protected admin mutation")
		}
		if _, err := r.Authenticate("admin", "initial-password"); err != nil {
			t.Fatal("failed mutation changed password", err)
		}
	}
	for _, actor := range []string{"admin", "operator", "local", ""} {
		if err := r.DeleteUser("admin", actor); err == nil {
			t.Fatal("deleted builtin admin", actor)
		}
	}
	if _, err := r.SaveUser(*admin, "replacement-password"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Authenticate("admin", "initial-password"); err == nil {
		t.Fatal("old password still accepted")
	}
	updated, err := r.Authenticate("admin", "replacement-password")
	if err != nil || updated.Role != RoleAdmin || !updated.Enabled || updated.DisplayName != admin.DisplayName {
		t.Fatal(updated, err)
	}
	if err := r.DeleteUser("operator", "admin"); err != nil {
		t.Fatal("ordinary administrator deletion changed", err)
	}
}

func TestBuiltinAdminBootstrapRepairsLegacyWithoutPasswordReset(t *testing.T) {
	r, err := OpenRegistry(filepath.Join(t.TempDir(), "registry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if _, err := r.SaveUser(User{Username: "operator", Role: RoleAdmin, Enabled: true}, "operator-password"); err != nil {
		t.Fatal(err)
	}
	// Previously deleted admin must be recreated even with another admin present.
	if err := r.EnsureBootstrapAdmin("initial-password"); err != nil {
		t.Fatal(err)
	}
	admin, err := r.Authenticate("admin", "initial-password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.SaveUser(*admin, "changed-password"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.db.Exec(`UPDATE platform_users SET role='member',enabled=0,display_name='历史姓名' WHERE username='admin'`); err != nil {
		t.Fatal(err)
	}
	if err := r.EnsureBootstrapAdmin("different-bootstrap-password"); err != nil {
		t.Fatal(err)
	}
	admin, err = r.Authenticate("admin", "changed-password")
	if err != nil || admin.Role != RoleAdmin || !admin.Enabled || admin.DisplayName != "历史姓名" {
		t.Fatal(admin, err)
	}
	if _, err := r.Authenticate("admin", "different-bootstrap-password"); err == nil {
		t.Fatal("bootstrap reset existing password")
	}
	// Historical source association must not rename built-in admin during sync.
	d := directoryFixture()
	if _, err := r.db.Exec(`INSERT INTO platform_user_identities(source,external_id,username) VALUES(?,?,'admin')`, d.Source, "2"); err != nil {
		t.Fatal(err)
	}
	before, _ := r.Snapshot()
	result, err := r.SyncDirectory(d, []string{"2"}, true)
	if err != nil || result.Users[1].Action != "skip" {
		t.Fatal(result, err)
	}
	after, _ := r.Snapshot()
	if !reflect.DeepEqual(before, after) {
		t.Fatal("source sync changed built-in account")
	}
}

func TestBuiltinAdminHTTPRejectsOtherAdminsAndCreateUpsert(t *testing.T) {
	r, err := OpenRegistry(filepath.Join(t.TempDir(), "registry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.EnsureBootstrapAdmin("initial-password"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.SaveUser(User{Username: "operator", Role: RoleAdmin, Enabled: true}, "operator-password"); err != nil {
		t.Fatal(err)
	}
	h := NewGateway("enabled").Routes(r, NewBus())
	admin, _ := r.Authenticate("admin", "initial-password")
	operator, _ := r.Authenticate("operator", "operator-password")
	adminCookie := &http.Cookie{Name: "lp_session", Value: sessionToken(*admin)}
	operatorCookie := &http.Cookie{Name: "lp_session", Value: sessionToken(*operator)}
	t.Cleanup(func() { revokeUserSessions("admin"); revokeUserSessions("operator") })
	body := map[string]any{"username": "admin", "display_name": admin.DisplayName, "role": RoleAdmin, "enabled": true, "duties": []string{}, "password": "replacement-password"}
	call := func(method, path string, cookie *http.Cookie, payload any) int {
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.AddCookie(cookie)
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		return out.Code
	}
	for _, cookie := range []*http.Cookie{adminCookie, operatorCookie} {
		if status := call("POST", "/api/users", cookie, body); status != 403 {
			t.Fatalf("create upsert status=%d", status)
		}
		if status := call("DELETE", "/api/users/admin", cookie, nil); status != 409 {
			t.Fatalf("delete status=%d", status)
		}
	}
	if status := call("PUT", "/api/users/admin", operatorCookie, body); status != 403 {
		t.Fatalf("other admin reset status=%d", status)
	}
	if status := call("PUT", "/api/users/%20admin%20", operatorCookie, body); status != 403 {
		t.Fatalf("whitespace alias reset status=%d", status)
	}
	body["display_name"] = "forged"
	if status := call("PUT", "/api/users/admin", adminCookie, body); status != 400 {
		t.Fatalf("profile change status=%d", status)
	}
	if _, err := r.Authenticate("admin", "initial-password"); err != nil {
		t.Fatal("rejected requests changed password", err)
	}
	body["display_name"] = admin.DisplayName
	if status := call("PUT", "/api/users/admin", adminCookie, body); status != 200 {
		t.Fatalf("self reset status=%d", status)
	}
	if _, err := r.Authenticate("admin", "replacement-password"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Authenticate("admin", "initial-password"); err == nil {
		t.Fatal("old password accepted")
	}
}
