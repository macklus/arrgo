package auth

import "testing"

func TestPassword(t *testing.T) {
	h, err := HashPassword("s3cret")
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := CheckPassword("s3cret", h); !ok {
		t.Fatal("should match")
	}
	if ok, _ := CheckPassword("other", h); ok {
		t.Fatal("should not match")
	}
}

func TestRoles(t *testing.T) {
	if !RoleAdmin.Can(RoleUser) || RoleViewer.Can(RoleUser) || !RoleUser.Can(RoleUser) || Role("x").Can(RoleViewer) || !RoleViewer.Valid() {
		t.Fatal("role hierarchy is wrong")
	}
}

func TestAPIToken(t *testing.T) {
	tok, h, err := NewAPIToken()
	if err != nil || HashToken(tok) != h {
		t.Fatal("token hash is wrong")
	}
}
