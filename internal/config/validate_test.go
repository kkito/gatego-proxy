package config

import "testing"

func validRoute(id, domain string) *Route {
	return &Route{ID: id, Domain: domain, Target: "127.0.0.1:3000", Scheme: "http", Enabled: true}
}

func TestValidateDuplicateDomainAfterNormalization(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Routes = []*Route{validRoute("r_1", "A.local:80"), validRoute("r_2", "a.local")}
	if err := Validate(cfg); err == nil {
		t.Fatal("Validate accepted duplicate domains after normalization")
	}
}

func TestValidateInvalidScheme(t *testing.T) {
	cfg := DefaultConfig()
	route := validRoute("r_1", "demo.local")
	route.Scheme = "ftp"
	cfg.Routes = []*Route{route}
	if err := Validate(cfg); err == nil {
		t.Fatal("Validate accepted scheme ftp")
	}
}

func TestValidateEmptyTarget(t *testing.T) {
	cfg := DefaultConfig()
	route := validRoute("r_1", "demo.local")
	route.Target = ""
	cfg.Routes = []*Route{route}
	if err := Validate(cfg); err == nil {
		t.Fatal("Validate accepted empty target")
	}
}

func TestValidateTargetWithoutPort(t *testing.T) {
	cfg := DefaultConfig()
	route := validRoute("r_1", "demo.local")
	route.Target = "127.0.0.1"
	cfg.Routes = []*Route{route}
	if err := Validate(cfg); err == nil {
		t.Fatal("Validate accepted target without port")
	}
}

func TestValidateValidConfig(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Routes = []*Route{
		validRoute("r_1", "demo.local"),
		validRoute("r_2", "api.example.com:8080"),
	}
	cfg.Routes[1].Scheme = "https"
	if err := Validate(cfg); err != nil {
		t.Fatalf("Validate(valid config) error: %v", err)
	}
}

func TestValidateDuplicateID(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Routes = []*Route{validRoute("r_1", "demo.local"), validRoute("r_1", "other.local")}
	if err := Validate(cfg); err == nil {
		t.Fatal("Validate accepted duplicate IDs")
	}
}
