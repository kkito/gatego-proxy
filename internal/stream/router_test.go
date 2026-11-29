package stream

import (
	"sync"
	"testing"

	"github.com/kkito/gatego-proxy/internal/config"
)

func TestRouterLookupExactAndNormalized(t *testing.T) {
	r := NewRouter()
	r.Replace([]*config.StreamRule{{
		ID: "s1", Domain: "TROJAN.Example.COM", Protocol: "trojan", Target: "127.0.0.1:443", Enabled: true,
	}})
	rule, ok := r.Lookup("trojan.example.com")
	if !ok || rule.Protocol != "trojan" {
		t.Fatalf("lookup = %+v, %v; want trojan rule", rule, ok)
	}
	if _, ok := r.Lookup("other.example.com"); ok {
		t.Fatal("unexpected match for other.example.com")
	}
}

func TestRouterSkipsDisabledAndNilRules(t *testing.T) {
	r := NewRouter()
	r.Replace([]*config.StreamRule{
		nil,
		{ID: "s1", Domain: "off.example.com", Protocol: "hy2", Enabled: false},
		{ID: "s2", Domain: "on.example.com", Protocol: "hy2", Enabled: true},
	})
	if _, ok := r.Lookup("off.example.com"); ok {
		t.Fatal("disabled rule matched")
	}
	if _, ok := r.Lookup("on.example.com"); !ok {
		t.Fatal("enabled rule did not match")
	}
}

func TestRouterReplaceIsAtomic(t *testing.T) {
	r := NewRouter()
	r.Replace([]*config.StreamRule{
		{ID: "s1", Domain: "a.test", Protocol: "trojan", Enabled: true},
		{ID: "s2", Domain: "b.test", Protocol: "hy2", Enabled: true},
	})
	r.Replace([]*config.StreamRule{
		{ID: "s1", Domain: "a.test", Protocol: "trojan", Enabled: true},
	})
	if _, ok := r.Lookup("b.test"); ok {
		t.Fatal("removed rule still matches")
	}
	if _, ok := r.Lookup("a.test"); !ok {
		t.Fatal("remaining rule lost")
	}
}

func TestRouterConcurrentLookup(t *testing.T) {
	r := NewRouter()
	r.Replace([]*config.StreamRule{{ID: "s1", Domain: "a.test", Protocol: "trojan", Enabled: true}})
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				_, _ = r.Lookup("a.test")
				if j%10 == 0 {
					r.Replace([]*config.StreamRule{{ID: "s1", Domain: "a.test", Protocol: "trojan", Enabled: true}})
				}
			}
		}(i)
	}
	wg.Wait()
}
