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

func TestQueryVariantSelection(t *testing.T) {
	calls := 0
	handler := func(name string) HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request, params Params) error {
			calls++
			w.Header().Set("X-Variant", name)
			w.Header().Set("X-Category", params.QueryValues().Get("category"))
			return nil
		}
	}
	dispatch := QueryVariants(
		QueryVariant{Conditions: []QueryCondition{{Name: "all"}, {Name: "category"}}, Handler: handler("none")},
		QueryVariant{Conditions: []QueryCondition{{Name: "all", Present: true}, {Name: "category"}}, Handler: handler("all")},
		QueryVariant{Required: []string{"category"}, Conditions: []QueryCondition{{Name: "all", Present: true}, {Name: "category", Present: true}}, Handler: handler("both")},
	)
	for _, test := range []struct {
		query, selected string
	}{
		{"", "none"},
		{"all=&category=%20", "none"},
		{"all=0", "all"},
		{"all=1&category=book", "both"},
		{"category=book", ""},
		{"all=1&category=book&category=office", ""},
		{"all=1&category[]=book", ""},
		{"all=1&category=%C2%A0", ""},
		{"all=1&category=%FF", ""},
		{"all=1&unknown=x", ""},
	} {
		request := httptest.NewRequest(http.MethodGet, "http://example.test/catalog?"+test.query, nil)
		w := httptest.NewRecorder()
		before := calls
		err := dispatch(w, request, Params{})
		if got := w.Header().Get("X-Variant"); got != test.selected {
			t.Fatalf("%s: selected %q, want %q", test.query, got, test.selected)
		}
		if test.selected == "" {
			if err != ErrFallback || calls != before {
				t.Fatalf("%s: invalid shape executed a variant", test.query)
			}
		} else if err != nil || calls != before+1 {
			t.Fatalf("%s: expected one variant invocation", test.query)
		}
		if test.selected == "both" && w.Header().Get("X-Category") != "book" {
			t.Fatal("validated query was not passed to the handler")
		}
	}
}

func TestSelectLocale(t *testing.T) {
	for _, tt := range []struct {
		requested, account, want string
		allowed                  []string
		ok                       bool
	}{
		{"fr", "en", "fr", []string{"en", "fr"}, true},
		{"zz", "fr", "fr", []string{"en", "fr"}, true},
		{"", "", "en", nil, true},
		{" ", "fr", "fr", nil, true},
		{"\u00a0", "", "", nil, false},
	} {
		got, ok := SelectLocale(tt.requested, tt.account, "en", tt.allowed)
		if got != tt.want || ok != tt.ok {
			t.Fatalf("SelectLocale(%q, %q) = %q, %v", tt.requested, tt.account, got, ok)
		}
	}
}

func TestOptionalLocaleQuery(t *testing.T) {
	for _, tt := range []struct {
		query string
		valid bool
	}{
		{"id=1", true},
		{"id=1&locale=", true},
		{"id=1&locale=fr", true},
		{"id=1&locale=fr&locale=en", false},
		{"id=1&locale[]=fr", false},
		{"locale=fr", false},
		{"id=1&other=fr", false},
	} {
		r := httptest.NewRequest(http.MethodGet, "/catalog?"+tt.query, nil)
		_, ok := QueryValuesWithOptional(r, []string{"id"}, []string{"locale"})
		if ok != tt.valid {
			t.Fatalf("%s: valid=%v", tt.query, ok)
		}
	}
}

func TestRequestHost(t *testing.T) {
	for _, tt := range []struct {
		host, header, want string
		ok                 bool
	}{
		{"localhost:3000", "", "localhost", true},
		{"127.0.0.1:3000", "", "127.0.0.1", true},
		{"LOCALHOST", "", "", false},
		{"localhost", "X-Forwarded-Host", "", false},
		{"localhost", "X_Forwarded_Host", "", false},
	} {
		r := httptest.NewRequest(http.MethodGet, "/catalog", nil)
		r.Host = tt.host
		if tt.header != "" {
			r.Header.Set(tt.header, "example.test")
		}
		got, ok := RequestHost(r)
		if got != tt.want || ok != tt.ok {
			t.Fatalf("RequestHost(%q, %q) = %q, %v", tt.host, tt.header, got, ok)
		}
	}
}
