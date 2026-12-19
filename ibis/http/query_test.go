package http

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestQueryValues(t *testing.T) {
	for _, tt := range []struct {
		query string
		valid bool
	}{
		{"category=book&limit=2&offset=1", true},
		{"category=book%27+OR+1%3D1&limit=2&offset=1", true},
		{"category=book&limit=2", false},
		{"category=book&category=office&limit=2&offset=1", false},
		{"category[]=book&limit=2&offset=1", false},
		{"category=book&limit=2&offset=1&format=json", false},
		{"category=%FF&limit=2&offset=1", false},
		{"category=%00&limit=2&offset=1", false},
		{"category=%20&limit=2&offset=1", false},
		{"category=book;limit=2&offset=1", false},
	} {
		r := httptest.NewRequest(http.MethodGet, "http://example.test/catalog?"+tt.query, nil)
		values, ok := QueryValues(r, "category", "limit", "offset")
		if ok != tt.valid {
			t.Fatalf("%s: valid=%v", tt.query, ok)
		}
		if ok && values.Get("category") == "" {
			t.Fatal("missing scalar value")
		}
		if AnonymousHTML(r, nil, false) {
			t.Fatal("regular HTML guard should reject query strings")
		}
		if !AnonymousHTMLQuery(r, nil, false) {
			t.Fatal("query route guard rejected ordinary HTML GET")
		}
	}
}

func TestQueryInteger(t *testing.T) {
	for _, tt := range []struct {
		value    string
		page, ok bool
	}{
		{"0", true, true}, {"42", true, true}, {"-42", false, true},
		{"-42", true, false}, {"-0", false, false}, {"01", true, false},
		{"+1", false, false}, {"2junk", true, false}, {" 2", true, false},
		{"9223372036854775808", true, false},
	} {
		_, ok := QueryInteger(tt.value, tt.page)
		if ok != tt.ok {
			t.Fatalf("%q, paging=%v: valid=%v", tt.value, tt.page, ok)
		}
	}
}
