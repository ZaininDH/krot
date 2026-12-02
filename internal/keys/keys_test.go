package keys

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestSignVerifyChain(t *testing.T) {
	root, err := Gen("root")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Gen("config")
	if err != nil {
		t.Fatal(err)
	}
	ring := NewKeyring()
	// root key self-authorized: the public key is baked into the agent
	ring.Keys[RoleRoot] = root.Public
	ring.AuthVer[RoleRoot] = 1

	body := []byte(`{"config_version":15,"fleet_id":"krot-office"}`)
	sig := Sign(cfg.Priv, body)
	if ring.VerifyChain(RoleConfig, body, sig) {
		t.Fatal("config key accepted before root authorized it")
	}
	authSig := Sign(root.Priv, CanonicalAuth(RoleConfig, cfg.Public, 1))
	if err := ring.Authorize(RoleConfig, cfg.Public, 1, authSig, root.Priv); err != nil {
		t.Fatalf("authorize: %v", err)
	}
	if !ring.VerifyChain(RoleConfig, body, sig) {
		t.Fatal("authorized config key rejected")
	}
	// чужой ключ той же роли не проходит
	other, _ := Gen("config")
	if ring.VerifyChain(RoleConfig, body, Sign(other.Priv, body)) {
		t.Fatal("unauthorized key verified")
	}
	// тело изменено — подпись не проходит
	if ring.VerifyChain(RoleConfig, append(body, ' '), sig) {
		t.Fatal("tampered body verified")
	}
}

func TestRotationRequiresRoot(t *testing.T) {
	root, _ := Gen("root")
	cfg, _ := Gen("config")
	notRoot, _ := Gen("release")
	ring := NewKeyring()
	ring.Keys[RoleRoot] = root.Public
	ring.AuthVer[RoleRoot] = 1

	authSig := Sign(notRoot.Priv, CanonicalAuth(RoleConfig, cfg.Public, 1))
	if err := ring.Authorize(RoleConfig, cfg.Public, 1, authSig, root.Priv); !errors.Is(err, ErrNotAuthorized) {
		t.Fatalf("key signed by a release key: %v", err)
	}
	// версия 2 authorised by root: rotation
	newCfg, _ := Gen("config")
	sig := Sign(root.Priv, CanonicalAuth(RoleConfig, newCfg.Public, 2))
	if err := ring.Authorize(RoleConfig, newCfg.Public, 2, sig, root.Priv); err != nil {
		t.Fatalf("rotation: %v", err)
	}
	if ring.AuthVer[RoleConfig] != 2 {
		t.Fatalf("auth version %d", ring.AuthVer[RoleConfig])
	}
	// откат версии отвергается
	oldSig := Sign(root.Priv, CanonicalAuth(RoleConfig, cfg.Public, 1))
	if err := ring.Authorize(RoleConfig, cfg.Public, 1, oldSig, root.Priv); !errors.Is(err, ErrVersionRegress) {
		t.Fatalf("version regress accepted: %v", err)
	}
}

func TestKeyFileModes(t *testing.T) {
	dir := t.TempDir()
	kp, _ := Gen("root")
	path := filepath.Join(dir, "root.key")
	if err := SavePrivate(path, kp.Priv); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadPrivate(path)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.Equal(kp.Priv) {
		t.Fatal("key round trip changed")
	}
	if len(loaded) != 64 {
		t.Fatalf("key length %d", len(loaded))
	}
	if _, err := LoadPrivate(filepath.Join(dir, "missing.key")); err == nil {
		t.Fatal("missing key loaded")
	}
}

func TestVersions(t *testing.T) {
	v, err := ConfigVersion([]byte(`{"config_version":15}`))
	if err != nil || v != 15 {
		t.Fatalf("config_version %d %v", v, err)
	}
	if _, err := ConfigVersion([]byte(`{}`)); err == nil {
		t.Fatal("config_version missing accepted")
	}
	if CompareVersions("1.10.0", "1.9.0") != 1 {
		t.Fatal("1.10.0 must be greater than 1.9.0")
	}
	if CompareVersions("2.0.0", "2.0.0") != 0 {
		t.Fatal("equal versions compared as different")
	}
	if AcceptRelease("1.9.0", "1.10.0") != true {
		t.Fatal("higher release rejected")
	}
	if AcceptRelease("1.10.0", "1.9.0") {
		t.Fatal("lower release accepted")
	}
	if AcceptRelease("1.10.0", "1.10.0") {
		t.Fatal("same version accepted as new")
	}
}

func TestRolesValidated(t *testing.T) {
	if _, err := Gen("admin"); err == nil {
		t.Fatal("unknown role generated")
	}
	if ValidRole("config") != true {
		t.Fatal("config role rejected")
	}
}
