package rack

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func simpleGet(s *simpleRoutes, path string, set func(*http.Request)) (*httptest.ResponseRecorder, bool) {
	r := httptest.NewRequest("GET", path, nil)
	if set != nil {
		set(r)
	}
	w := httptest.NewRecorder()
	return w, s.Serve(w, r)
}

func TestSimpleRoutesRepeatRubysAnswer(t *testing.T) {
	var ruby atomic.Int64
	s := newSimpleRoutes([]string{"/up"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := ruby.Add(1)
		w.Header().Set("X-Request-Id", fmt.Sprint("id", n))
		w.Header().Set("X-Runtime", "0.5")
		w.Header().Set("X-Frame-Options", "DENY")
		fmt.Fprint(w, "green ", r.Host)
	}))
	for i := range 5 {
		w, ok := simpleGet(s, "/up", nil)
		if !ok || w.Code != 200 || w.Body.String() != "green example.com" || w.Header().Get("X-Frame-Options") != "DENY" {
			t.Fatalf("answer %d: %v %d %q %v", i, ok, w.Code, w.Body, w.Header())
		}
		if id := w.Header().Get("X-Request-Id"); i >= 2 && len(id) != 36 {
			t.Fatalf("answer %d has request id %q", i, id)
		}
	}
	if n := ruby.Load(); n != 2 {
		t.Fatalf("Ruby answered %d requests, want 2", n)
	}
	if w, _ := simpleGet(s, "/up", func(r *http.Request) { r.Header.Set("X-Request-Id", "a b/c-1@_") }); w.Header().Get("X-Request-Id") != "abc-1@_" {
		t.Fatalf("given request id became %q", w.Header().Get("X-Request-Id"))
	}
	if w, _ := simpleGet(s, "/up", func(r *http.Request) { r.Host = "other.test" }); w.Body.String() != "green other.test" || ruby.Load() != 3 {
		t.Fatalf("another host got %q, Ruby answered %d", w.Body, ruby.Load())
	}
	// Ruby is asked once more when its answer is a second old
	s.paths["/up"].kinds["GET\x00example.com\x00\x00"].answer.Load().at = time.Now().Add(-simpleFresh)
	for range 3 {
		simpleGet(s, "/up", nil)
	}
	if n := ruby.Load(); n != 4 {
		t.Fatalf("Ruby answered %d requests, want 4", n)
	}
}

func TestSimpleRoutesLeaveToRuby(t *testing.T) {
	s := newSimpleRoutes([]string{"/up"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	for name, set := range map[string]func(*http.Request){
		"cookie":         func(r *http.Request) { r.Header.Set("Cookie", "_s=1") },
		"condition":      func(r *http.Request) { r.Header.Set("If-None-Match", `"x"`) },
		"forwarded host": func(r *http.Request) { r.Header.Set("X-Forwarded-Host", "evil.test") },
		"override":       func(r *http.Request) { r.Header.Set("X-Http-Method-Override", "DELETE") },
		"two values":     func(r *http.Request) { r.Header["Accept"] = []string{"a", "b"} },
		"post":           func(r *http.Request) { r.Method = "POST" },
		"query":          func(r *http.Request) { r.URL.RawQuery = "a=1" },
		"other path":     func(r *http.Request) { r.URL.Path = "/up.json" },
		"body":           func(r *http.Request) { r.ContentLength = 3 },
	} {
		if _, ok := simpleGet(s, "/up", set); ok {
			t.Errorf("%s: taken", name)
		}
	}
}

func TestSimpleRoutesStopWhenAnswersDiffer(t *testing.T) {
	n, status := 0, 200
	s := newSimpleRoutes([]string{"/up"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		w.WriteHeader(status)
		fmt.Fprint(w, n)
	}))
	simpleGet(s, "/up", nil)
	simpleGet(s, "/up", nil)
	if _, ok := simpleGet(s, "/up", nil); ok {
		t.Fatal("a changing answer was repeated")
	}
	// an error is passed on and never repeated
	s = newSimpleRoutes([]string{"/up"}, s.fallback)
	status = 500
	for range 4 {
		before := n
		if w, ok := simpleGet(s, "/up", nil); !ok || w.Code != 500 || n != before+1 {
			t.Fatalf("error: %v %d, Ruby ran %d times", ok, w.Code, n-before)
		}
	}
}

func TestSimpleRoutesHangWithRuby(t *testing.T) {
	hang := make(chan struct{})
	var ruby atomic.Int64
	s := newSimpleRoutes([]string{"/up"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ruby.Add(1) > 2 {
			<-hang
		}
		fmt.Fprint(w, "green")
	}))
	simpleGet(s, "/up", nil)
	simpleGet(s, "/up", nil)
	a := s.paths["/up"].kinds["GET\x00example.com\x00\x00"].answer.Load()
	a.at = time.Now().Add(-simpleStale)
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() { simpleGet(s, "/up", nil) })
	}
	for deadline := time.Now().Add(5 * time.Second); ruby.Load() != 5; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d requests reached the hanging Ruby, want all 3", ruby.Load()-2)
		}
	}
	close(hang)
	wg.Wait()
}
