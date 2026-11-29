package router

import (
	"sync"
	"testing"

	"github.com/kkito/gatego-proxy/internal/config"
)

func route(id, domain string, enabled bool) *config.Route {
	return &config.Route{ID: id, Domain: domain, Enabled: enabled}
}

func TestRouterLookupNormalizedHost(t *testing.T) {
	r := New()
	want := route("a", "a.test", true)
	r.Replace([]*config.Route{want})

	got, ok := r.Lookup("A.Test:8080")
	if !ok {
		t.Fatal("lookup A.Test:8080 missed enabled a.test route")
	}
	if got != want {
		t.Fatalf("lookup returned %#v, want route %q pointer", got, want.ID)
	}
}

func TestRouterLookupDisabledMiss(t *testing.T) {
	r := New()
	r.Replace([]*config.Route{route("disabled", "disabled.test", false)})

	if got, ok := r.Lookup("disabled.test"); ok || got != nil {
		t.Fatalf("disabled route matched: got=%#v ok=%v", got, ok)
	}
}

func TestRouterReplaceRemovesOldRoute(t *testing.T) {
	r := New()
	r.Replace([]*config.Route{route("old", "old.test", true)})
	if _, ok := r.Lookup("old.test"); !ok {
		t.Fatal("old route did not match before replace")
	}

	newRoute := route("new", "new.test", true)
	r.Replace([]*config.Route{newRoute})
	if got, ok := r.Lookup("old.test"); ok || got != nil {
		t.Fatalf("old route still matches after replace: got=%#v ok=%v", got, ok)
	}
	if got, ok := r.Lookup("new.test"); !ok || got != newRoute {
		t.Fatalf("new route did not match after replace: got=%#v ok=%v", got, ok)
	}
}

func TestRouterReplaceIndexesOnlyEnabledRoutes(t *testing.T) {
	r := New()
	enabled := route("enabled", "enabled.test", true)
	disabled := route("disabled", "disabled.test", false)
	r.Replace([]*config.Route{nil, disabled, enabled})

	if got, ok := r.Lookup("enabled.test"); !ok || got != enabled {
		t.Fatalf("enabled route not indexed: got=%#v ok=%v", got, ok)
	}
	if got, ok := r.Lookup("disabled.test"); ok || got != nil {
		t.Fatalf("disabled route indexed: got=%#v ok=%v", got, ok)
	}
}

func TestRouterLookupEmptyHostMiss(t *testing.T) {
	r := New()
	r.Replace([]*config.Route{
		route("a", "a.test", true),
		route("empty", "", true),
	})

	for _, host := range []string{"", "   ", ":8080"} {
		if got, ok := r.Lookup(host); ok || got != nil {
			t.Fatalf("empty host %q matched: got=%#v ok=%v", host, got, ok)
		}
	}
}

func TestRouterConcurrentReplaceAndLookup(t *testing.T) {
	r := New()
	r.Replace([]*config.Route{route("initial", "a.test", true)})

	const workers = 100
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r.Replace([]*config.Route{route("r", "a.test", true)})
			_, _ = r.Lookup("A.Test:8080")
			_, _ = r.Lookup("missing.test")
		}(i)
	}
	wg.Wait()
}

func TestRouterWildcardDomain(t *testing.T) {
	r := New()
	wild := route("wild", "*.dr.kkito.cn", true)
	exact := route("exact", "test.dr.kkito.cn", true)
	r.Replace([]*config.Route{wild, exact})

	// Exact route wins over wildcard.
	if got, ok := r.Lookup("test.dr.kkito.cn:443"); !ok || got != exact {
		t.Fatalf("exact match: got=%v ok=%v, want exact route", got, ok)
	}
	// Other subdomains hit the wildcard.
	if got, ok := r.Lookup("foo.dr.kkito.cn"); !ok || got != wild {
		t.Fatalf("wildcard match: got=%v ok=%v, want wildcard route", got, ok)
	}
	// Bare domain must not match the wildcard.
	if got, ok := r.Lookup("dr.kkito.cn"); ok || got != nil {
		t.Fatalf("bare domain matched wildcard: got=%v ok=%v", got, ok)
	}
	// Deep subdomains must not match a single-label wildcard.
	if got, ok := r.Lookup("a.b.dr.kkito.cn"); ok || got != nil {
		t.Fatalf("deep subdomain matched wildcard: got=%v ok=%v", got, ok)
	}
}

func TestRouterWildcardDisabled(t *testing.T) {
	r := New()
	r.Replace([]*config.Route{route("w", "*.dr.kkito.cn", false)})
	if got, ok := r.Lookup("foo.dr.kkito.cn"); ok || got != nil {
		t.Fatalf("disabled wildcard matched: got=%v ok=%v", got, ok)
	}
}
