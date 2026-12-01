package platform

import (
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// Opt-in console acceptance with a temporary registry and no plugins/executors.
func TestBuiltinAdminBrowserFixture(t *testing.T) {
	if os.Getenv("BUILTIN_ADMIN_BROWSER_FIXTURE") != "1" {
		t.Skip("opt-in isolated browser fixture")
	}
	r, err := OpenRegistry(filepath.Join(t.TempDir(), "registry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.EnsureBootstrapAdmin("fixture-admin-password"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.SaveUser(User{Username: "operator", DisplayName: "其他管理员", Role: RoleAdmin, Enabled: true}, "fixture-operator-password"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.SaveUser(User{Username: "member", DisplayName: "普通成员", Role: RoleMember, Enabled: true}, "fixture-member-password"); err != nil {
		t.Fatal(err)
	}
	h := NewGateway("enabled").Routes(r, NewBus())
	root, err := filepath.Abs("../../web/dist")
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	var once sync.Once
	mux := http.NewServeMux()
	mux.HandleFunc("GET /__fixture/stop", func(w http.ResponseWriter, req *http.Request) {
		once.Do(func() { close(stop) })
		writeJSON(w, map[string]bool{"stopped": true})
	})
	mux.HandleFunc("GET /login", func(w http.ResponseWriter, req *http.Request) {
		http.ServeFile(w, req, filepath.Join(root, "shell.html"))
	})
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, req *http.Request) {
		http.ServeFile(w, req, filepath.Join(root, "shell.html"))
	})
	mux.Handle("GET /assets/", http.FileServer(http.Dir(root)))
	mux.Handle("/", h)
	listener, err := net.Listen("tcp", "127.0.0.1:19852")
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	defer server.Close()
	finished := make(chan error, 1)
	go func() { finished <- server.Serve(listener) }()
	t.Log("built-in admin fixture http://127.0.0.1:19852/login")
	select {
	case <-stop:
	case err := <-finished:
		t.Fatal(err)
	case <-time.After(15 * time.Minute):
		t.Fatal("browser fixture expired without explicit stop")
	}
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-finished; err != http.ErrServerClosed {
		t.Fatal(err)
	}
}
