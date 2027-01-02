package rust

import "testing"

// TestCovRustHasOpenApiDerive: HasOpenApiDerive riconosce #[derive(... OpenApi ...)] (il
// aggregatore OpenAPI di utoipa) e rifiuta gli altri derive e i nomi simili.
func TestCovRustHasOpenApiDerive(t *testing.T) {
	cases := []struct {
		name   string
		source string
		want   bool
	}{
		{"single derive", "#[derive(OpenApi)]\nstruct ApiDoc;", true},
		{"among other derives", "#[derive(Debug, OpenApi, Serialize)]\nstruct ApiDoc;", true},
		{"derive after other attributes", "#[derive(Clone)]\n#[derive(OpenApi)]\nstruct ApiDoc;", true},
		{"other derive only", "#[derive(Debug, Serialize)]\nstruct ApiDoc;", false},
		{"similar name is not OpenApi", "#[derive(OpenApiish)]\nstruct ApiDoc;", false},
		{"no derive", "struct ApiDoc;", false},
		{"empty source", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := HasOpenApiDerive([]byte(tc.source)); got != tc.want {
				t.Errorf("HasOpenApiDerive(%q) = %v, want %v", tc.source, got, tc.want)
			}
		})
	}
}
