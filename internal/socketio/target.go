package socketio

import (
	"errors"
	"regexp"
)

// targetURLPattern is the last check before a connection leaves the app: an
// http(s) or ws(s) URL with a host, no whitespace and no fragment. The user
// chooses the server on purpose (this is a Socket.IO client); the check keeps
// anything else, such as a file: or javascript: URL, from being dialled.
var targetURLPattern = regexp.MustCompile(`^(?:wss?|https?)://[^\s/?#]+(?:[/?][^\s#]*)?$`)

var errInvalidTargetURL = errors.New("invalid Socket.IO URL: use http, https, ws or wss with a host")
