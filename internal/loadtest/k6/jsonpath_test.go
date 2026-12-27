package k6

import "testing"

func TestJSONPathToGJSON(t *testing.T) {
	for path, want := range map[string]string{
		"$":                  "",
		"$.access_token":     "access_token",
		"$.items[0].id":      "items.0.id",
		"$['x-trace'].value": "x-trace.value",
		`$["a.b"]`:           `a\.b`,
		"$.data.users[12]":   "data.users.12",
		`$['a[b]'].id`:       `a\[b\].id`,
		`$["[key]"]`:         `\[key\]`,
		`$['['].id`:          `\[.id`,
		`$[']'].id`:          `\].id`,
	} {
		got, err := jsonPathToGJSON(path)
		if err != nil || got != want {
			t.Errorf("jsonPathToGJSON(%q) = %q, %v; want %q", path, got, err, want)
		}
	}
	for _, path := range []string{"items", "$.items[*]", "$.items[-1]", "$..id", "$.items[0", "$.*", `$['a]']x`, `$['a]`, `$['a']` + `]`} {
		if _, err := jsonPathToGJSON(path); err == nil {
			t.Errorf("jsonPathToGJSON(%q) should fail", path)
		}
	}
}

func TestK6Duration(t *testing.T) {
	for milliseconds, want := range map[int]string{0: "0s", 1500: "1500ms", 60000: "1m", 90000: "1m30s", 7200000: "2h", 3723000: "1h2m3s"} {
		if got := k6Duration(milliseconds); got != want {
			t.Errorf("k6Duration(%d) = %q, want %q", milliseconds, got, want)
		}
	}
}

func TestApplyPathParams(t *testing.T) {
	cases := []struct{ url, want string }{
		{"{{baseUrl}}/orders/:id", "{{baseUrl}}/orders/{{orderId}}"},
		{"https://shop.test/orders/:id/items/:item?x=:id", "https://shop.test/orders/{{orderId}}/items/a%2Fb?x=:id"},
		{"https://shop.test/:missing", "https://shop.test/:missing"},
	}
	params := []Pair{{Key: "id", Value: "{{orderId}}"}, {Key: "item", Value: "a/b"}}
	for _, tc := range cases {
		if got := (Plan{}).RequestTarget(Request{URL: tc.url, PathParams: params}); got != tc.want {
			t.Errorf("RequestTarget(%q) = %q, want %q", tc.url, got, tc.want)
		}
	}
}

func TestEscapePathParamValue(t *testing.T) {
	for input, want := range map[string]string{
		"a/b":                 "a%2Fb",
		"a%2fb":               "a%2fb",
		"a b":                 "a%20b",
		"100%":                "100%25",
		"-._~!$&'()*+,;=:@{}": "-._~!$&'()*+,;=:@{}",
	} {
		if got := escapePathParamValue(input); got != want {
			t.Errorf("escapePathParamValue(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestTemplateVariableKey(t *testing.T) {
	for input, want := range map[string]string{" password ": "password", " vault: password ": "password", "plain": "plain"} {
		if got := templateVariableKey(input); got != want {
			t.Errorf("templateVariableKey(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestScriptJSONRetainsJavaScriptSafeEscaping(t *testing.T) {
	if got, want := jsString("<tag>&\u2028\u2029"), "\"<tag>&\\u2028\\u2029\""; got != want {
		t.Fatalf("jsString() = %q, want %q", got, want)
	}
}
