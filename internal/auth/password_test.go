package auth

import "testing"

func TestPassword(t *testing.T) {
	h, err := HashPassword("s3creto")
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := CheckPassword("s3creto", h); !ok {
		t.Fatal("debería coincidir")
	}
	if ok, _ := CheckPassword("otra", h); ok {
		t.Fatal("no debería coincidir")
	}
}

func TestRoles(t *testing.T) {
	if !RoleAdmin.Can(RoleUser) || RoleViewer.Can(RoleUser) || !RoleUser.Can(RoleUser) {
		t.Fatal("jerarquía de roles mal")
	}
}

func TestAPIToken(t *testing.T) {
	tok, h, err := NewAPIToken()
	if err != nil || HashToken(tok) != h {
		t.Fatal("hash de token mal")
	}
}
