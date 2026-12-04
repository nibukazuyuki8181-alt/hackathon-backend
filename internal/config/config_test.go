package config

import "testing"

func TestLoad_Defaults(t *testing.T) {
	t.Setenv("PORT", "")
	t.Setenv("APP_ENV", "")
	c := Load()
	if c.Port != "8080" {
		t.Errorf("Port = %q, want 8080", c.Port)
	}
	if c.Env != "local" {
		t.Errorf("Env = %q, want local", c.Env)
	}
	if len(c.AllowedOrigins) != 1 || c.AllowedOrigins[0] != "http://localhost:5173" {
		t.Errorf("AllowedOrigins = %v", c.AllowedOrigins)
	}
}

func TestLoad_FromEnv(t *testing.T) {
	t.Setenv("PORT", "9090")
	t.Setenv("APP_ENV", "production")
	c := Load()
	if c.Port != "9090" || c.Env != "production" {
		t.Errorf("got %+v", c)
	}
}

func TestLoad_AllowedOrigins(t *testing.T) {
	t.Setenv("ALLOWED_ORIGINS", " https://a.example/ ,http://localhost:5173,,")
	c := Load()
	if len(c.AllowedOrigins) != 2 || c.AllowedOrigins[0] != "https://a.example" || c.AllowedOrigins[1] != "http://localhost:5173" {
		t.Errorf("AllowedOrigins = %v", c.AllowedOrigins)
	}
}

// /internal/* は、設定が抜けたら「開く」のではなく「閉じる」。Cloud Run の上で検証の値が空なら起動しない。
func TestValidate_InternalEndpointsFailClosed(t *testing.T) {
	cases := []struct {
		name               string
		c                  Config
		startable, allowed bool
	}{
		{"ローカル開発は検証なしで通す", Config{Env: "local"}, true, true},
		{"Cloud Run で値が空なら起動しない（APP_ENV が抜けて local になっていても）", Config{Env: "local", OnCloudRun: true}, false, false},
		{"Cloud Run で audience だけでは起動しない", Config{Env: "production", OnCloudRun: true, TickAudience: "https://x"}, false, false},
		{"Cloud Run で両方あれば起動する。検証なしでは通さない", Config{Env: "production", OnCloudRun: true, TickAudience: "https://x", TickServiceAcct: "s@x"}, true, false},
		{"Cloud Run の外の production も、検証なしでは通さない", Config{Env: "production"}, true, false},
	}
	for _, c := range cases {
		if got := c.c.Validate() == nil; got != c.startable {
			t.Errorf("%s: startable = %v", c.name, got)
		}
		if got := c.c.AllowUnverifiedInternal(); got != c.allowed {
			t.Errorf("%s: allow unverified = %v", c.name, got)
		}
	}
}

func TestLoad_OnCloudRun(t *testing.T) {
	t.Setenv("K_SERVICE", "hackathon-backend")
	if !Load().OnCloudRun {
		t.Error("K_SERVICE should mark Cloud Run")
	}
}
