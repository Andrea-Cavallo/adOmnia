package opencode

import (
	"encoding/json/v2"
	"net/http"
)

func jsonUnmarshalBody(r *http.Request, target any) error {
	return json.UnmarshalRead(r.Body, target)
}
